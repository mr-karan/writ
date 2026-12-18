package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/mask"
)

const (
	// FormatDrift is GET /v1/drift.
	FormatDrift = "writ.drift/v0"
	// FormatDriftCheck is GET /v1/drift/{id}.
	FormatDriftCheck = "writ.drift-check/v0"
	// FormatStateIndex is GET /v1/index.
	FormatStateIndex = "writ.state-index/v0"
)

var driftIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// maxDriftChanges bounds the changes a drift check keeps; its counts are
// whole.
const maxDriftChanges = 200

// maxDriftTick bounds how long a drift check that an apply made due waits
// for the next look.
const maxDriftTick = 30 * time.Second

// driftPrincipal is who a drift check plans as: its role session and its
// share of the plan slots.
var driftPrincipal = &principal{info: Principal{Display: "drift", Person: "writ-serve-drift"}}

// checkDrift looks for due drift checks at start, when a slot frees that a
// due check waits for, and every tick until ctx ends. Close waits for it
// and for the checks it starts.
func (s *Server) checkDrift(ctx context.Context) {
	t := time.NewTicker(min(s.cfg.DriftEvery/4, maxDriftTick))
	defer t.Stop()
	for {
		s.driftLook(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.driftWake:
		case <-t.C:
		}
	}
}

// driftLook starts a drift check of each due stack@env, those checked
// longest ago first, while the plan slots allow: the checks share
// limits.plans with every other plan, take at most
// limits.plans_per_principal of them, and never the last free one, which
// stays for people's plans. A stack@env that finds no slot waits for the
// next look, which comes when a slot frees.
func (s *Server) driftLook(ctx context.Context) {
	var envs []string
	if !s.cfg.Dev {
		envs = s.envNames()
		if envs == nil {
			envs = []string{}
		}
	}
	due, err := s.store.DriftDue(ctx, s.now(), s.cfg.DriftEvery, envs, s.cfg.Limits.PlansPerPrincipal)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("find the stacks whose drift check is due", "err", err)
		}
		return
	}
	key := driftPrincipal.key()
	// As in defaultPlanLook, a check may end before the look does.
	wait := len(due) == s.cfg.Limits.PlansPerPrincipal
	s.driftWaits.Store(len(due) > 0)
	defer func() { s.driftWaits.Store(wait) }()
	for _, st := range due {
		if ctx.Err() != nil || !s.claimSpare(key, 1) {
			wait = true
			return
		}
		ref, started := newID(), s.now()
		if err := s.store.BeginDrift(ctx, ref, st.Env, st.Stack, started); err != nil {
			s.release(key)
			if _, moved := errors.AsType[*control.MovedStateError](err); moved {
				continue
			}
			if ctx.Err() == nil {
				s.log.Error("store a drift check", "stack", st.Stack, "env", st.Env, "err", err)
			}
			return
		}
		s.wg.Go(func() {
			defer func() {
				s.release(key)
				s.wakePlanners()
			}()
			s.runDrift(control.DriftCheck{Ref: ref, Env: st.Env, Stack: st.Stack, StartedAt: started})
		})
	}
}

