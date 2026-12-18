package server

import (
	"container/list"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/tofu"
)

const (
	// FormatStateResources is GET /v1/state/resources with no address.
	FormatStateResources = "writ.state-resources/v0"
	// FormatStateResource is GET /v1/state/resources?address=.
	FormatStateResource = "writ.state-resource/v0"
	// FormatStateOutputs is GET /v1/state/outputs.
	FormatStateOutputs = "writ.state-outputs/v0"
)

// StateResourcesDoc is writ.state-resources/v0: the resource instances of
// the newest state version of a stack@env on the http backend, in the
// state's order, as `tofu state list` lists them.
type StateResourcesDoc struct {
	Format      string             `json:"format"`
	OK          bool               `json:"ok"`
	Stack       string             `json:"stack"`
	Env         string             `json:"env"`
	Version     int64              `json:"version"`
	Serial      int64              `json:"serial"`
	Lineage     string             `json:"lineage"`
	Resources   []StateResourceRow `json:"resources"`
	Diagnostics []Diagnostic       `json:"diagnostics"`
}

// StateResourceRow is one resource instance of a state: its address,
// masked as the mask masks an address, and whether its current object is
// tainted and how many deposed objects it has.
type StateResourceRow struct {
	Address  string `json:"address"`
	Mode     string `json:"mode"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Module   string `json:"module"`
	Provider string `json:"provider"`
	Tainted  bool   `json:"tainted"`
	Deposed  int    `json:"deposed"`
}

// StateResourceDoc is writ.state-resource/v0: the objects of the newest
// state version of a stack@env at one address, masked: the current object
// first, then each deposed one. An address whose key the mask swept can
// match more than one instance.
type StateResourceDoc struct {
	Format      string             `json:"format"`
	OK          bool               `json:"ok"`
	Stack       string             `json:"stack"`
	Env         string             `json:"env"`
	Version     int64              `json:"version"`
	Serial      int64              `json:"serial"`
	Lineage     string             `json:"lineage"`
	Address     string             `json:"address"`
	Objects     []mask.StateObject `json:"objects"`
	Diagnostics []Diagnostic       `json:"diagnostics"`
}

// StateOutputsDoc is writ.state-outputs/v0: the outputs of the newest
// state version of a stack@env, masked, or the one that ?name= names.
type StateOutputsDoc struct {
	Format      string                      `json:"format"`
	OK          bool                        `json:"ok"`
	Stack       string                      `json:"stack"`
	Env         string                      `json:"env"`
	Version     int64                       `json:"version"`
	Serial      int64                       `json:"serial"`
	Lineage     string                      `json:"lineage"`
	Outputs     map[string]mask.StateOutput `json:"outputs"`
	Diagnostics []Diagnostic                `json:"diagnostics"`
}

// maskedState is the newest state version of a stack@env, masked. The
// state is shared with other reads through stateReads' cache: read it, and
// never change it.
type maskedState struct {
	env, stack string
	version    control.StateVersion
	state      *mask.State
}

const (
	// stateReadSlots bounds the reads that unseal and mask a state at
	// once, each of which holds a state of up to 64 MiB in memory.
	stateReadSlots = 2
	// stateReadWait is how long a read waits for a slot before writ serve
	// answers 503.
	stateReadWait = 2 * time.Second
	// stateCacheEntries and stateCacheBytes bound the cache of masked
	// states, by count and by the memory their trees hold, which
	// stateHeapFactor estimates from the size of the JSON they were
	// masked from. A state whose estimate is over a quarter of
	// stateCacheBytes is not kept.
	stateCacheEntries = 32
	stateCacheBytes   = 64 << 20
	stateHeapFactor   = 4
)

// stateReads bounds the masking of states for reads and keeps the newest
// masked states. A masked state is kept by what made it: the stack@env,
// its state version and the digest of that version's state, and a digest
// of the secrets its mask was made with, so a new version, a version
// written again, a new secret set, or new run variables miss the cache
// and mask the state again.
type stateReads struct {
	slots chan struct{}
	wait  time.Duration

	mu      sync.Mutex
	entries map[stateReadKey]*list.Element
	order   *list.List // of *stateReadEntry, the newest used first
	bytes   int
	masked  int // how many states were masked, for tests
}

type stateReadKey struct {
	env, stack string
	version    int64
	sha256     string
	secrets    [sha256.Size]byte
}

type stateReadEntry struct {
	key   stateReadKey
	state *mask.State
	size  int // the estimate of the memory state holds
}

func newStateReads() *stateReads {
	return &stateReads{slots: make(chan struct{}, stateReadSlots), wait: stateReadWait,
		entries: map[stateReadKey]*list.Element{}, order: list.New()}
}

// secretsDigest is a digest of the secrets a mask is made with, in any
// order.
func secretsDigest(vars, set []string) [sha256.Size]byte {
	h := sha256.New()
	for _, part := range [][]string{vars, set} {
		part = slices.Sorted(slices.Values(part))
		_ = binary.Write(h, binary.BigEndian, uint64(len(part)))
		for _, x := range part {
			_ = binary.Write(h, binary.BigEndian, uint64(len(x)))
			h.Write([]byte(x))
		}
	}
	return [sha256.Size]byte(h.Sum(nil))
}

func (c *stateReads) get(k stateReadKey) (*stateReadEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[k]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*stateReadEntry), true
}

func (c *stateReads) put(e *stateReadEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.masked++
	if _, ok := c.entries[e.key]; ok || e.size > stateCacheBytes/4 {
		return
	}
	c.entries[e.key] = c.order.PushFront(e)
	c.bytes += e.size
	for c.order.Len() > stateCacheEntries || c.bytes > stateCacheBytes {
		old := c.order.Remove(c.order.Back()).(*stateReadEntry)
		delete(c.entries, old.key)
		c.bytes -= old.size
	}
}

// acquire takes a slot to mask a state, waiting at most c.wait, and
// returns the function that gives it back, or false.
func (c *stateReads) acquire(r *http.Request) (func(), bool) {
	t := time.NewTimer(c.wait)
	defer t.Stop()
	select {
	case c.slots <- struct{}{}:
		return func() { <-c.slots }, true
	case <-t.C:
	case <-r.Context().Done():
	}
	return nil, false
}

// readMasked checks a read grant on the stack@env a GET names, and masks
// its newest state version on the http backend. The mask knows what the
// mask of a plan of the stack@env knows of its state: the values writ
// serve gives the environment's runs, and the secret set sealed with that
// state version. A version with no set is refused, as a plan against it
// keeps no detail. It answers a refusal and returns false when it cannot.
func (s *Server) readMasked(w http.ResponseWriter, r *http.Request, format string) (maskedState, bool) {
	q := r.URL.Query()
	stack := q.Get("stack")
	e, ok := s.target(w, r, format, q.Get("env"), stack)
	if !ok || !s.decide(w, r, format, authz.Read, stack, e.Name) {
		return maskedState{}, false
	}
	env := e.Name
	req := reqOf(r)
	head, err := s.store.LatestStateHead(r.Context(), env, stack)
	version := head.Version
	switch {
	case errors.Is(err, control.ErrNotFound):
		s.refuse(w, r, format, diag.State, http.StatusNotFound, "writ serve keeps no state version of %s@%s on its http backend; a stack on S3 keeps its state in its bucket", stack, env)
		return maskedState{}, false
	case err != nil:
		s.dbFailed(w, r, format, err)
		return maskedState{}, false
	}
	key, err := s.stateKey(env)
	if err != nil {
		s.log.Error("the state key to read a state", "request", req.id, "stack", stack, "env", env, "err", err)
		s.refuse(w, r, format, diag.Internal, http.StatusInternalServerError, "writ serve could not read the state key of env %s; see the server's log", env)
		return maskedState{}, false
	}
	set, err := s.stateSecrets(r.Context(), key, env, stack, false, tofu.Serial{Serial: version})
	if ns, ok := errors.AsType[*noSecretSet](err); ok {
		s.refuse(w, r, format, diag.State, http.StatusConflict,
			"state version %d of %s@%s has no secret set, so writ serve cannot know the past secrets it keeps where nothing marks them and shows nothing of it: "+
				"an apply that wrote it may still be running, or it was written before writ serve kept secret sets or outside writ serve; "+
				"a person with adopt on %s@%s can seal a set with writ state adopt %s --env %s --version %d --reason REASON",
			ns.version, stack, env, stack, env, stack, env, ns.version)
		return maskedState{}, false
	}
	if err != nil {
		s.log.Error("open the secret set of a state to read", "request", req.id, "stack", stack, "env", env, "version", version, "err", err)
		s.refuse(w, r, format, diag.Internal, http.StatusInternalServerError, "writ serve could not open the secret set of state version %d of %s@%s; see the server's log", version, stack, env)
		return maskedState{}, false
	}
	secrets, err := s.envSecrets(env)
	if err != nil {
		s.log.Error("the run variables to mask a state", "request", req.id, "env", env, "err", err)
		s.refuse(w, r, format, diag.Internal, http.StatusInternalServerError, "writ serve could not read provider_env or merge_request_plans.provider_env of env %s, which its mask needs; see the server's log", env)
		return maskedState{}, false
	}
	ck := stateReadKey{env: env, stack: stack, version: version, sha256: head.SHA256, secrets: secretsDigest(secrets, set)}
	if c, ok := s.reads.get(ck); ok {
		return maskedState{env: env, stack: stack, version: head, state: c.state}, true
	}
	release, ok := s.reads.acquire(r)
	if !ok {
		w.Header().Set("Retry-After", "1")
		s.refuse(w, r, format, diag.StateIO, http.StatusServiceUnavailable, "writ serve is reading other states and could not read the state of %s@%s now; ask again", stack, env)
		return maskedState{}, false
	}
	defer release()
	v, err := s.store.LatestState(r.Context(), env, stack)
	if err != nil && !errors.Is(err, control.ErrNotFound) {
		s.dbFailed(w, r, format, err)
		return maskedState{}, false
	}
	if err != nil || v.Version != version || v.SHA256 != head.SHA256 {
		// An apply wrote a newer version since, whose secret set is not
		// the one loaded above, or the versions are gone, which the next
		// read says.
		w.Header().Set("Retry-After", "1")
		s.refuse(w, r, format, diag.StateIO, http.StatusServiceUnavailable, "state version %d of %s@%s changed as writ serve read it; ask again", version, stack, env)
		return maskedState{}, false
	}
	raw, err := key.OpenState(v.Sealed, env, stack, v.Version)
	if err != nil {
		s.log.Error("open a state to read", "request", req.id, "stack", stack, "env", env, "version", v.Version, "err", err)
		s.refuse(w, r, format, diag.Internal, http.StatusInternalServerError, "writ serve could not unseal state version %d of %s@%s; see the server's log", v.Version, stack, env)
		return maskedState{}, false
	}
	st, err := mask.New(slices.Concat(secrets, set)).State(raw)
	if err != nil {
		s.refuse(w, r, format, diag.State, http.StatusConflict, "the mask refused state version %d of %s@%s, so writ serve shows nothing of it: %v", v.Version, stack, env, err)
		return maskedState{}, false
	}
	s.reads.put(&stateReadEntry{key: ck, state: st, size: len(raw) * stateHeapFactor})
	return maskedState{env: env, stack: stack, version: head, state: st}, true
}

// stateResources is GET /v1/state/resources?env=&stack=[&address=]: with
// no address, the resource instances of the newest state version; with
// one, the masked objects at that address.
func (s *Server) stateResources(w http.ResponseWriter, r *http.Request) {
	address, one := r.URL.Query()["address"]
	format := FormatStateResources
	if one {
		format = FormatStateResource
		// A person only, so a principal of a kind added later is refused
		// too. One with none is refused by readMasked.
		if p := reqOf(r).principal; p != nil && !p.isPerson() {
			s.refuse(w, r, format, diag.Denied, http.StatusForbidden, "only a person signed in can read the attributes of a resource, not a CI job or another token; writ state list and writ output stay open to it")
			return
		}
	}
	ms, ok := s.readMasked(w, r, format)
	if !ok {
		return
	}
	v := ms.version
	if one {
		doc := StateResourceDoc{Format: FormatStateResource, OK: true, Stack: ms.stack, Env: ms.env, Version: v.Version, Serial: v.Serial, Lineage: v.Lineage,
			Address: address[0], Objects: []mask.StateObject{}, Diagnostics: []Diagnostic{}}
		for _, o := range ms.state.Resources {
			if o.Address == address[0] {
				doc.Objects = append(doc.Objects, o)
			}
		}
		if len(doc.Objects) == 0 {
			// The address is not quoted: the audit row keeps the reason,
			// and a key guessed at may be a secret.
			s.refuse(w, r, format, diag.Usage, http.StatusNotFound, "state version %d of %s@%s has no resource instance at the address asked for; writ state list prints the addresses it has", v.Version, ms.stack, ms.env)
			return
		}
		// The address the audit row names is one of the masked state, so a
		// key guessed at in a request that matched nothing is not kept.
		reqOf(r).entry.Addrs = []string{address[0]}
		if slices.ContainsFunc(doc.Objects, func(o mask.StateObject) bool { return o.Mode != "managed" }) {
			s.refuse(w, r, format, diag.Usage, http.StatusBadRequest, "writ serve shows no value of a data source, as OpenTofu marks nothing of what one read sensitive, such as the outputs of another stack's state; writ state list lists it")
			return
		}
		// The current object of an instance first, then its deposed ones.
		slices.SortStableFunc(doc.Objects, func(a, b mask.StateObject) int {
			switch {
			case a.Deposed == "" && b.Deposed != "":
				return -1
			case a.Deposed != "" && b.Deposed == "":
				return 1
			}
			return 0
		})
		s.reply(w, http.StatusOK, doc)
		return
	}
	doc := StateResourcesDoc{Format: FormatStateResources, OK: true, Stack: ms.stack, Env: ms.env, Version: v.Version, Serial: v.Serial, Lineage: v.Lineage,
		Resources: []StateResourceRow{}, Diagnostics: []Diagnostic{}}
	rows := map[string]int{}
	for _, o := range ms.state.Resources {
		i, seen := rows[o.Address]
		if !seen {
			i = len(doc.Resources)
			rows[o.Address] = i
			doc.Resources = append(doc.Resources, StateResourceRow{Address: o.Address, Mode: o.Mode, Type: o.Type, Name: o.Name, Module: o.Module, Provider: o.Provider})
		}
		if o.Deposed != "" {
			doc.Resources[i].Deposed++
		} else if o.Tainted {
			doc.Resources[i].Tainted = true
		}
	}
	s.reply(w, http.StatusOK, doc)
}

// stateOutputs is GET /v1/state/outputs?env=&stack=[&name=]: the outputs
// of the newest state version, masked, or the one that name names.
func (s *Server) stateOutputs(w http.ResponseWriter, r *http.Request) {
	ms, ok := s.readMasked(w, r, FormatStateOutputs)
	if !ok {
		return
	}
	v := ms.version
	doc := StateOutputsDoc{Format: FormatStateOutputs, OK: true, Stack: ms.stack, Env: ms.env, Version: v.Version, Serial: v.Serial, Lineage: v.Lineage,
		Outputs: ms.state.Outputs, Diagnostics: []Diagnostic{}}
	if name, one := r.URL.Query()["name"]; one {
		o, ok := ms.state.Outputs[name[0]]
		if !ok {
			s.refuse(w, r, FormatStateOutputs, diag.Usage, http.StatusNotFound, "state version %d of %s@%s has no output %s; writ output prints the outputs it has", v.Version, ms.stack, ms.env, trunc(name[0]))
			return
		}
		doc.Outputs = map[string]mask.StateOutput{name[0]: o}
	}
	s.reply(w, http.StatusOK, doc)
}
