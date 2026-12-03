package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/server"
)

// ApproveOptions are the flags of `writ approve --remote`.
type ApproveOptions struct {
	JSON bool
	// ID is the plan to approve, or with Withdraw the plan whose approval
	// to take back.
	ID string
	// Pipeline approves every live plan of the CI job's own pipeline.
	Pipeline bool
	Withdraw bool
}

// Approve approves a plan writ serve keeps, every plan of the CI job's
// pipeline, or withdraws an approval.
func (a *App) Approve(ctx context.Context, o ApproveOptions) (err error) {
	defer escapeError(&err, o.JSON)
	switch {
	case o.Pipeline && (o.ID != "" || o.Withdraw):
		return usagef("--pipeline approves the plans of the CI job's pipeline, and takes no plan id or --withdraw")
	case !o.Pipeline && o.ID == "":
		return usagef("approve takes a plan id, or --pipeline in a CI job")
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	method, path, body := http.MethodPost, "/v1/plans/"+url.PathEscape(o.ID)+"/approvals", []byte(nil)
	switch {
	case o.Pipeline:
		path, body = "/v1/approvals", []byte(`{"format":"`+server.FormatApproveReq+`","pipeline":true}`)
	case o.Withdraw:
		method, path = http.MethodDelete, "/v1/plans/"+url.PathEscape(o.ID)+"/approvals/mine"
	}
	status, resp, err := r.call(ctx, method, path, body, remoteTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return a.remoteFailed(o.JSON, resp)
	}
	var doc server.ApproveDoc
	if err := json.Unmarshal(resp, &doc); err != nil || doc.Format != server.FormatApprove {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatApprove)
	}
	if o.JSON {
		_, err := a.opts.Stdout.Write(resp)
		return err
	}
	out := a.humanOutput()
	verb := "Approved"
	if o.Withdraw {
		verb = "Withdrew your approval of"
	}
	for _, p := range doc.Plans {
		if p.Status == server.PlanNoChanges {
			fmt.Fprintf(out, "Plan %s for %s (%s) changes no resource, so it takes no approval.\n", p.ID, p.Env, escapeHuman(p.Stack, false))
			continue
		}
		var by []string
		for _, ap := range p.ApprovedBy {
			by = append(by, ap.Display)
		}
		fmt.Fprintf(out, "%s plan %s for %s (%s): %d of %d approvals%s, %s.\n", verb, p.ID, p.Env, escapeHuman(p.Stack, false), len(p.ApprovedBy), p.Need,
			withWho(by), p.Status)
	}
	return nil
}

// RejectOptions are the flags of `writ reject --remote`.
type RejectOptions struct {
	JSON   bool
	ID     string
	Reason string
}

// Reject ends a plan writ serve keeps, with a reason, so it is never
// approved or applied.
func (a *App) Reject(ctx context.Context, o RejectOptions) (err error) {
	defer escapeError(&err, o.JSON)
	if n := len(o.Reason); n < control.MinOverride || n > control.MaxReason {
		return usagef("reject takes --reason, of %d to %d characters: why the plan should not apply", control.MinOverride, control.MaxReason)
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(server.RejectRequest{Format: server.FormatRejectReq, Reason: o.Reason})
	status, resp, err := r.call(ctx, http.MethodPost, "/v1/plans/"+url.PathEscape(o.ID)+"/reject", body, remoteTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return a.remoteFailed(o.JSON, resp)
	}
	var doc server.RemotePlan
	if err := json.Unmarshal(resp, &doc); err != nil || doc.Format != server.FormatRemotePlan || doc.Plan == nil {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatRemotePlan)
	}
	if o.JSON {
		_, err := a.opts.Stdout.Write(resp)
		return err
	}
	p := doc.Plan
	var stacks []string
	for _, st := range p.Stacks {
		stacks = append(stacks, st.Stack)
	}
	fmt.Fprintf(a.humanOutput(), "Rejected plan %s for %s (%s): %s.\n", p.ID, p.Env, escapeHuman(strings.Join(stacks, ", "), false), escapeHuman(strings.TrimRight(o.Reason, "."), false))
	return nil
}

func withWho(by []string) string {
	if len(by) == 0 {
		return ""
	}
	return " (" + escapeHuman(strings.Join(by, ", "), false) + ")"
}

