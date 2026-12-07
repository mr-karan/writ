package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
)

const (
	FormatStateMoveRequest = "writ.state-move-request/v0"
	FormatStateMove        = "writ.state-move/v0"
)

type StateMoveRequest struct {
	Format string `json:"format"`
	Env    string `json:"env"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type StateMoveDoc struct {
	Format      string       `json:"format"`
	OK          bool         `json:"ok"`
	Env         string       `json:"env"`
	From        string       `json:"from"`
	To          string       `json:"to"`
	Version     int64        `json:"version"`
	Serial      int64        `json:"serial"`
	Lineage     string       `json:"lineage"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

func (s *Server) moveState(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	pr := req.principal
	var body StateMoveRequest
	if err := s.readBody(r, &body); err != nil {
		s.refuseBody(w, r, FormatStateMove, err)
		return
	}
	if body.Format != FormatStateMoveRequest {
		s.refuse(w, r, FormatStateMove, diag.Usage, http.StatusBadRequest, "send a request with format %s", FormatStateMoveRequest)
		return
	}
	env, ok := s.target(w, r, FormatStateMove, body.Env, body.From)
	if !ok {
		return
	}
	if err := CheckStackName(body.To); err != nil {
		s.refuse(w, r, FormatStateMove, diag.Usage, http.StatusBadRequest, "%v", err)
		return
	}
	from, to := body.From, body.To
	audit := &req.entry
	audit.Op, audit.Env, audit.Stacks = string(authz.Adopt), env.Name, []string{from, to}
	switch {
	case pr.tok != nil:
		s.refuse(w, r, FormatStateMove, diag.Denied, http.StatusForbidden, "sign in as a person to move state because CI jobs can't move it")
		return
	case from == to:
		s.refuse(w, r, FormatStateMove, diag.Usage, http.StatusBadRequest, "choose a different destination because both stack names are %s@%s", from, env.Name)
		return
	case !control.ValidOverrideReason(body.Reason):
		s.refuse(w, r, FormatStateMove, diag.Usage, http.StatusBadRequest, "give a reason of %d to %d characters, such as the ticket for the move", control.MinOverride, control.MaxReason)
		return
	}
	var grants []int
	for _, op := range []authz.Op{authz.Adopt, authz.Admin} {
		grant := s.cfg.Policy.Decide(pr.teams, op, audit.Stacks, env.Name, nil)
		if !grant.Allowed {
			s.refuse(w, r, FormatStateMove, diag.Denied, http.StatusForbidden, "ask an administrator for the %s grant on both %s@%s and %s@%s to move state", op, from, env.Name, to, env.Name)
			return
		}
		grants = append(grants, grant.Grants...)
	}
	slices.Sort(grants)
	audit.Decision, audit.Grants = control.Allowed, oneBased(slices.Compact(grants))
	audit.Status, audit.At, audit.Elapsed = http.StatusOK, req.start, s.now().Sub(req.start)
	audit.Reason = strings.TrimSpace(body.Reason)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	result, err := s.store.MoveState(ctx, control.StateMove{Env: env.Name, From: from, To: to, Audit: *audit,
		Reseal: func(version int64, state, set []byte) ([]byte, []byte, error) {
			return s.resealMovedState(env.Name, from, to, version, state, set)
		}})
	switch busy, _ := errors.AsType[*control.StateMoveBusy](err); {
	case busy != nil:
		switch busy.Cause {
		case control.ErrStateLocked:
			s.refuse(w, r, FormatStateMove, diag.State, http.StatusConflict, "wait for the state lock on %s@%s to be released before moving state", busy.Stack, env.Name)
		case control.ErrApplyRuns:
			s.refuse(w, r, FormatStateMove, diag.State, http.StatusConflict, "wait for the apply of %s@%s to end before moving state", busy.Stack, env.Name)
		case control.ErrPlanRuns:
			s.refuse(w, r, FormatStateMove, diag.State, http.StatusConflict, "wait for the plan of %s@%s to end before moving state", busy.Stack, env.Name)
		default:
			s.dbFailed(w, r, FormatStateMove, err)
		}
	case errors.Is(err, control.ErrNotFound):
		s.refuse(w, r, FormatStateMove, diag.State, http.StatusNotFound, "use a source with state on Writ's http backend because %s@%s has none", from, env.Name)
	case errors.Is(err, control.ErrHTTPState), errors.Is(err, control.ErrMigrated):
		s.refuse(w, r, FormatStateMove, diag.State, http.StatusConflict, "choose an unused destination because %s@%s already has http state or a migration from S3", to, env.Name)
	case errors.Is(err, control.ErrS3MoveSource):
		s.refuse(w, r, FormatStateMove, diag.State, http.StatusConflict, "run writ state migrate %s --env %s first, because Writ has read live S3 state for %s@%s and a move needs the source on Writ's http backend", from, env.Name, from, env.Name)
	case errors.Is(err, control.ErrS3State):
		s.refuse(w, r, FormatStateMove, diag.State, http.StatusConflict, "choose an unused destination because Writ has read state of %s@%s on S3", to, env.Name)
	case errors.Is(err, errResealState):
		s.log.Error("reseal moved state", "request", req.id, "err", err)
		s.refuse(w, r, FormatStateMove, diag.Internal, http.StatusInternalServerError, "check the server log for request %s because Writ couldn't reseal the state of %s@%s", req.id, from, env.Name)
	case err != nil:
		s.refuseStateMove(w, r, FormatStateMove, err)
	default:
		req.audited = true
		s.reply(w, http.StatusOK, StateMoveDoc{Format: FormatStateMove, OK: true, Env: env.Name, From: from, To: to,
			Version: result.Version, Serial: result.Serial, Lineage: result.Lineage, Diagnostics: []Diagnostic{}})
	}
}

var errResealState = errors.New("reseal state")

func (s *Server) resealMovedState(env, from, to string, version int64, state, set []byte) ([]byte, []byte, error) {
	key, err := s.stateKey(env)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errResealState, err)
	}
	plain, err := key.OpenState(state, env, from, version)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errResealState, err)
	}
	defer clear(plain)
	if set != nil {
		secrets, err := key.OpenIndexSecrets(set, env, from, version)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", errResealState, err)
		}
		set = key.SealIndexSecrets(secrets, env, to, version)
	}
	return key.SealState(plain, env, to, version), set, nil
}

func (s *Server) refuseStateMove(w http.ResponseWriter, r *http.Request, format string, err error) {
	if moved, ok := errors.AsType[*control.MovedStateError](err); ok {
		s.refuse(w, r, format, diag.State, http.StatusConflict, "%v", moved)
		return
	}
	s.dbFailed(w, r, format, err)
}

func movedStateVerdict(moved *control.MovedStateError) applyCheck {
	return blockApply(ApplyStackMoved, diag.State, http.StatusConflict, moved.Error(), "")
}
