package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
)

const (
	// FormatStateMigrateRequest is the body of POST /v1/state/migrate.
	FormatStateMigrateRequest = "writ.state-migrate-request/v0"
	// FormatStateMigrate is the answer of POST /v1/state/migrate.
	FormatStateMigrate = "writ.state-migrate/v0"
	// FormatStatePullRequest is the body of POST /v1/state/pull.
	FormatStatePullRequest = "writ.state-pull-request/v0"
	// FormatStatePull is the answer of POST /v1/state/pull.
	FormatStatePull = "writ.state-pull/v0"
)

// StateMigrateRequest is writ.state-migrate-request/v0: the stack@env
// whose state on S3 moves to the http backend, and why.
type StateMigrateRequest struct {
	Format string `json:"format"`
	Env    string `json:"env"`
	Stack  string `json:"stack"`
	Reason string `json:"reason"`
}

// StateMigrateDoc is writ.state-migrate/v0: the serial a migration moved,
// the state version it became, the code whose backend block pointed to
// it, and how many rows of the state index it read.
type StateMigrateDoc struct {
	Format string `json:"format"`
	OK     bool   `json:"ok"`
	Stack  string `json:"stack"`
	Env    string `json:"env"`
	// Version is the state version on the http backend that the state
	// became.
	Version     int64        `json:"version"`
	Serial      int64        `json:"serial"`
	Lineage     string       `json:"lineage"`
	Repo        string       `json:"repo"`
	Commit      string       `json:"commit"`
	Resources   int          `json:"resources"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// StatePullRequest is writ.state-pull-request/v0: the stack@env whose
// newest state on the http backend a person reads, and why.
type StatePullRequest struct {
	Format string `json:"format"`
	Env    string `json:"env"`
	Stack  string `json:"stack"`
	Reason string `json:"reason"`
}

// StatePullDoc is writ.state-pull/v0: the newest state version of a
// stack@env on the http backend, unsealed. State holds every secret the
// state holds.
type StatePullDoc struct {
	Format      string          `json:"format"`
	OK          bool            `json:"ok"`
	Stack       string          `json:"stack"`
	Env         string          `json:"env"`
	Version     int64           `json:"version"`
	Serial      int64           `json:"serial"`
	Lineage     string          `json:"lineage"`
	State       json.RawMessage `json:"state"`
	Diagnostics []Diagnostic    `json:"diagnostics"`
}

// MigrateNext is what a person does after a migration, which its answer
// and writ state migrate state.
const MigrateNext = `switch the stack's code to backend "http" {} and merge it: writ serve now refuses each plan of the stack@env whose code keeps its state on S3, and never writes or deletes the S3 object`

// migrateState is POST /v1/state/migrate: a person with adopt on a
// stack@env on S3 moves its newest state to the http backend. A run
// pulls the state with the plan role, as an adoption does, with the
// files of the stack at the head of its repository's default branch,
// whose backend block must still be "s3". The pulled state becomes the
// stack@env's first state version, sealed as the http backend seals a
// state, with a secret set, the state index, and the audit row, in one
// transaction.
func (s *Server) migrateState(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	pr := req.principal
	var body StateMigrateRequest
	if err := s.readBody(r, &body); err != nil {
		s.refuseBody(w, r, FormatStateMigrate, err)
		return
	}
	if body.Format != FormatStateMigrateRequest {
		s.refuse(w, r, FormatStateMigrate, diag.Usage, http.StatusBadRequest, "the body's format is %q, not %s", trunc(body.Format), FormatStateMigrateRequest)
		return
	}
	e, ok := s.target(w, r, FormatStateMigrate, body.Env, body.Stack)
	if !ok {
		return
	}
	env, stack := e.Name, body.Stack
	switch {
	case len(body.Reason) < control.MinOverride || len(body.Reason) > 500:
		s.refuse(w, r, FormatStateMigrate, diag.Usage, http.StatusBadRequest, "a migration's reason needs %d to 500 characters, such as the ticket", control.MinOverride)
		return
	case pr.tok != nil:
		s.refuse(w, r, FormatStateMigrate, diag.Denied, http.StatusForbidden, "a migration is a person's: a CI job cannot migrate a state")
		return
	}
	if !s.decide(w, r, FormatStateMigrate, authz.Adopt, stack, env) {
		return
	}
	if s.exec == nil {
		s.refuse(w, r, FormatStateMigrate, diag.Usage, http.StatusConflict, "this writ serve runs no OpenTofu, so it cannot read a state to migrate: its config needs a tofu { } block")
		return
	}
	if m, err := s.store.StateMigrationOf(r.Context(), env, stack); err == nil {
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "%s@%s was migrated already: serial %d of lineage %s moved to the http backend at %s", stack, env, m.Serial, m.Lineage, stamp(m.At))
		return
	} else if !errors.Is(err, control.ErrNotFound) {
		s.dbFailed(w, r, FormatStateMigrate, err)
		return
	}
	if v, err := s.store.LatestVersion(r.Context(), env, stack); err == nil {
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "writ serve keeps state version %d of %s@%s on the http backend already, so there is nothing to migrate", v, stack, env)
		return
	} else if !errors.Is(err, control.ErrNotFound) {
		s.dbFailed(w, r, FormatStateMigrate, err)
		return
	}
	want, err := s.store.NewestStateOf(r.Context(), env, stack, control.BackendS3)
	switch {
	case errors.Is(err, control.ErrNotFound):
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusNotFound, "writ serve has read no serial of the state of %s@%s on S3: plan the stack while its code has backend \"s3\", then migrate", stack, env)
		return
	case err != nil:
		s.dbFailed(w, r, FormatStateMigrate, err)
		return
	case !want.HasSet:
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "serial %d of the state of %s@%s on S3 has no secret set: it was written outside writ serve or before it, so adopt it first with writ state adopt %s --env %s --serial %d --reason REASON, then migrate",
			want.Serial, stack, env, stack, env, want.Serial)
		return
	case want.Applying != "":
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "an apply of %s@%s runs, run %s, which may write a newer state: migrate after it ends", stack, env, want.Applying)
		return
	}
	if !s.claim(pr.key()) {
		s.refuse(w, r, FormatStateMigrate, diag.Usage, http.StatusTooManyRequests,
			"writ serve is running %d plans for %s or %d in all; try again when one ends", s.cfg.Limits.PlansPerPrincipal, pr.info.Display, s.cfg.Limits.Plans)
		return
	}
	defer s.release(pr.key())
	// The answer must fit the server's write timeout.
	ctx, cancel := context.WithTimeout(r.Context(), MaxWait)
	defer cancel()
	got, err := s.adoptRun(ctx, adoption{env: env, stack: stack, backend: control.BackendS3, want: want, p: pr, migrate: true})
	if err != nil {
		class := diag.Usage
		if ce, ok := errors.AsType[*classedError](err); ok {
			class = ce.class
		}
		if ctx.Err() != nil && r.Context().Err() == nil {
			err = fmt.Errorf("the migration ran past %s, so writ serve kept nothing of it: run it again: %w", shortDuration(MaxWait), err)
		}
		s.refuse(w, r, FormatStateMigrate, class, http.StatusConflict, "%v", err)
		return
	}
	en := &req.entry
	en.Kind, en.Status, en.At = "state-migrate", http.StatusOK, req.start
	en.Reason = fmt.Sprintf("migrated serial %d of lineage %s of the state of %s@%s from S3 to state version %d on the http backend: %s",
		want.Serial, want.Lineage, stack, env, control.MigratedVersion, body.Reason)
	en.Elapsed = s.now().Sub(req.start)
	sctx, scancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer scancel()
	err = s.store.MigrateState(sctx, control.StateMigrate{Env: env, Stack: stack, Lineage: want.Lineage, Serial: want.Serial, Seq: got.seq,
		SHA256: got.sha256, Sealed: got.state, Set: got.sealed, Rows: got.rows, Person: pr.info.Person, At: s.now(), Audit: *en})
	switch {
	case errors.Is(err, control.ErrNotNewest):
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "the state of %s@%s on S3 moved while the migration read it, so writ serve kept nothing: migrate again", stack, env)
		return
	case errors.Is(err, control.ErrUnadopted):
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "serial %d of the state of %s@%s on S3 has no secret set, so writ serve kept nothing: adopt it first with writ state adopt", want.Serial, stack, env)
		return
	case errors.Is(err, control.ErrApplyRuns):
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "an apply of %s@%s runs, which may write a newer state: migrate after it ends", stack, env)
		return
	case errors.Is(err, control.ErrMigrated), errors.Is(err, control.ErrHTTPState):
		s.refuse(w, r, FormatStateMigrate, diag.State, http.StatusConflict, "%s@%s got a state on the http backend while the migration read the state, so writ serve kept nothing", stack, env)
		return
	case err != nil:
		s.dbFailed(w, r, FormatStateMigrate, err)
		return
	}
	req.audited = true
	doc := StateMigrateDoc{Format: FormatStateMigrate, OK: true, Stack: stack, Env: env, Version: control.MigratedVersion, Serial: want.Serial, Lineage: want.Lineage,
		Repo: got.repo, Commit: got.commit, Resources: len(got.rows), Diagnostics: []Diagnostic{{"warning", string(diag.State), AdoptLimit}}}
	s.log.Warn("state migrated", "request", req.id, "stack", stack, "env", env, "serial", want.Serial, "lineage", want.Lineage,
		"person", pr.info.Person, "reason", body.Reason)
	s.reply(w, http.StatusOK, doc)
}

