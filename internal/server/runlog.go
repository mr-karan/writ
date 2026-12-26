package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/mask"
)

// FormatRunLog is the format of GET /v1/runs/{id}/log.
const FormatRunLog = "writ.run-log/v0"

// RunLog is GET /v1/runs/{id}/log: what a run's apply did so far, one
// line an event of OpenTofu's, each address swept by the mask. While the
// run applies, the lines are those writ serve read from OpenTofu so far.
// Once it ended, they are the events of its document, which are the same
// lines.
type RunLog struct {
	Format string `json:"format"`
	OK     bool   `json:"ok"`
	Run    string `json:"run"`
	// Status is the run's status. The log grows while it is applying.
	Status string `json:"status"`
	// Lines are the lines past the first after of the request, oldest
	// first, and Next how many lines the log holds: the after that reads
	// what comes next.
	Lines       []string     `json:"lines"`
	Next        int          `json:"next"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// runLog is the events of a run that applies, masked, as OpenTofu wrote
// them so far. It lives while the run does: the run's document keeps the
// same events once it ends.
type runLog struct {
	mu     sync.Mutex
	events []TofuApplyEvent
	// more closes when the next event arrives.
	more chan struct{}
}

func newRunLog() *runLog { return &runLog{more: make(chan struct{})} }

func (l *runLog) add(ev TofuApplyEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, ev)
	close(l.more)
	l.more = make(chan struct{})
}

// after returns the events past the first n, how many the log holds, and
// a channel that closes when another arrives.
func (l *runLog) after(n int) ([]TofuApplyEvent, int, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events[min(n, len(l.events)):]), len(l.events), l.more
}

// logPause is how long a read that waits gathers lines before it answers.
// An apply of many quick resources writes a line every few milliseconds,
// and a reader that got each one alone would ask again for each: every
// request leaves audit rows, and limits.requests_per_second refuses them.
const logPause = 500 * time.Millisecond

// hold is after for a read that may wait: it returns once the log has
// events past the first n and logPause passed for more to join them, or
// sooner when the run is done, wait passed, or ctx ended. With no wait it
// returns at once.
func (l *runLog) hold(ctx context.Context, done <-chan struct{}, n int, wait time.Duration) ([]TofuApplyEvent, int) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	events, _, more := l.after(n)
	if len(events) == 0 {
		select {
		case <-more:
		case <-done:
		case <-ctx.Done():
		}
	}
	select {
	case <-time.After(logPause):
	case <-done:
	case <-ctx.Done():
	}
	events, total, _ := l.after(n)
	return events, total
}

// applyFollow follows an apply for its run's log. It is the run's mask
// at work while OpenTofu runs: it learns the plan's secrets from the
// saved plan before it reads an event, as applyTofu did once the apply
// ended, sweeps each event as applyEvents does, and keeps no event of a
// plan the mask could not read. Only what it adds to the log leaves it.
type applyFollow struct {
	m   *mask.Mask
	log *runLog
	// learned is set once the mask read the saved plan, and err is why
	// it could not.
	learned bool
	err     error
	// rest is the start of a line OpenTofu has not ended yet.
	rest []byte
}

func (f *applyFollow) Plan(show []byte) {
	if len(show) > 0 {
		_, f.err = f.m.Plan(show)
		f.learned = true
	}
}

func (f *applyFollow) Write(p []byte) (int, error) {
	if !f.learned || f.err != nil {
		return len(p), nil
	}
	f.rest = append(f.rest, p...)
	for {
		line, rest, ended := bytes.Cut(f.rest, []byte("\n"))
		if !ended {
			break
		}
		if ev, ok := applyEvent(f.m, line); ok {
			f.log.add(ev)
		}
		f.rest = rest
	}
	return len(p), nil
}

// logLine is an event of an apply as a run's log writes it.
func logLine(ev TofuApplyEvent) string {
	switch ev.Type {
	case "apply_complete":
		return fmt.Sprintf("%s: %s complete after %ds", ev.Address, ev.Action, ev.ElapsedSeconds)
	case "apply_errored":
		return fmt.Sprintf("%s: %s errored after %ds", ev.Address, ev.Action, ev.ElapsedSeconds)
	}
	return fmt.Sprintf("%s: %s started", ev.Address, ev.Action)
}

// getRunLog is GET /v1/runs/{id}/log?after=N&wait=DURATION: the lines of
// a run's log past the first N. With wait, a read of a run that applies
// holds until it has lines past N, the run ends, or the wait passes, so a
// reader follows the run without asking in a loop.
func (s *Server) getRunLog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !runIDRE.MatchString(id) {
		s.refuse(w, r, FormatRunLog, diag.Usage, http.StatusNotFound, "%q is not a run id", trunc(id))
		return
	}
	q := r.URL.Query()
	after := 0
	if v := q.Get("after"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			s.refuse(w, r, FormatRunLog, diag.Usage, http.StatusBadRequest, "after must be a count of lines, 0 or more")
			return
		}
		after = n
	}
	var wait time.Duration
	if v := q.Get("wait"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			s.refuse(w, r, FormatRunLog, diag.Usage, http.StatusBadRequest, "wait must be a duration such as 60s")
			return
		}
		wait = min(d, MaxWait)
	}
	run, err := s.store.GetRun(r.Context(), id)
	if errors.Is(err, control.ErrNotFound) {
		s.refuse(w, r, FormatRunLog, diag.Usage, http.StatusNotFound, "no run %s", id)
		return
	}
	if err != nil {
		s.dbFailed(w, r, FormatRunLog, err)
		return
	}
	reqOf(r).entry.Run, reqOf(r).entry.Plan = run.ID, run.PlanID
	if !s.decide(w, r, FormatRunLog, authz.Read, run.Stack, run.Env) {
		return
	}
	var events []TofuApplyEvent
	total := 0
	s.mu.Lock()
	live, done := s.runLogs[id], s.runDone[id]
	s.mu.Unlock()
	if run.Status == control.RunApplying && live != nil {
		events, total = live.hold(r.Context(), done, after, wait)
		// The run may have ended while the read waited, and then its
		// document holds the whole log.
		if run, err = s.store.GetRun(r.Context(), id); err != nil {
			s.dbFailed(w, r, FormatRunLog, err)
			return
		}
	}
	if run.Status != control.RunApplying {
		var doc TofuApply
		_ = json.Unmarshal(run.Document, &doc)
		events, total = doc.Events[min(after, len(doc.Events)):], len(doc.Events)
	}
	out := RunLog{Format: FormatRunLog, OK: true, Run: run.ID, Status: string(run.Status), Lines: make([]string, len(events)), Next: total, Diagnostics: []Diagnostic{}}
	for i, ev := range events {
		out.Lines[i] = logLine(ev)
	}
	s.reply(w, http.StatusOK, out)
}
