package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// runLog reads GET /v1/runs/{id}/log.
func (f *fixture) runLog(tok, id, query string) server.RunLog {
	f.t.Helper()
	r := f.do("GET", "/v1/runs/"+id+"/log"+query, tok, nil)
	var doc server.RunLog
	if err := json.Unmarshal(r.body, &doc); r.status != http.StatusOK || err != nil || doc.Format != server.FormatRunLog {
		f.t.Fatalf("the log of run %s%s: %d %s", id, query, r.status, r.body)
	}
	for _, secret := range []string{tofuCanary, tofuEnvSecret, "id_value"} {
		if strings.Contains(string(r.body), secret) {
			f.t.Errorf("the log of run %s%s holds %s:\n%s", id, query, secret, r.body)
		}
	}
	return doc
}

// A run's log shows what OpenTofu did while the run still applies: each
// event as OpenTofu ends its line, with the address swept by a mask that
// learned the plan's secrets before the apply began. A read that waits
// holds until the next line, and once the run ends the log is the events
// of its document, the same lines.
func TestRunLogFollowsTheApply(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	// The apply stops after its second line, and again after its fourth,
	// whose addresses hold a secret of the env and one only the plan marks.
	reached, release := make(chan int), make(chan struct{})
	runner.wrote = func(n int) {
		if n == 2 || n == 4 {
			reached <- n
			<-release
		}
	}
	f := tofuApplyFixture(t, runner)
	id := readyTofuPlan(t, f, "one")
	r := f.do("POST", "/v1/runs", f.reviewer(), runRequest(map[string]any{"plan": id}))
	if r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	run := r.doc["run"].(map[string]any)["id"].(string)

	<-reached
	first := f.runLog(bob(f), run, "")
	if want := []string{"random_pet.p: create started", "random_pet.p: create complete after 0s"}; first.Status != "applying" || !slices.Equal(first.Lines, want) || first.Next != 2 {
		t.Fatalf("the log after two lines: %+v, want %q of a run that applies", first, want)
	}
	if again := f.runLog(bob(f), run, "?after=2"); len(again.Lines) != 0 || again.Next != 2 || again.Status != "applying" {
		t.Fatalf("the log past its two lines: %+v", again)
	}

	// A read that waits gets the next lines when OpenTofu writes them.
	waited := make(chan server.RunLog, 1)
	go func() { waited <- f.runLog(bob(f), run, "?after=2&wait=30s") }()
	release <- struct{}{}
	<-reached
	next := <-waited
	if len(next.Lines) == 0 || next.Lines[0] != `random_id.i["(sensitive)"]: create complete after 1s` || next.Status != "applying" {
		t.Fatalf("the read that waited: %+v", next)
	}
	live := f.runLog(bob(f), run, "")
	want := []string{
		"random_pet.p: create started",
		"random_pet.p: create complete after 0s",
		`random_id.i["(sensitive)"]: create complete after 1s`,
		`random_id.k["(sensitive)"]: create complete after 0s`,
	}
	if !slices.Equal(live.Lines, want) || live.Next != 4 || live.Status != "applying" {
		t.Fatalf("the log of the run while it applies: %+v, want %q", live, want)
	}

	// A read that waits past the last line ends with the run.
	ended := make(chan server.RunLog, 1)
	go func() { ended <- f.runLog(bob(f), run, "?after=4&wait=30s") }()
	release <- struct{}{}
	if got := <-ended; len(got.Lines) != 0 || got.Next != 4 || got.Status != "applied" {
		t.Fatalf("the read that waited for the run's end: %+v", got)
	}
	if done := f.waitRun(bob(f), run); done.Run.Status != "applied" {
		t.Fatalf("the run ended %s: %s", done.Run.Status, done.Text)
	}
	kept := f.runLog(bob(f), run, "")
	if !slices.Equal(kept.Lines, want) || kept.Next != 4 || kept.Status != "applied" {
		t.Fatalf("the log the run keeps: %+v, want %q", kept, want)
	}
	if tail := f.runLog(bob(f), run, "?after=3&wait=1s"); !slices.Equal(tail.Lines, want[3:]) || tail.Next != 4 {
		t.Fatalf("the kept log past three lines: %+v", tail)
	}
	if past := f.runLog(bob(f), run, "?after=99"); len(past.Lines) != 0 || past.Next != 4 {
		t.Fatalf("the kept log past its end: %+v", past)
	}

	for _, tc := range []struct {
		name, path, tok string
		status          int
		want            string
	}{
		{"a count that is no count", "/v1/runs/" + run + "/log?after=-1", bob(f), 400, "after must be a count of lines"},
		{"a wait that is no duration", "/v1/runs/" + run + "/log?wait=soon", bob(f), 400, "wait must be a duration"},
		{"a run writ serve never started", "/v1/runs/" + strings.Repeat("A", 26) + "/log", bob(f), 404, "no run"},
		{"a person who may not read the stack", "/v1/runs/" + run + "/log", f.token(map[string]any{"project_id": "9999", "project_path": "mallory/infra"}), 403, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if r := f.do("GET", tc.path, tc.tok, nil); r.status != tc.status || !strings.Contains(string(r.body), tc.want) {
				t.Errorf("got %d %s, want %d with %q", r.status, r.body, tc.status, tc.want)
			}
		})
	}
}

// When the mask cannot read the saved plan, the run's log keeps no line
// while the apply runs, as its document keeps no event once it ended:
// an address could hold a secret only the plan marks.
func TestRunLogOfAPlanTheMaskCannotRead(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	reached, release := make(chan int), make(chan struct{})
	runner.wrote = func(n int) {
		if n == 4 {
			reached <- n
			<-release
		}
	}
	f := tofuApplyFixture(t, runner)
	id := readyTofuPlan(t, f, "one")
	runner.mu.Lock()
	runner.unreadable = true
	runner.mu.Unlock()
	r := f.do("POST", "/v1/runs", f.reviewer(), runRequest(map[string]any{"plan": id}))
	if r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	run := r.doc["run"].(map[string]any)["id"].(string)
	select {
	case <-reached:
	case <-time.After(time.Minute):
		t.Fatal("the apply wrote no event")
	}
	if live := f.runLog(bob(f), run, ""); len(live.Lines) != 0 || live.Status != "applying" {
		t.Fatalf("the log of a plan the mask cannot read: %+v", live)
	}
	release <- struct{}{}
	done := f.waitRun(bob(f), run)
	var doc server.TofuApply
	if err := json.Unmarshal(done.Document, &doc); err != nil || len(doc.Events) != 0 || !strings.Contains(string(done.Document), "the mask could not read the saved plan") {
		t.Fatalf("the run's document: %s", done.Document)
	}
	if kept := f.runLog(bob(f), run, ""); len(kept.Lines) != 0 {
		t.Fatalf("the kept log of a plan the mask cannot read: %+v", kept)
	}
}