// pullState is POST /v1/state/pull: a person with admin on a stack@env
// reads its newest state on the http backend, unsealed, with every secret
// it holds. It is the way out when Writ cannot run the stack. Its audit
// row, with the person's reason, commits before the state is sent.
func (s *Server) pullState(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	pr := req.principal
	var body StatePullRequest
	if err := s.readBody(r, &body); err != nil {
		s.refuseBody(w, r, FormatStatePull, err)
		return
	}
	if body.Format != FormatStatePullRequest {
		s.refuse(w, r, FormatStatePull, diag.Usage, http.StatusBadRequest, "the body's format is %q, not %s", trunc(body.Format), FormatStatePullRequest)
		return
	}
	e, ok := s.target(w, r, FormatStatePull, body.Env, body.Stack)
	if !ok {
		return
	}
	env, stack := e.Name, body.Stack
	switch {
	case len(body.Reason) < control.MinOverride || len(body.Reason) > 500:
		s.refuse(w, r, FormatStatePull, diag.Usage, http.StatusBadRequest, "a pull's reason needs %d to 500 characters, such as the incident", control.MinOverride)
		return
	case pr.tok != nil:
		s.refuse(w, r, FormatStatePull, diag.Denied, http.StatusForbidden, "a pull is a person's: a CI job cannot read a state")
		return
	}
	if !s.decide(w, r, FormatStatePull, authz.Admin, stack, env) {
		return
	}
	v, err := s.store.LatestState(r.Context(), env, stack)
	switch {
	case errors.Is(err, control.ErrNotFound):
		s.refuse(w, r, FormatStatePull, diag.State, http.StatusNotFound, "writ serve keeps no state version of %s@%s on the http backend; a stack on S3 keeps its state in its bucket", stack, env)
		return
	case err != nil:
		s.dbFailed(w, r, FormatStatePull, err)
		return
	}
	key, err := s.stateKey(env)
	var raw []byte
	if err == nil {
		raw, err = key.OpenState(v.Sealed, env, stack, v.Version)
	}
	if err != nil {
		s.log.Error("open a state to pull", "request", req.id, "stack", stack, "env", env, "version", v.Version, "err", err)
		s.refuse(w, r, FormatStatePull, diag.Internal, http.StatusInternalServerError, "writ serve could not unseal state version %d of %s@%s; see the server's log", v.Version, stack, env)
		return
	}
	doc := StatePullDoc{Format: FormatStatePull, OK: true, Stack: stack, Env: env, Version: v.Version, Serial: v.Serial, Lineage: v.Lineage, State: raw, Diagnostics: []Diagnostic{}}
	b, err := json.Marshal(doc)
	if err != nil {
		s.refuse(w, r, FormatStatePull, diag.State, http.StatusConflict, "state version %d of %s@%s is not JSON, so writ serve cannot send it", v.Version, stack, env)
		return
	}
	en := req.entry
	en.Kind, en.Status = "state-pull", http.StatusOK
	en.Reason = fmt.Sprintf("pulled state version %d of %s@%s, serial %d of lineage %s: %s", v.Version, stack, env, v.Serial, v.Lineage, body.Reason)
	if err := s.commitAhead(r, req, en); err != nil {
		return
	}
	s.log.Warn("state pulled", "request", req.id, "stack", stack, "env", env, "version", v.Version, "person", pr.info.Person, "reason", body.Reason)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(b, '\n'))
}

