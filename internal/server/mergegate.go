package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/oidc"
	"github.com/mr-karan/writ/internal/repo"
)

// The merge gate keeps a merge request from planning a stack whose merged
// changes on the default branch are not applied yet, since its preview
// would bundle them with its own. It only reads: it never blocks a merge
// itself. The forge's "pipelines must succeed" setting, with a merge
// method that asks for a rebase after each merge, makes the failed job
// block the merge.

// MergeGate is the merge gate's answer to a plan of a merge request's
// pipeline that it did not let plan.
type MergeGate struct {
	// Outcome is GateUnchanged, GateClosed, GatePlanning, or GateApplying.
	Outcome string `json:"outcome"`
	// Env and Stack are the stack@env the plan was for.
	Env   string `json:"env"`
	Stack string `json:"stack"`
	// Head is the default branch's head commit the gate compared the
	// merge request's commit with.
	Head string `json:"head"`
	// Plan is the default-branch plan that holds the gate, and URL its
	// page in the control UI; "" when there is none.
	Plan string `json:"plan,omitempty"`
	URL  string `json:"url,omitempty"`
}

// The merge gate's outcomes. A job asks again after GatePlanning and
// GateApplying, as the answer changes once the plan or its run ends.
const (
	// GateUnchanged: the merge request leaves the stack as the default
	// branch holds it, so Writ makes no plan.
	GateUnchanged = "unchanged"
	// GateClosed: the default branch's plan of the stack waits for its
	// apply.
	GateClosed = "closed"
	// GatePlanning: Writ is planning the default branch's changes to the
	// stack, or will once its poll reads them.
	GatePlanning = "planning"
	// GateApplying: the default branch's plan of the stack is applying.
	GateApplying = "applying"
)

// RetryMergeGate marks a 409 of the merge gate that a job may send again
// unchanged: GatePlanning and GateApplying.
const RetryMergeGate = "merge-gate"

// mergeGateRetry is how long a job waits before it asks again.
const mergeGateRetry = 20

// gateSkipped is the origin key a plan made with skip_merge_gate carries.
const gateSkipped = "merge_gate"

// mergeRequestJob reports whether p is the CI job of a GitLab merge
// request's pipeline, the job the merge gate checks. A GitHub pull
// request's run is not checked yet: its workflow has no way to skip the
// gate.
func (p *principal) mergeRequestJob() bool {
	if p.tok == nil || p.tok.Kind != oidc.GitLabCI {
		return false
	}
	v, _ := p.tok.Claims.String("pipeline_source")
	return v == "merge_request_event"
}

// withGateSkipped is origin with the mark that the job skipped the merge
// gate.
func withGateSkipped(origin json.RawMessage) json.RawMessage {
	o := map[string]any{}
	_ = json.Unmarshal(origin, &o)
	o[gateSkipped] = "skipped"
	b, err := json.Marshal(o)
	if err != nil {
		return origin
	}
	return b
}

// skippedGate reports whether a plan's origin says its job skipped the
// merge gate.
func skippedGate(origin json.RawMessage) bool {
	var o map[string]any
	return json.Unmarshal(origin, &o) == nil && o[gateSkipped] == "skipped"
}