// runDrift runs one drift check and records how it ended.
func (s *Server) runDrift(c control.DriftCheck) {
	log := s.log.With("check", c.Ref, "stack", c.Stack, "env", c.Env)
	ctx, cancel := s.withLimit(s.ctx, "the drift check", "limits.plan_timeout", s.cfg.Limits.PlanTimeout)
	defer cancel()
	err := s.driftPlan(ctx, &c)
	c.MadeAt = s.now()
	rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer rcancel()
	if te := timedOut(ctx); te != nil {
		err = te
	} else if s.ctx.Err() != nil {
		if err := s.store.DiscardDrift(rctx, c.Ref, c.MadeAt); err != nil {
			log.Error("discard a drift check interrupted by shutdown", "err", err)
		}
		return
	}
	if errors.Is(err, errDriftNotAtHead) {
		action, movedTo, uerr := s.store.UntrackMissing(rctx, c.Ref, c.Env, c.Stack, c.MadeAt)
		if uerr != nil {
			log.Error("stop tracking a stack that no default branch holds", "err", uerr)
		} else {
			switch action {
			case control.DriftRetired:
				log.Info("stopped checking drift for an empty stack and kept its state records")
				return
			case control.DriftMigrated:
				log.Info("stopped checking drift after the S3 state migrated to another stack", "moved_to", movedTo+"@"+c.Env)
				return
			case control.DriftBranchOnly:
				log.Info("stopped tracking S3 state read only by plans of other branches")
				return
			case control.DriftHeadChanged:
				log.Info("discarded the drift check after the poll found the stack at the default head")
				return
			}
		}
	}
	var backend string
	if ns, ok := errors.AsType[*noSecretSet](err); ok {
		// The plan's output may hold a past secret that no set names, so
		// the check keeps none of it.
		if ns.onS3 {
			backend = control.BackendS3
		}
		c.Status, c.Error = control.DriftFailed, fmt.Sprintf("drift unknown: no secret set for state version %d of %s@%s", ns.version, ns.stack, ns.env)
	} else if err != nil {
		c.Status, c.Error = control.DriftFailed, err.Error()
	}
	if c.Status == control.DriftFailed {
		c.Reason = DriftFailureMessage(alertErrorText(c.Error, err))
	}
	stored, prev, ferr := s.store.FinishDrift(rctx, c)
	c.Status = control.ReadDriftStatus(c.Status, c.Outside, c.Code)
	switch {
	case ferr != nil:
		log.Error("record the end of a drift check", "err", ferr)
	case !stored:
		log.Info("an apply ran while the drift check planned, so it keeps nothing; the next look checks again")
	case c.Status == control.DriftDrifted:
		log.Warn("drift found", "plan", c.PlanID, "commit", c.Commit, "outside", c.Outside, "code", c.Code)
		s.notifyDrift(c, prev, backend)
	case c.Status == control.DriftFailed:
		log.Warn("drift check failed", "err", c.Error)
		s.notifyDrift(c, prev, backend)
	case c.Status == control.DriftUnapplied:
		log.Info("drift check found merged code not applied yet and no drift", "plan", c.PlanID, "commit", c.Commit, "code", c.Code)
		s.notifyDrift(c, prev, backend)
	default:
		log.Info("drift check found no drift", "plan", c.PlanID, "commit", c.Commit)
		s.notifyDrift(c, prev, backend)
	}
}

func (s *Server) resumeDrift(ctx context.Context, env, stack string, rp control.Repo, dir string) {
	at, err := s.store.DriftRetiredAt(ctx, env, stack)
	if err == nil && at > 0 {
		var head control.Repo
		head, err = s.driftRepoHead(ctx, rp, dir)
		if err == nil && head.Name != "" {
			err = s.store.ResumeDrift(ctx, env, stack, at)
		}
	}
	if err != nil {
		s.log.Warn("resume drift checks", "stack", stack, "env", env, "err", err)
	}
}

const adoptedAfterDrift = "The state was adopted after this check started."

var driftRequestIDs = regexp.MustCompile(`(?i)(?:[,;][ \t]*)?\b(?:request[ _-]?id|host[ _-]?id)[ \t]*[:=][ \t]*[^,; \t)]+`)
var driftVolatileValues = regexp.MustCompile(`(?i)\b[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\b|\b[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]+)?(?:Z|[+-][0-9]{2}:[0-9]{2})`)

// DriftFailureMessage gives a check's reason: the first line of its error,
// or the first OpenTofu error summary, without AWS request and host IDs.
func DriftFailureMessage(message string) string {
	first, rest, _ := strings.Cut(message, "\n")
	if strings.HasPrefix(first, "tofu ") {
		for line := range strings.SplitSeq(rest, "\n") {
			if summary, ok := strings.CutPrefix(line, "error: "); ok {
				first = summary
				break
			}
		}
	}
	return alertLine(driftRequestIDs.ReplaceAllString(first, ""))
}

// driftFailureKey is a reason without the UUIDs and timestamps that change
// between attempts, so repeated checks that fail the same way compare equal.
func driftFailureKey(reason string) string {
	return driftVolatileValues.ReplaceAllString(reason, "…")
}

func (s *Server) driftFailureFix(message, stack, env, backend string) string {
	if fix, ok := AdoptCommand(message, stack, env, backend); ok {
		return fix
	}
	if notAtHead(message) && s.cfg.DriftEvery > 0 {
		return notAtHeadFix + " Writ retries after " + shortDuration(min(s.cfg.DriftEvery, control.DriftRetryBackoff)) + "."
	}
	return failureAdvice(message, "")
}