// stateHome refuses a plan or an apply of stack@env whose code keeps its
// state on backend where writ serve does not keep it: on S3 after writ
// state migrate moved it to the http backend, and on the http backend
// before a migration, when writ serve has read a serial of it on S3 and
// keeps no state version, so the plan would create every resource again.
func (s *Server) stateHome(ctx context.Context, env, stack, backend string) error {
	h, err := s.store.StateHomeOf(ctx, env, stack)
	if err != nil {
		return fmt.Errorf("read where writ serve keeps the state of %s@%s: %w", stack, env, err)
	}
	switch {
	case backend == control.BackendS3 && h.Migrated != nil:
		return &classedError{diag.State, fmt.Errorf("the state of %s@%s moved to writ serve's http backend: writ state migrate moved serial %d of lineage %s at %s, and writ serve no longer reads or writes the S3 object; "+
			"switch the stack's code to backend \"http\" {}", stack, env, h.Migrated.Serial, h.Migrated.Lineage, stamp(h.Migrated.At))}
	case backend == control.BackendHTTP && !h.HTTP && h.S3Serial > 0:
		return &classedError{diag.State, fmt.Errorf("the code of %s@%s has backend \"http\", and writ serve keeps no state of it there but read serial %d of its state on S3, so this plan would create every resource again; "+
			"run writ state migrate %s --env %s --reason REASON while the default branch still has backend \"s3\", then switch to backend \"http\" {}", stack, env, h.S3Serial, stack, env)}
	}
	return nil
}