// RemoteApplyOptions are the flags of `writ apply --remote`.
type RemoteApplyOptions struct {
	JSON bool
	// ID is the plan to apply. Empty with Merged applies the approved plan
	// whose sources equal the merged commit's, and empty with Yes plans
	// first.
	ID       string
	Override string
	// Merged applies after a merge: the plan of Stack in the environment
	// whose sources equal Commit's, a commit of Repo's default branch. A
	// CI job's token names its own repository and commit.
	Merged       bool
	Stack        string
	Repo, Commit string
	// Latest selects a saved default-branch plan for this directory.
	// Yes confirms it. In the legacy mode Yes first creates a plan.
	Latest bool
	Yes    bool
	Plan   RemotePlanOptions
}

// RemoteApply asks writ serve to apply a plan it keeps, and follows the
// run until it ends. The run belongs to writ serve: the first interrupt
// stops following it, and the run goes on.
func (a *App) RemoteApply(ctx context.Context, o RemoteApplyOptions) (err error) {
	defer escapeError(&err, o.JSON)
	n := 0
	for _, set := range []bool{o.ID != "", o.Merged, o.Latest || o.Yes && o.ID == ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return usagef("apply --remote takes a plan id, --merged, or --yes")
	}
	if o.Override != "" && o.ID == "" {
		return usagef("--override goes with a plan id: writ apply --remote ID --override REASON")
	}
	var r *remote
	req := server.RunRequest{Format: server.FormatRunRequest, Plan: o.ID, Override: o.Override}
	switch {
	case o.Merged:
		if o.Commit != "" && !forge.IsSHA(o.Commit) {
			return usagef("--commit %q is not a commit's full id", o.Commit)
		}
		if o.Stack == "" {
			return usagef("--merged needs --stack, the stack to apply")
		}
		if r, err = a.remote(ctx); err != nil {
			return err
		}
		if a.opts.Env == "" && !r.dev {
			return usagef("--merged needs --env")
		}
		req.Env, req.Stacks, req.Merged = a.opts.Env, []string{o.Stack}, &server.MergedRequest{Repo: o.Repo, Commit: o.Commit}
	case o.Latest:
		var doc []byte
		var p *server.PlanInfo
		if r, doc, p, err = a.selectApplyPlan(ctx, o); err != nil {
			return err
		}
		if p.Status == "no-changes" {
			return a.printRemotePlan(o.JSON, doc, true)
		}
		confirmed, err := a.confirmApply(o, p, doc)
		if err != nil || !confirmed {
			return err
		}
		req.Plan = p.ID
	case o.Yes && o.ID == "":
		var doc []byte
		if r, doc, err = a.sendRemotePlan(ctx, o.Plan); err != nil {
			return err
		}
		var p server.RemotePlan
		if err := json.Unmarshal(doc, &p); err != nil || p.Plan == nil {
			return fmt.Errorf("writ serve sent a plan that is not %s", server.FormatRemotePlan)
		}
		// With --json, stdout holds one document: the plan when no run
		// follows, else the run. An approved plan always runs: one with no
		// resource change still changes an output, a move, or state. A
		// plan that changes nothing has nothing to apply, which is no
		// failure.
		switch p.Plan.Status {
		case "approved":
		case "no-changes":
			return a.printRemotePlan(o.JSON, doc, true)
		default:
			return cmpOrFailed(a.printRemotePlan(o.JSON, doc, true))
		}
		if !o.JSON {
			io.WriteString(a.humanOutput(), p.Text)
			fmt.Fprintln(a.humanOutput())
		}
		req.Plan = p.Plan.ID
		r.explain("Plan", req.Plan, "created by --yes")
	default:
		if r, err = a.remote(ctx); err != nil {
			return err
		}
		r.explain("Plan", req.Plan, "specified on the command line")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	run, nothing, err := a.startRemoteRun(ctx, r, body, server.NewApplyKey(a.opts.Now()), o.JSON)
	if err != nil {
		return err
	}
	if nothing != nil {
		if o.JSON {
			_, err := a.opts.Stdout.Write(nothing)
			return err
		}
		var doc server.RemoteRun
		_ = json.Unmarshal(nothing, &doc)
		io.WriteString(a.humanOutput(), escapeHuman(doc.Text, true))
		return nil
	}
	if o.Merged {
		r.explain("Plan", run.Plan, "selected by the control plane for the merged commit")
	}
	if o.ID != "" || o.Merged {
		r.explain("Env", run.Env, "environment of the saved plan")
	}
	if !o.JSON {
		fmt.Fprintf(a.humanOutput(), "Run %s of plan %s for %s (%s), by %s%s%s.\n", run.ID, run.Plan, run.Env, escapeHuman(run.Stack, false),
			escapeHuman(run.Actor.Display, false), approvedWords(run), overrideWords(run))
	}
	doc, err := a.waitRun(ctx, r, run.ID)
	if errors.Is(err, errDetached) {
		if o.JSON {
			return fmt.Errorf("stopped following run %s, which goes on; follow it with writ show --remote %s", run.ID, run.ID)
		}
		fmt.Fprintf(a.humanOutput(), "Stopped following run %s. It goes on.\nFollow it with: writ show --remote %s\n", run.ID, run.ID)
		return ErrFailed
	}
	if err != nil {
		return err
	}
	return a.printRemoteRun(o.JSON, doc)
}

func cmpOrFailed(err error) error {
	if err != nil {
		return err
	}
	return ErrFailed
}

func approvedWords(run *server.RunInfo) string {
	if len(run.ApprovedBy) == 0 {
		return ""
	}
	var by []string
	for _, a := range run.ApprovedBy {
		by = append(by, a.Display)
	}
	return ", approved by " + escapeHuman(strings.Join(by, ", "), false)
}

func overrideWords(run *server.RunInfo) string {
	if run.Override == "" {
		return ""
	}
	return ", override: " + escapeHuman(run.Override, false)
}

// startRemoteRun sends POST /v1/runs with the command's key, and sends it again
// after an answer that shows the request started no run: 429, or 503 with
// outcome none. After a 503 with outcome none or a 409 that says the key is
// closed with no run, it sends the request again with a new key, because
// no request with the closed key starts a run. After an answer that does
// not decide, a transport error, a timeout, or a 503 without outcome none,
// it asks the outcome route. The key makes each request of the command
// start one run at most. A 200 started no run because the plan writ serve
// found changes no resource: nothing is its body.
func (a *App) startRemoteRun(ctx context.Context, r *remote, body []byte, key string, asJSON bool) (run *server.RunInfo, nothing []byte, err error) {
	hdr := http.Header{server.ApplyKeyHeader: {key}}
	var last []byte
	for try := range remoteTries {
		if try > 0 && !r.waitRetry(ctx, http.MethodPost, "/v1/runs", try) {
			run, err = a.askOutcome(ctx, r, key, asJSON)
			return run, nil, err
		}
		status, b, err := r.once(ctx, http.MethodPost, "/v1/runs", body, remoteTimeout, hdr)
		if _, redirected := errors.AsType[*redirectError](err); redirected {
			return nil, nil, err
		}
		last = b
		switch {
		case err != nil:
			if !asJSON {
				fmt.Fprintf(a.humanOutput(), "The apply request got no answer: %v\nAsking writ serve whether it started a run.\n", escapeHuman(err.Error(), false))
			}
			run, err = a.askOutcome(ctx, r, key, asJSON)
			return run, nil, err
		case status == http.StatusAccepted:
			var started server.RemoteRun
			if err := json.Unmarshal(b, &started); err != nil || !validRunAnswer(started) {
				return nil, nil, a.unusable("a 202 answer without a usable " + server.FormatRemoteRun + " run" + formatWords(b))
			}
			return started.Run, nil, nil
		case status == http.StatusOK:
			var none server.RemoteRun
			if err := json.Unmarshal(b, &none); err != nil || none.Format != server.FormatRemoteRun || !none.OK || none.Run != nil || none.Plan == "" {
				return nil, nil, a.unusable("a 200 answer without a usable " + server.FormatRemoteRun + " for nothing to apply" + formatWords(b))
			}
			return nil, b, nil
		case keyClosed(status, b):
			if !asJSON {
				fmt.Fprintf(a.humanOutput(), "writ serve closed the key %s with no run. Sending the request again with a new key.\n", key)
			}
			key = server.NewApplyKey(a.opts.Now())
			hdr.Set(server.ApplyKeyHeader, key)
			continue
		case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable && outcomeOf(b) == server.OutcomeNone:
			continue
		case status == http.StatusServiceUnavailable:
			if !asJSON {
				fmt.Fprintln(a.humanOutput(), "writ serve answered 503 and did not say that no run started. Asking it whether one did.")
			}
			run, err = a.askOutcome(ctx, r, key, asJSON)
			return run, nil, err
		default:
			return nil, nil, a.remoteFailed(asJSON, b)
		}
	}
	return nil, nil, a.remoteFailed(asJSON, last)
}

// outcomeOf is the outcome field of a refusal, "" for none.
func outcomeOf(doc []byte) string {
	var head struct {
		Outcome string `json:"outcome"`
	}
	_ = json.Unmarshal(doc, &head)
	return head.Outcome
}

// keyClosed reports whether an answer of POST /v1/runs says that its key
// is closed with no run: a 409, or a 503 with outcome none, with
// key_closed. A 503 with outcome unknown never replaces the key.
func keyClosed(status int, doc []byte) bool {
	var head struct {
		Outcome   string `json:"outcome"`
		KeyClosed bool   `json:"key_closed"`
	}
	if json.Unmarshal(doc, &head) != nil || !head.KeyClosed {
		return false
	}
	return status == http.StatusConflict || status == http.StatusServiceUnavailable && head.Outcome == server.OutcomeNone
}

// askOutcome asks the outcome route whether a key started a run, and asks
// again after a transport error, a 503, or a 429, up to remoteTries times.
// started returns the run. none prints that no run started. When the route
// does not answer, it prints the key and the command that asks later.
func (a *App) askOutcome(ctx context.Context, r *remote, key string, asJSON bool) (*server.RunInfo, error) {
	path := "/v1/apply-requests/" + url.PathEscape(key) + "/outcome"
	for try := range remoteTries {
		if try > 0 && !r.waitRetry(ctx, http.MethodPost, path, try) {
			break
		}
		status, b, err := r.once(ctx, http.MethodPost, path, nil, remoteTimeout, nil)
		if err != nil || status == http.StatusServiceUnavailable || status == http.StatusTooManyRequests {
			continue
		}
		if status != http.StatusOK {
			if !asJSON {
				_ = a.remoteFailed(false, b)
			}
			break
		}
		var doc server.ApplyOutcome
		if json.Unmarshal(b, &doc) != nil || doc.Format != server.FormatOutcome || !validOutcome(doc) {
			return nil, fmt.Errorf("%w. Check whether a run started with writ show --remote --request %s",
				a.unusable("an answer without a usable "+server.FormatOutcome+formatWords(b)), key)
		}
		switch doc.Outcome {
		case server.OutcomeStarted:
			return doc.Run, nil
		case server.OutcomeNone:
			if asJSON {
				a.opts.Stdout.Write(b)
				return nil, ErrFailed
			}
			fmt.Fprintf(a.humanOutput(), "error: state-io: no run started: writ serve closed the key %s of this command's requests with no run; run the command again\n", key)
			return nil, ErrFailed
		}
	}
	msg := fmt.Sprintf("writ serve did not say whether the apply request with the key %s started a run; ask later with: writ show --remote --request %s", key, key)
	if asJSON {
		doc, _ := json.Marshal(server.ApplyOutcome{Format: server.FormatOutcome, Key: key, Outcome: server.OutcomeUnknown,
			Diagnostics: []server.Diagnostic{{Severity: "error", Class: "state-io", Message: msg}}})
		a.opts.Stdout.Write(append(doc, '\n'))
	} else {
		fmt.Fprintf(a.humanOutput(), "error: state-io: %s\n", msg)
	}
	return nil, ErrFailed
}

// showRequest is writ show --remote --request KEY: the run an apply
// request started, or that none did. The question closes a key with no
// run. It exits 0 only for a run that started and applied.
func (a *App) showRequest(ctx context.Context, r *remote, o ShowOptions) error {
	if _, err := server.ParseApplyKey(o.Request); err != nil {
		return usagef("--request: %v", err)
	}
	status, b, err := r.call(ctx, http.MethodPost, "/v1/apply-requests/"+url.PathEscape(o.Request)+"/outcome", nil, remoteTimeout)
	if err != nil {
		return err
	}
	var doc server.ApplyOutcome
	if status != http.StatusOK {
		return a.remoteFailed(o.JSON, b)
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.Format != server.FormatOutcome || !validOutcome(doc) {
		return a.unusable("an answer without a usable " + server.FormatOutcome + formatWords(b))
	}
	if o.JSON {
		if _, err := a.opts.Stdout.Write(b); err != nil {
			return err
		}
		if doc.Run == nil || doc.Run.Status != "applied" {
			return ErrFailed
		}
		return nil
	}
	if doc.Outcome != server.OutcomeStarted || doc.Run == nil {
		fmt.Fprintf(a.humanOutput(), "No run started for the apply request with the key %s. The key is closed, so no request with it starts one.\n", o.Request)
		return ErrFailed
	}
	fmt.Fprintf(a.humanOutput(), "The apply request with the key %s started run %s.\n", o.Request, doc.Run.ID)
	run, err := r.get(ctx, "/v1/runs/"+url.PathEscape(doc.Run.ID), remoteTimeout)
	if re, ok := errors.AsType[*remoteError](err); ok {
		return a.remoteFailed(false, re.doc)
	}
	if err != nil {
		return err
	}
	return a.printRemoteRun(false, run)
}

// errDetached means the first interrupt stopped the client following a
// run, which goes on.
var errDetached = errors.New("stopped following the run")

// waitRun follows a run until it ends, or until the first interrupt, and
// returns the run's document. While the run applies it follows the run's
// log, and writes each line to stderr as writ serve reads it from
// OpenTofu, so stdout holds what it held before: the run once it ended.
// A writ serve that keeps no log of a run is followed by the run alone.
func (a *App) waitRun(ctx context.Context, r *remote, id string) ([]byte, error) {
	base := "/v1/runs/" + url.PathEscape(id)
	// logged is set while the polls read the run's log, from line next.
	logged, next := true, 0
	path := func() string {
		if logged {
			return base + "/log?after=" + strconv.Itoa(next) + "&wait=" + remotePollWait.String()
		}
		return base + "?wait=" + remotePollWait.String()
	}
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	detached := make(chan struct{})
	go func() {
		select {
		case <-a.opts.Drain:
			close(detached)
			cancel()
		case <-wctx.Done():
		}
	}()
	ended := func(status int, doc []byte) (bool, error) {
		if err := notJSON(status, doc, "run", id); err != nil {
			return false, err
		}
		if status >= 300 {
			return true, nil
		}
		var run server.RemoteRun
		if err := json.Unmarshal(doc, &run); err != nil || status != http.StatusOK || !validRunAnswer(run) || run.Run.ID != id {
			return false, a.unusable("a poll answer without a usable " + server.FormatRemoteRun + " for run " + id + formatWords(doc))
		}
		return run.Run.Status != "applying", nil
	}
	doc, err := a.follow(wctx, r, path, "run", id, "applying", func(status int, doc []byte) (bool, error) {
		if !logged {
			return ended(status, doc)
		}
		var log server.RunLog
		switch {
		case status >= 300:
			// A writ serve that keeps no log of a run, or one that refuses
			// this read: the run's own document says which.
			logged = false
			return false, nil
		case json.Unmarshal(doc, &log) != nil || log.Format != server.FormatRunLog || log.Run != id:
			logged = false
			return ended(status, doc)
		}
		for _, line := range log.Lines {
			fmt.Fprintln(a.opts.Stderr, escapeHuman(line, false))
		}
		// Once the run ended, the next poll reads its document.
		next, logged = log.Next, log.Status == "applying"
		return false, nil
	})
	select {
	case <-detached:
		return nil, errDetached
	default:
	}
	return doc, err
}

// notJSON is the error of an answer to a poll of the run or plan id that
// refuses with a body that is not JSON, as a proxy's page is: it says
// nothing of the run or plan, which goes on.
func notJSON(status int, doc []byte, kind, id string) error {
	if status < 300 || json.Valid(doc) {
		return nil
	}
	return fmt.Errorf("writ serve, or a proxy before it, answered %d with a body that is not JSON; %s %s goes on: follow it with writ show --remote %s", status, kind, id, id)
}

// Bounds of following a run or a plan.
var (
	// pollPause is how long follow waits before it polls again after a
	// poll that got no answer, or a gateway's: the pause after the nth
	// such poll in a row.
	pollPause = func(n int) time.Duration { return 2 * time.Second << min(n, 3) }
	// pollNote is how often follow writes that the run or plan goes on.
	pollNote = time.Minute
)

// pollMisses is how many polls in a row may get no answer, or a
// gateway's, before follow stops: about two minutes of pauses.
const pollMisses = 10

// follow polls path, of the run or plan id, until ended says an answer
// ends it, for remoteDeadline from its own start, and returns that answer.
// It asks path before each poll, so a poll can read on from the last.
// ended judges every answer that is not a gateway's, a refusal that is
// not JSON included, which notJSON turns into an error.
// Each poll asks writ serve to hold it for remotePollWait, which stays
// under the 60 seconds after which a load balancer commonly ends a
// request. A poll that gets no answer, or a gateway's 502, 503, or 504,
// is sent again after pollPause, up to pollMisses in a row. While it waits it writes to stderr,
// every pollNote, that it is still in state, so a CI job's log shows the
// run goes on.
func (a *App) follow(ctx context.Context, r *remote, path func() string, kind, id, state string, ended func(status int, doc []byte) (bool, error)) ([]byte, error) {
	what := kind + " " + id
	start := time.Now()
	deadline, noted, misses := start.Add(remoteDeadline), start, 0
	for {
		requestPath := path()
		status, doc, err := r.call(ctx, http.MethodGet, requestPath, nil, remotePollWait+remoteTimeout)
		_, redirected := errors.AsType[*redirectError](err)
		gateway := err == nil && (status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout) && !json.Valid(doc)
		switch {
		case err != nil && (ctx.Err() != nil || redirected):
			return nil, err
		case err != nil || gateway:
			why := fmt.Sprintf("writ serve, or a proxy before it, answered %d", status)
			if err != nil {
				why = "the poll got no answer: " + err.Error()
			}
			if misses+1 >= pollMisses || time.Now().After(deadline) {
				if gateway {
					why += " with a body that is not JSON"
				}
				return nil, fmt.Errorf("%s %d times in a row; %s goes on: follow it with writ show --remote %s", why, misses+1, what, id)
			}
			pause := pollPause(misses)
			misses++
			fmt.Fprintf(a.opts.Stderr, "%s; following %s again in %s.\n", escapeHuman(why, false), what, pause)
			r.noteRetry(http.MethodGet, requestPath, pause)
			t := time.NewTimer(pause)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return nil, ctx.Err()
			}
			continue
		}
		misses = 0
		done, err := ended(status, doc)
		if err != nil || done {
			return doc, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s still %s after %s; follow it with writ show --remote %s", what, state, remoteDeadline, id)
		}
		if time.Since(noted) >= pollNote {
			noted = time.Now()
			fmt.Fprintf(a.opts.Stderr, "%s is still %s, %s since writ started following it.\n", strings.ToUpper(kind[:1])+kind[1:]+" "+id, state, noted.Sub(start).Round(time.Second))
		}
	}
}

// printRemoteRun prints a writ.remote-run/v0 document: as is with --json,
// else the apply's text and a line that names the run.
func (a *App) printRemoteRun(asJSON bool, doc []byte) error {
	var run server.RemoteRun
	_, refused := refusalDiags(doc)
	if err := json.Unmarshal(doc, &run); err != nil || !refused && !validRunAnswer(run) {
		return a.unusable("an answer without a usable " + server.FormatRemoteRun + " run" + formatWords(doc))
	}
	if asJSON {
		if _, err := a.opts.Stdout.Write(doc); err != nil {
			return err
		}
	} else {
		out := a.humanOutput()
		for _, d := range run.Diagnostics {
			fmt.Fprintf(out, "%s: %s: %s\n", d.Severity, d.Class, escapeHuman(d.Message, false))
		}
		io.WriteString(out, run.Text)
		if r := run.Run; r != nil {
			switch r.Status {
			case "applying":
				fmt.Fprintf(out, "Run %s of plan %s for %s (%s) is still applying, started %s.\n", r.ID, r.Plan, r.Env, escapeHuman(r.Stack, false), r.StartedAt)
			default:
				fmt.Fprintf(out, "Run %s of plan %s for %s (%s), by %s%s%s: %s at %s.\n", r.ID, r.Plan, r.Env, escapeHuman(r.Stack, false),
					escapeHuman(r.Actor.Display, false), approvedWords(r), overrideWords(r), r.Status, r.EndedAt)
			}
		}
	}
	if !run.OK || run.Run == nil || run.Run.Status != server.RunApplied {
		if r := run.Run; !asJSON && r != nil && r.Status == "failed" {
			a.try(fmt.Sprintf("writ plan --default-branch --env %s --stack %s", r.Env, r.Stack))
		}
		return ErrFailed
	}
	return nil
}

func validRunAnswer(doc server.RemoteRun) bool {
	return doc.Format == server.FormatRemoteRun && validRun(doc.Run)
}

func validOutcome(doc server.ApplyOutcome) bool {
	return doc.Outcome == server.OutcomeNone && doc.Run == nil ||
		doc.Outcome == server.OutcomeStarted && validRun(doc.Run)
}

func validRun(run *server.RunInfo) bool {
	return run != nil && run.ID != "" && (run.Status == "applying" || run.Status == "applied" || run.Status == "failed")
}