// driftPlan plans c's stack@env at the head of the default branch of the
// stack's repository, by the path of a plan of a commit with the plan
// role, and fills c with what the masked plan changes. The saved plan is
// dropped: no API names it, and nothing applies it.
func (s *Server) driftPlan(ctx context.Context, c *control.DriftCheck) error {
	rp, dir, err := s.currentDriftRepo(ctx, c.Env, c.Stack, true)
	if err != nil {
		return err
	}
	c.Repo, c.Commit = rp.Name, rp.Head
	client, err := s.clientOf(rp)
	if err != nil {
		return err
	}
	snap, err := s.commitSnapshot(ctx, rp, client, rp.Head)
	if err != nil {
		return err
	}
	in := planInput{repo: rp, client: client, dir: dir,
		source: control.PlanSource{Repo: rp.Name, Ref: "refs/heads/" + rp.DefaultBranch, Commit: rp.Head, RefCheck: control.OnRef}}
	res, err := s.planTofu(ctx, c.Ref, c.Env, c.Stack, in, snap, driftPrincipal)
	if err != nil {
		return err
	}
	if res.Status == control.RefusedPlan {
		return errors.New(cmp.Or(strings.TrimSpace(strings.TrimPrefix(res.Text, "writ: ")), "OpenTofu returned an errored plan without a diagnostic"))
	}
	var doc mask.Plan
	dec := json.NewDecoder(bytes.NewReader(res.Document))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("read the masked plan: %w", err)
	}
	c.PlanID = res.ID
	c.Changes, c.Outside, c.Code, err = driftChanges(&doc)
	if err != nil {
		return err
	}
	c.Status = control.DriftClean
	if c.Outside+c.Code > 0 {
		c.Status = control.DriftDrifted
	}
	return nil
}

// driftRepo finds the repository whose default branch holds stack as an
// OpenTofu stack at its head, and the stack's directory in it. When
// several do, it is the one whose code writ serve applied last to
// stack@env.
func (s *Server) driftRepo(ctx context.Context, env, stack string) (control.Repo, string, error) {
	repos, err := s.store.Repos(ctx)
	if err != nil {
		return control.Repo{}, "", fmt.Errorf("read the repositories: %w", err)
	}
	var found []control.Repo
	for _, rp := range repos {
		dir, ok := stackDir(rp, stack)
		if !ok || rp.Head == "" {
			continue
		}
		head, err := s.store.Commit(ctx, rp.Name, rp.Head)
		if err != nil {
			return control.Repo{}, "", fmt.Errorf("commit %s of repository %s: %w", forge.Short(rp.Head), rp.Name, err)
		}
		if slices.ContainsFunc(stacksOf(head), func(d discovered) bool { return d.Dir == dir }) {
			found = append(found, rp)
		}
	}
	return s.pickDriftRepo(ctx, env, stack, found)
}

var errDriftNotAtHead = errors.New("stack missing from default branch")

func (s *Server) pickDriftRepo(ctx context.Context, env, stack string, found []control.Repo) (control.Repo, string, error) {
	switch len(found) {
	case 0:
		return control.Repo{}, "", &driftNotAtHead{stack}
	case 1:
		dir, _ := stackDir(found[0], stack)
		return found[0], dir, nil
	}
	last, err := s.store.LastApplied(ctx, env, stack, s.now())
	if err != nil && !errors.Is(err, control.ErrNotFound) {
		return control.Repo{}, "", err
	}
	names := make([]string, len(found))
	for i, rp := range found {
		if rp.Name == last.Source.Repo {
			dir, _ := stackDir(rp, stack)
			return rp, dir, nil
		}
		names[i] = rp.Name
	}
	return control.Repo{}, "", fmt.Errorf("repositories %s each hold an OpenTofu stack %s, and no apply of writ serve to %s@%s names one of them", strings.Join(names, ", "), stack, stack, env)
}

type driftNotAtHead struct{ stack string }

func (e *driftNotAtHead) Error() string { return notAtHeadPrefix + e.stack + notAtHeadSuffix }
func (e *driftNotAtHead) Unwrap() error { return errDriftNotAtHead }

