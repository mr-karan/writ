package cli

import (
	"cmp"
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

	"github.com/mr-karan/writ/internal/server"
)

// RemoteApplyOptions are the flags of `writ apply --remote`.
type RemoteApplyOptions struct {
	JSON     bool
	ID       string
	Override string
}

// RemoteApply asks writ serve to apply a plan it keeps, and follows the
// run until it ends. The run belongs to writ serve: the first interrupt
// stops following it, and the run goes on.
func (a *App) RemoteApply(ctx context.Context, o RemoteApplyOptions) (err error) {
	defer escapeError(&err, o.JSON)
	if o.ID == "" {
		return usageHintf("writ apply --remote PLAN_ID", "apply requires a plan ID")
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	req := server.RunRequest{Format: server.FormatRunRequest, Plan: o.ID, Override: o.Override}
	r.explain("Plan", req.Plan, "specified on the command line")
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	run, err := a.startRemoteRun(ctx, r, body, o.JSON)
	if err != nil {
		return err
	}
	r.explain("Env", run.Env, "environment of the saved plan")
	if !o.JSON {
		fmt.Fprintf(a.humanOutput(), "Run %s of plan %s for %s (%s), by %s%s.\n", run.ID, run.Plan, run.Env, escapeHuman(run.Stack, false),
			escapeHuman(run.Actor.Display, false), overrideWords(run))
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

func overrideWords(run *server.RunInfo) string {
	if run.Override == "" {
		return ""
	}
	return ", override: " + escapeHuman(run.Override, false)
}

// startRemoteRun sends POST /v1/runs, and sends it again after an answer
// that does not decide: a transport error, a timeout, 429, or 503. A plan
// applies at most once, and writ serve answers a request for a plan that
// has a run with that run, so a request sent again starts no second run.
func (a *App) startRemoteRun(ctx context.Context, r *remote, body []byte, asJSON bool) (*server.RunInfo, error) {
	var last []byte
	var lastErr error
	for try := range remoteTries {
		if try > 0 && !r.waitRetry(ctx, http.MethodPost, "/v1/runs", try) {
			return nil, cmp.Or(ctx.Err(), lastErr)
		}
		status, b, err := r.once(ctx, http.MethodPost, "/v1/runs", body, remoteTimeout, nil)
		if _, redirected := errors.AsType[*redirectError](err); redirected || ctx.Err() != nil {
			return nil, cmp.Or(ctx.Err(), err)
		}
		switch {
		case err != nil:
			lastErr, last = err, nil
			if !asJSON {
				fmt.Fprintf(a.humanOutput(), "The apply request got no answer: %v\nSending it again, which starts no second run.\n", escapeHuman(err.Error(), false))
			}
			continue
		case status == http.StatusAccepted:
			var started server.RemoteRun
			if err := json.Unmarshal(b, &started); err != nil || !validRunAnswer(started) {
				return nil, a.unusable("a 202 answer without a usable " + server.FormatRemoteRun + " run" + formatWords(b))
			}
			if !asJSON {
				for _, d := range started.Diagnostics {
					fmt.Fprintf(a.humanOutput(), "%s: %s: %s\n", d.Severity, d.Class, escapeHuman(d.Message, false))
				}
			}
			return started.Run, nil
		case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
			lastErr, last = fmt.Errorf("writ serve answered %d", status), b
			continue
		default:
			return nil, a.remoteFailed(asJSON, b)
		}
	}
	if last != nil {
		return nil, a.remoteFailed(asJSON, last)
	}
	return nil, fmt.Errorf("the apply request got no answer after %d tries: %w; run the command again, which starts no second run", remoteTries, lastErr)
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
				fmt.Fprintf(out, "Run %s of plan %s for %s (%s), by %s%s: %s at %s.\n", r.ID, r.Plan, r.Env, escapeHuman(r.Stack, false),
					escapeHuman(r.Actor.Display, false), overrideWords(r), r.Status, r.EndedAt)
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

func validRun(run *server.RunInfo) bool {
	return run != nil && run.ID != "" && (run.Status == "applying" || run.Status == "applied" || run.Status == "failed")
}