// mergeGate decides whether a merge request's pipeline may plan stack in
// env at in's commit, and answers the request itself when it may not:
//
//   - The stack's sources at the commit equal those at the default
//     branch's head: the merge request does not change the stack, so the
//     job needs no plan. 200 and GateUnchanged.
//   - They equal the sources the stack's newest default-branch plan that
//     applied or found no changes was made from, or the head's sources
//     are those: nothing merged waits, or the merge request takes it back.
//     The job plans.
//   - The default branch's newest plan of the head's sources waits for
//     its apply: 409 and GateClosed, or GateApplying while it applies.
//     Writ has yet to plan the head's sources, or plans them again after
//     that plan expired: 409 and GatePlanning.
//   - Otherwise, such as when that plan failed or was refused, so a fix
//     can merge, or when Writ knows no default-branch plan of the stack,
//     the job plans.
//
// The default branch's head is read from the forge, as a poll may not
// have read the newest merge; a poll is asked for when it has not. A
// commit whose sources Writ cannot read plans, and its plan reports why.
func (s *Server) mergeGate(w http.ResponseWriter, r *http.Request, in *planInput, env, stack string) bool {
	ctx, cancel := context.WithTimeout(r.Context(), commitReadTimeout)
	defer cancel()
	mine, err := s.commitSources(ctx, in.repo, in.client, in.source.Commit, stack)
	if err != nil {
		return true
	}
	in.sources = &mine
	hctx, hcancel := context.WithTimeout(ctx, forge.CallTimeout)
	head, err := in.client.Head(hctx, in.repo.ProjectID, in.repo.DefaultBranch)
	hcancel()
	if err != nil {
		rerr := forgeRefusal(err)
		rerr.retry(w)
		s.refuse(w, r, FormatRemotePlan, rerr.class, rerr.status, "writ serve could not read the head of %s of repository %s to check the merge gate: %v", in.repo.DefaultBranch, in.repo.Name, err)
		return false
	}
	if head != in.repo.Head {
		s.queuePoll(in.repo.Name)
	}
	gate := MergeGate{Env: env, Stack: stack, Head: head}
	at, ok, err := s.stackSourcesAt(ctx, in.repo, in.client, head, stack)
	switch {
	case err != nil:
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusServiceUnavailable, "writ serve could not read the sources of %s at %s, the head of %s, to check the merge gate: %v", stack, forge.Short(head), in.repo.DefaultBranch, err)
		return false
	case !ok:
		return true
	case at.Digest == mine.Digest:
		gate.Outcome = GateUnchanged
		req := reqOf(r)
		req.entry.Status, req.entry.Summary = http.StatusOK, "merge gate: the merge request leaves the stack unchanged"
		s.reply(w, http.StatusOK, RemotePlan{Format: FormatRemotePlan, OK: true, MergeGate: &gate, Diagnostics: []Diagnostic{}})
		return false
	}
	known, err := s.store.DefaultBranchPlans(r.Context(), env, stack, s.now())
	if err != nil {
		s.dbFailed(w, r, FormatRemotePlan, err)
		return false
	}
	newest := known.Newest
	if newest == nil || known.Settled == at.Digest || known.Settled == mine.Digest {
		return true
	}
	where := stack + "@" + env
	if newest.SourceDigest == at.Digest {
		gate.Plan = cmpOr(newest.ID, newest.Ref)
		gate.URL = s.planLink(gate.Plan)
		page := ""
		if gate.URL != "" {
			page = " (" + gate.URL + ")"
		}
		switch newest.Status {
		case control.Ready:
			gate.Outcome = GateClosed
			s.refuseGate(w, r, gate, "%s has merged changes that are not applied. Apply plan %s first%s, then retry this job.", where, forge.Short(gate.Plan), page)
			return false
		case control.Applying:
			gate.Outcome = GateApplying
			s.refuseGate(w, r, gate, "%s has merged changes that plan %s%s is applying. Retry this job when its run ends.", where, forge.Short(gate.Plan), page)
			return false
		case control.Planning:
		case control.Expired:
			// Writ plans the default branch again.
			gate.Plan, gate.URL = "", ""
		default:
			return true
		}
	}
	gate.Outcome = GatePlanning
	s.refuseGate(w, r, gate, "%s has merged changes that are not applied. Writ is planning the default branch: apply that plan first, then retry this job.", where)
	return false
}

// refuseGate answers a plan the merge gate holds with 409 and the gate's
// answer, marked to ask again while a plan or a run will change it.
func (s *Server) refuseGate(w http.ResponseWriter, r *http.Request, gate MergeGate, msg string, args ...any) {
	req := reqOf(r)
	text := fmt.Sprintf(msg, args...)
	req.entry.Decision, req.entry.Reason, req.entry.Summary = control.Refused, text, "merge gate: "+gate.Outcome
	if gate.Outcome != GateClosed {
		w.Header().Set(RetryHeader, RetryMergeGate)
		w.Header().Set("Retry-After", strconv.Itoa(mergeGateRetry))
	}
	s.reply(w, http.StatusConflict, RemotePlan{Format: FormatRemotePlan, MergeGate: &gate, Diagnostics: []Diagnostic{{"error", string(diag.Usage), text}}})
}

// stackSourcesAt is the sources of stack at commit, and false when the
// commit holds no OpenTofu stack in the stack's directory, as before the
// merge that adds it.
func (s *Server) stackSourcesAt(ctx context.Context, r control.Repo, c forge.Client, commit, stack string) (repo.TofuStack, bool, error) {
	dir, ok := stackDir(r, stack)
	if !ok {
		return repo.TofuStack{}, false, nil
	}
	snap, err := s.commitSnapshot(ctx, r, c, commit)
	if err != nil {
		return repo.TofuStack{}, false, err
	}
	if !repo.IsTofu(snap, dir) {
		return repo.TofuStack{}, false, nil
	}
	ts, err := repo.TofuSources(ctx, c, r.ProjectID, snap, dir, s.store, repo.DefaultLimits)
	if err != nil {
		return repo.TofuStack{}, false, err
	}
	s.keepBlobs(r.Name, snap)
	return ts, true, nil
}