// A check can beat the repository poll after a merge. Resolve the live
// head without publishing it as the indexed head or queuing default
// branch plans, which the poll owns.
func (s *Server) currentDriftRepo(ctx context.Context, env, stack string, fallbackToIndexed bool) (control.Repo, string, error) {
	indexed, dir, err := s.driftRepo(ctx, env, stack)
	switch {
	case err == nil:
		fresh, err := s.driftRepoHead(ctx, indexed, dir)
		if err != nil {
			if !fallbackToIndexed {
				return control.Repo{}, "", err
			}
			s.log.Warn("check drift at the indexed head", "repo", indexed.Name, "commit", indexed.Head, "err", err)
			return indexed, dir, nil
		}
		if fresh.Name != "" {
			return fresh, dir, nil
		}
	case !errors.Is(err, errDriftNotAtHead):
		return control.Repo{}, "", err
	}

	repos, err := s.store.Repos(ctx)
	if err != nil {
		return control.Repo{}, "", err
	}
	var found []control.Repo
	for _, rp := range repos {
		dir, ok := stackDir(rp, stack)
		if !ok || rp.Name == indexed.Name {
			continue
		}
		fresh, err := s.driftRepoHead(ctx, rp, dir)
		if err != nil {
			return control.Repo{}, "", err
		}
		if fresh.Name != "" {
			found = append(found, fresh)
		}
	}
	return s.pickDriftRepo(ctx, env, stack, found)
}

func (s *Server) driftRepoHead(ctx context.Context, rp control.Repo, dir string) (control.Repo, error) {
	client, err := s.clientOf(rp)
	if err != nil {
		return control.Repo{}, err
	}
	head, err := client.Head(ctx, rp.ProjectID, rp.DefaultBranch)
	if err != nil {
		return control.Repo{}, fmt.Errorf("read the default branch head of %s: %w", rp.Name, err)
	}
	ctx, cancel := context.WithTimeout(ctx, commitReadTimeout)
	defer cancel()
	commit, err := s.store.Commit(ctx, rp.Name, head)
	if errors.Is(err, control.ErrNotFound) || (err == nil && head != rp.Head) {
		_, commit, err = s.readCommit(ctx, rp, client, head)
	}
	if err != nil {
		return control.Repo{}, fmt.Errorf("read commit %s of %s: %w", forge.Short(head), rp.Name, err)
	}
	if !slices.ContainsFunc(stacksOf(commit), func(d discovered) bool { return d.Dir == dir }) {
		return control.Repo{}, nil
	}
	rp.Head = head
	return rp, nil
}

// driftChanges lists what a masked plan changes: each resource OpenTofu
// read changed outside OpenTofu in a way that matters (OutsideDrift), and each change an
// apply would make, from resource_changes, at most maxDriftChanges of
// them, and counts each kind. A change that only puts back what changed
// outside OpenTofu is listed once, as outside drift: nothing merged waits
// for an apply there.
func driftChanges(p *mask.Plan) (changes []control.DriftChange, outside, code int, err error) {
	type object struct{ address, deposed string }
	drifted := OutsideDrift(p)
	before := make(map[object]mask.Change, len(drifted))
	for _, rc := range drifted {
		before[object{rc.Address, rc.Deposed}] = rc.Change
	}
	valBytes := 0
	for _, kind := range []string{control.DriftOutside, control.DriftCode} {
		rcs := p.ResourceChanges
		if kind == control.DriftOutside {
			rcs = drifted
		}
		for _, rc := range rcs {
			action, _, err := TofuChange(rc)
			if err != nil {
				return nil, 0, 0, err
			}
			if action == "" {
				continue
			}
			if d, ok := before[object{rc.Address, rc.Deposed}]; ok && kind == control.DriftCode && revertsOutside(rc.Change, d) {
				continue
			}
			if kind == control.DriftOutside {
				outside++
			} else {
				code++
			}
			if len(changes) < maxDriftChanges {
				ch := control.DriftChange{Address: rc.Address, Kind: kind, Action: action, Attributes: changedAttributes(rc.Change)}
				if vals := changedAttrValues(rc.Change); len(vals) > 0 {
					if n := driftValuesSize(vals); valBytes+n <= maxDriftValuesBytes {
						ch.Values = vals
						valBytes += n
					}
				}
				changes = append(changes, ch)
			}
		}
	}
	return changes, outside, code, nil
}

// revertsOutside reports whether c, a change an apply would make, only
// puts back what drift, OpenTofu's record of the same object changed
// outside OpenTofu, changed: c is an update, and each attribute it
// changes is known, not sensitive, and set to its value in drift's
// before, the state the last apply left. Without the outside change, the
// plan would not change the object. A replace, a recreation, or a value
// the mask hides counts as code, since the masked plan can't show it
// matches that state: any hidden value in the change or the state it
// compares with counts.
func revertsOutside(c, drift mask.Change) bool {
	prior, _ := drift.Before.(map[string]any)
	after, _ := c.After.(map[string]any)
	if strings.Join(c.Actions, ",") != "update" || prior == nil || after == nil || len(c.ChangedSensitivePaths) > 0 ||
		masked(c.Before) || masked(c.After) || masked(drift.Before) {
		return false
	}
	unknown, _ := c.AfterUnknown.(map[string]any)
	changed := changedAttributes(c)
	for _, k := range changed {
		was, ok := prior[k]
		if !ok || !knownValue(unknown[k]) || !reflect.DeepEqual(after[k], was) {
			return false
		}
	}
	return len(changed) > 0
}

// masked reports whether a value of a masked plan holds, at any depth,
// a value, a map key, or a part of one that the mask hid.
func masked(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, mask.Sensitive)
	case map[string]any:
		for k, x := range v {
			if strings.Contains(k, mask.Sensitive) || masked(x) {
				return true
			}
		}
	case []any:
		for _, x := range v {
			if masked(x) {
				return true
			}
		}
	}
	return false
}

// knownValue reports whether an after_unknown entry marks no value
// unknown.
func knownValue(u any) bool {
	switch u := u.(type) {
	case nil:
		return true
	case bool:
		return !u
	case map[string]any:
		for _, v := range u {
			if !knownValue(v) {
				return false
			}
		}
		return true
	case []any:
		for _, v := range u {
			if !knownValue(v) {
				return false
			}
		}
		return true
	}
	return false
}

// changedAttributes names the top-level attributes of a change with a
// before and an after, an update or a replace, whose masked values
// differ, whose sensitive values differ, or whose values are known only
// after apply.
func changedAttributes(c mask.Change) []string {
	before, _ := c.Before.(map[string]any)
	after, _ := c.After.(map[string]any)
	if before == nil || after == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, k := range slices.Concat(slices.Collect(maps.Keys(before)), slices.Collect(maps.Keys(after))) {
		if !reflect.DeepEqual(before[k], after[k]) {
			seen[k] = true
		}
	}
	for _, path := range c.ChangedSensitivePaths {
		if k, ok := firstStep(path); ok {
			seen[k] = true
		}
	}
	if unknown, ok := c.AfterUnknown.(map[string]any); ok {
		for k, v := range unknown {
			if v == true {
				seen[k] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

func firstStep(path []any) (string, bool) {
	if len(path) == 0 {
		return "", false
	}
	k, ok := path[0].(string)
	return k, ok
}

// driftRefusal refuses a change of a plan id that no plan has, when a
// drift check of a stack@env the principal may read made it: a drift plan
// is never applied. It reports false, and answers nothing,
// when no such check made it.
func (s *Server) driftRefusal(w http.ResponseWriter, r *http.Request, format, id string) bool {
	c, err := s.store.DriftPlan(r.Context(), id)
	switch {
	case errors.Is(err, control.ErrNotFound):
		return false
	case err != nil:
		s.dbFailed(w, r, format, err)
		return true
	case !s.cfg.Policy.Decide(reqOf(r).principal.teams, authz.Read, []string{c.Stack}, c.Env, nil).Allowed:
		return false
	}
	reqOf(r).entry.Plan = id
	s.refuse(w, r, format, diag.State, http.StatusConflict, "plan %s is a drift check of %s@%s, which writ serve never applies: plan the stack to change it", id, c.Stack, c.Env)
	return true
}

// DriftDoc is GET /v1/drift: each OpenTofu stack@env writ serve keeps
// state for that the principal may read, with its drift.
type DriftDoc struct {
	Format string       `json:"format"`
	OK     bool         `json:"ok"`
	Stacks []DriftStack `json:"stacks"`
	More   bool         `json:"more"`
	// Every is drift.every, how often writ serve checks each stack@env,
	// such as 6h; "" when the config runs no drift checks.
	Every string `json:"every"`
	// Checks lists the kept drift checks of the one stack@env that env
	// and stack name, newest first, and is left out without both.
	Checks      []DriftCheckSummary `json:"checks,omitempty"`
	Diagnostics []Diagnostic        `json:"diagnostics"`
}

// DriftStack is one stack@env of writ.drift/v0.
type DriftStack struct {
	Stack   string `json:"stack"`
	Env     string `json:"env"`
	Backend string `json:"backend"`
	// Resources counts the rows of its state index.
	Resources int `json:"resources"`
	// IndexedVersion is the state version, or the serial on S3, the index
	// was read from, 0 when nothing indexed it.
	IndexedVersion int64  `json:"indexed_version"`
	IndexedAt      string `json:"indexed_at"`
	// OutsideWrite is the newest serial of a state on S3 that no apply of
	// writ serve wrote, null when writ serve read none.
	OutsideWrite *OutsideWrite `json:"outside_write"`
	// Checking reports a drift check that plans now.
	Checking bool `json:"checking"`
	// Check is the newest drift check that ended, null when none did.
	Check *DriftCheckInfo `json:"check"`
}

// DriftCheckSummary is one of the kept drift checks of a stack@env.
type DriftCheckSummary struct {
	Ref       string `json:"ref"`
	Plan      string `json:"plan"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
	CheckedAt string `json:"checked_at"`
	Commit    string `json:"commit"`
	Outside   int    `json:"outside"`
	Code      int    `json:"code"`
}

// OutsideWrite is a serial of a state on S3 that writ serve read and no
// apply of it wrote, and when it read it.
type OutsideWrite struct {
	Serial int64  `json:"serial"`
	SeenAt string `json:"seen_at"`
}

// DriftAttr is an alias for control.DriftAttr so internal/ui can format
// masked drift values without importing internal/control.
type DriftAttr = control.DriftAttr

// DriftCheckInfo is a drift check as writ.drift/v0 and writ.drift-check/v0 name it.
type DriftCheckInfo struct {
	// Ref is the check's stable identifier.
	Ref string `json:"ref"`
	// StartedBy is always StartedByDrift: writ serve's drift timer
	// started the check.
	StartedBy string `json:"started_by"`
	// Plan is the id of the drift plan, "" when the check made none.
	Plan string `json:"plan"`
	// Status is planning, clean, drifted, unapplied, or failed. A check
	// is unapplied, not drifted, when it found no change outside
	// OpenTofu, only merged code not applied yet.
	Status       string                `json:"status"`
	StartedAt    string                `json:"started_at"`
	CheckedAt    string                `json:"checked_at"`
	Repo         string                `json:"repo"`
	Commit       string                `json:"commit"`
	Outside      int                   `json:"outside"`
	Code         int                   `json:"code"`
	DriftedSince string                `json:"drifted_since"`
	Changes      []control.DriftChange `json:"changes"`
	Error        string                `json:"error"`
	Reason       string                `json:"reason,omitempty"`
	Fix          string                `json:"fix,omitempty"`
}

// DriftCheckDoc is GET /v1/drift/{id}: one drift check of a stack@env.
type DriftCheckDoc struct {
	Format  string `json:"format"`
	OK      bool   `json:"ok"`
	Env     string `json:"env"`
	Stack   string `json:"stack"`
	Backend string `json:"backend"`
	// Every is drift.every, how often writ serve checks each stack@env,
	// such as 6h; "" when the config runs no drift checks.
	Every       string          `json:"every"`
	Check       *DriftCheckInfo `json:"check"`
	Diagnostics []Diagnostic    `json:"diagnostics"`
}

// getDrift is GET /v1/drift/{id}, by ref or by plan id.
func (s *Server) getDrift(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("id")
	if !driftIDRE.MatchString(key) {
		s.refuse(w, r, FormatDriftCheck, diag.Usage, http.StatusNotFound, "%q is not a drift check id", trunc(key))
		return
	}
	c, err := s.store.DriftCheck(r.Context(), key)
	if errors.Is(err, control.ErrNotFound) {
		s.refuse(w, r, FormatDriftCheck, diag.Usage, http.StatusNotFound, "no drift check %s", key)
		return
	}
	if err != nil {
		s.dbFailed(w, r, FormatDriftCheck, err)
		return
	}
	reqOf(r).entry.Plan = cmp.Or(c.PlanID, c.Ref)
	if !s.decide(w, r, FormatDriftCheck, authz.Read, c.Stack, c.Env) {
		return
	}
	stacks, _, err := s.store.DriftStacks(r.Context(), c.Env, c.Stack, 1, func(string, string) bool { return true })
	if err != nil {
		s.dbFailed(w, r, FormatDriftCheck, err)
		return
	}
	doc := DriftCheckDoc{Format: FormatDriftCheck, OK: c.Status != control.DriftFailed, Env: c.Env, Stack: c.Stack, Check: driftCheckInfo(c), Diagnostics: []Diagnostic{}}
	if len(stacks) == 1 {
		doc.Backend = stacks[0].Backend
	}
	if c.Status == control.DriftFailed {
		doc.Check.Fix = s.driftFailureFix(doc.Check.Reason, c.Stack, c.Env, doc.Backend)
	}
	if s.cfg.DriftEvery > 0 {
		doc.Every = shortDuration(s.cfg.DriftEvery)
	}
	s.reply(w, http.StatusOK, doc)
}

// listDrift is GET /v1/drift?env=&stack=&limit=. It lists only the
// stack@envs the principal may read, and leaves them out before it
// counts the limit.
func (s *Server) listDrift(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	env, stack, limit := q.Get("env"), q.Get("stack"), 50
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			s.refuse(w, r, FormatDrift, diag.Usage, http.StatusBadRequest, "limit must be 1 to 200")
			return
		}
		limit = n
	}
	if env != "" {
		e, ok := s.target(w, r, FormatDrift, env, cmpOr(stack, "x"))
		if !ok {
			return
		}
		env = e.Name
	} else if err := CheckStackName(cmpOr(stack, "x")); err != nil {
		s.refuse(w, r, FormatDrift, diag.Usage, http.StatusBadRequest, "%v", err)
		return
	}
	req := reqOf(r)
	stacks, more, err := s.store.DriftStacks(r.Context(), env, stack, limit, func(env, stack string) bool {
		_, served := s.envOf(env)
		return served && s.cfg.Policy.Decide(req.principal.teams, authz.Read, []string{stack}, env, nil).Allowed
	})
	if err != nil {
		s.dbFailed(w, r, FormatDrift, err)
		return
	}
	req.entry.Op, req.entry.Env, req.entry.Decision = string(authz.Read), env, control.Allowed
	doc := DriftDoc{Format: FormatDrift, OK: true, Stacks: []DriftStack{}, More: more, Diagnostics: []Diagnostic{}}
	if s.cfg.DriftEvery > 0 {
		doc.Every = shortDuration(s.cfg.DriftEvery)
	}
	for _, st := range stacks {
		doc.Stacks = append(doc.Stacks, *driftRow(st))
		req.entry.Stacks = append(req.entry.Stacks, st.Stack)
	}
	if env != "" && stack != "" && len(stacks) == 1 {
		history, err := s.store.DriftHistory(r.Context(), env, stack)
		if err != nil {
			s.dbFailed(w, r, FormatDrift, err)
			return
		}
		doc.Checks = []DriftCheckSummary{}
		for _, h := range history {
			doc.Checks = append(doc.Checks, DriftCheckSummary{Ref: h.Ref, Plan: h.PlanID, Status: string(h.Status),
				StartedAt: stamp(h.StartedAt), CheckedAt: stamp(h.MadeAt), Commit: h.Commit, Outside: h.Outside, Code: h.Code})
		}
	}
	slices.Sort(req.entry.Stacks)
	req.entry.Stacks = slices.Compact(req.entry.Stacks)
	s.reply(w, http.StatusOK, doc)
}

func driftCheckInfo(c control.DriftCheck) *DriftCheckInfo {
	info := &DriftCheckInfo{Ref: c.Ref, StartedBy: StartedByDrift, Plan: c.PlanID, Status: string(c.Status), StartedAt: stamp(c.StartedAt), CheckedAt: stamp(c.MadeAt), Repo: c.Repo,
		Commit: c.Commit, Outside: c.Outside, Code: c.Code, DriftedSince: stamp(c.DriftedSince), Changes: c.Changes, Error: c.Error}
	if c.Status == control.DriftFailed {
		info.Reason = cmp.Or(c.Reason, DriftFailureMessage(c.Error))
	}
	if info.Changes == nil {
		info.Changes = []control.DriftChange{}
	}
	return info
}

// driftRow is a stack's row of writ.drift/v0.
func driftRow(st control.DriftStack) *DriftStack {
	row := &DriftStack{Stack: st.Stack, Env: st.Env, Backend: st.Backend, Resources: st.Resources, IndexedVersion: st.Version, IndexedAt: stamp(st.IndexedAt), Checking: st.Checking}
	if st.OutsideSerial > 0 {
		row.OutsideWrite = &OutsideWrite{Serial: st.OutsideSerial, SeenAt: stamp(st.OutsideAt)}
	}
	if c := st.Last; c != nil {
		info := driftCheckInfo(*c)
		info.Changes = stripDriftValues(info.Changes)
		row.Check = info
		if st.AdoptedAt.After(c.StartedAt) {
			if version, ok := UnadoptedStateVersion(c.Error); ok && version == st.Version {
				row.Check.Error, row.Check.Reason = adoptedAfterDrift, adoptedAfterDrift
			}
		}
	}
	return row
}

// StateIndexDoc is GET /v1/index: what one OpenTofu stack@env's state
// manages, as the state index holds it.
type StateIndexDoc struct {
	Format         string          `json:"format"`
	OK             bool            `json:"ok"`
	Stack          string          `json:"stack"`
	Env            string          `json:"env"`
	Backend        string          `json:"backend"`
	IndexedVersion int64           `json:"indexed_version"`
	Lineage        string          `json:"lineage"`
	IndexedAt      string          `json:"indexed_at"`
	OutsideWrite   *OutsideWrite   `json:"outside_write"`
	Resources      []IndexResource `json:"resources"`
	// Shared are the resources another stack@env manages too.
	Shared      []SharedResource `json:"shared,omitempty"`
	Diagnostics []Diagnostic     `json:"diagnostics"`
}

// IndexResource is one row of the state index: its address, type, and
// provider, and the attributes of the index's allow-list, "" for one the
// state does not hold as a string, marks sensitive, or the mask swept.
type IndexResource struct {
	Address     string `json:"address"`
	Type        string `json:"type"`
	Provider    string `json:"provider"`
	ID          string `json:"id"`
	ARN         string `json:"arn"`
	Identifier  string `json:"identifier"`
	Region      string `json:"region"`
	Namespace   string `json:"namespace"`
	ModifyIndex string `json:"modify_index"`
}

// stateIndex is GET /v1/index?env=&stack=.
func (s *Server) stateIndex(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stack := q.Get("stack")
	e, ok := s.target(w, r, FormatStateIndex, q.Get("env"), stack)
	if !ok || !s.decide(w, r, FormatStateIndex, authz.Read, stack, e.Name) {
		return
	}
	ix, err := s.store.Index(r.Context(), e.Name, stack)
	if errors.Is(err, control.ErrNotFound) {
		s.refuse(w, r, FormatStateIndex, diag.Usage, http.StatusNotFound, "the state index holds nothing of %s@%s: it is not an OpenTofu stack whose state writ serve read", stack, e.Name)
		return
	}
	if err != nil {
		s.dbFailed(w, r, FormatStateIndex, err)
		return
	}
	doc := StateIndexDoc{Format: FormatStateIndex, OK: true, Stack: stack, Env: e.Name, Backend: ix.Backend, IndexedVersion: ix.Version, Lineage: ix.Lineage,
		IndexedAt: stamp(ix.At), Resources: []IndexResource{}, Diagnostics: []Diagnostic{}}
	if ix.Version == 0 {
		doc.IndexedAt = ""
	}
	if ix.Drift > 0 {
		doc.OutsideWrite = &OutsideWrite{Serial: ix.Drift, SeenAt: stamp(ix.DriftAt)}
	}
	for _, row := range ix.Rows {
		doc.Resources = append(doc.Resources, IndexResource{Address: row.Address, Type: row.Type, Provider: row.Provider, ID: row.ID, ARN: row.ARN,
			Identifier: row.Identifier, Region: row.Region, Namespace: row.Namespace, ModifyIndex: row.ModifyIndex})
	}
	if doc.Shared, err = s.sharedResources(r.Context(), reqOf(r).principal, e.Name, stack, ix.Rows); err != nil {
		s.dbFailed(w, r, FormatStateIndex, err)
		return
	}
	s.reply(w, http.StatusOK, doc)
}
