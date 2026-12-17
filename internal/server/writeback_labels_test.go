package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
)

// waitLabels waits for merge request mr's labels to be want, sorted.
func (f *fixture) waitLabels(t *testing.T, mr int64, want ...string) {
	t.Helper()
	slices.Sort(want)
	deadline := time.Now().Add(30 * time.Second)
	for {
		got := f.gitlab.RequestLabels(4242, mr)
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("merge request %d's labels\n got %q\nwant %q", mr, got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestWriteBackLabels follows a merge request's labels across two
// pushes: Writ sets the labels of its newest plan, removes its own that
// no longer hold, and leaves a person's labels alone.
func TestWriteBackLabels(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixtureLabels(t, runner, true, true, "")
	f.gitlab.LabelRequest(4242, 42, "writ-merge-anyway", "kind:network", "writ: import")

	_, sha := f.mrPlanOf("add-cert", "first push", 42)
	f.waitNote(t, 42, "<!-- writ:plans:"+sha+" -->", "1 to add, 0 to change, 1 to replace")
	f.waitLabels(t, 42, "kind:network", "writ-merge-anyway", "writ: changes", "writ: destroy")
	for _, want := range []forgetest.Label{
		{Name: "writ: changes", Color: "#1d76db", Description: "Writ: a plan creates, updates, or replaces a resource"},
		{Name: "writ: destroy", Color: "#d93f0b", Description: "Writ: a plan destroys or replaces a resource"},
	} {
		if !slices.Contains(f.gitlab.Labels(4242), want) {
			t.Errorf("project labels %+v lack %+v", f.gitlab.Labels(4242), want)
		}
	}

	runner.mu.Lock()
	runner.plan = importPlan(1)
	runner.mu.Unlock()
	_, sha = f.mrPlanOf("add-cert", "second push", 42)
	f.waitNote(t, 42, "<!-- writ:plans:"+sha+" -->", "0 to add, 0 to change, 0 to replace, 0 to destroy, 1 to import")
	f.waitLabels(t, 42, "kind:network", "writ-merge-anyway", "writ: import")

	var doc server.ConfigDoc
	r := f.do("GET", "/v1/config", admin(f), nil)
	if err := json.Unmarshal(r.body, &doc); err != nil || len(doc.Forges) != 1 || !doc.Forges[0].MergeRequestLabels {
		t.Errorf("GET /v1/config with merge_request_labels: %d %s", r.status, r.body)
	}
}

// TestWriteBackLabelsWaitForPlanning holds a merge request's labels while
// a stack of the newest commit still plans: a plan is linked to its merge
// request only when it ends, so the labels must not sum up the other
// stacks alone.
func TestWriteBackLabelsWaitForPlanning(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixtureLabels(t, runner, true, true, "")
	commit := func(note string) string {
		files := tofuFiles()
		for name, file := range tofuStack("infra/db") {
			files[name] = file
		}
		files["infra/app/extra.tf"] = forgetest.File{Content: "# " + note + "\n"}
		files["infra/db/extra.tf"] = forgetest.File{Content: "# " + note + "\n"}
		return f.gitlab.Commit(4242, "add-db", files)
	}
	start := func(sha, stack string) (tok, ref string) {
		tok = f.token(map[string]any{"sha": sha, "ref": "add-db", "ref_path": "refs/heads/add-db"})
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{stack}, map[string]any{"merge_request": 42}
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("plan %s: %d %s", stack, r.status, r.body)
		}
		return tok, r.doc["plan"].(map[string]any)["ref"].(string)
	}

	first := commit("first push")
	for _, stack := range []string{"app", "db"} {
		f.waitPlan(start(first, stack))
	}
	f.waitLabels(t, 42, "writ: changes", "writ: destroy")

	second := commit("second push")
	runner.mu.Lock()
	runner.gate = make(chan struct{})
	begun := len(runner.stacks)
	runner.mu.Unlock()
	dbTok, dbRef := start(second, "db")
	deadline := time.Now().Add(30 * time.Second)
	for {
		runner.mu.Lock()
		n := len(runner.stacks)
		runner.mu.Unlock()
		if n > begun {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("db's plan never reached OpenTofu")
		}
		time.Sleep(10 * time.Millisecond)
	}
	runner.mu.Lock()
	gate := runner.gate
	runner.gate, runner.plan = nil, importPlan(1)
	runner.mu.Unlock()

	f.waitPlan(start(second, "app"))
	f.waitNote(t, 42, "<!-- writ:plans:"+second+" -->", "1 to import")
	time.Sleep(300 * time.Millisecond)
	if got := f.gitlab.RequestLabels(4242, 42); !slices.Equal(got, []string{"writ: changes", "writ: destroy"}) {
		t.Fatalf("labels %q while db still plans; want the first push's", got)
	}

	close(gate)
	f.waitPlan(dbTok, dbRef)
	f.waitLabels(t, 42, "writ: changes", "writ: destroy", "writ: import")
}

// TestWriteBackLabelsOff holds a forge without merge_request_labels to
// no label call.
func TestWriteBackLabelsOff(t *testing.T) {
	t.Parallel()
	f := writeBackFixture(t, &fakeTofu{}, true, "")
	f.gitlab.LabelRequest(4242, 42, "writ: import")
	f.gitlab.Calls()
	_, sha := f.mrPlanOf("quiet", "no labels", 42)
	f.waitNote(t, 42, "<!-- writ:plans:"+sha+" -->")
	time.Sleep(200 * time.Millisecond)
	for _, c := range f.gitlab.Calls() {
		if strings.Contains(c, "/labels") || strings.HasSuffix(c, "/merge_requests/42") {
			t.Errorf("a label call with merge_request_labels off: %s", c)
		}
	}
	if got := f.gitlab.RequestLabels(4242, 42); !slices.Equal(got, []string{"writ: import"}) {
		t.Errorf("labels %q", got)
	}
	var doc server.ConfigDoc
	r := f.do("GET", "/v1/config", admin(f), nil)
	if err := json.Unmarshal(r.body, &doc); err != nil || len(doc.Forges) != 1 || doc.Forges[0].MergeRequestLabels {
		t.Errorf("GET /v1/config without merge_request_labels: %d %s", r.status, r.body)
	}
}

// TestWriteBackLabelsFailure holds a forge that refuses every label
// write to a plan and a comment that still arrive, and the failure to
// the Settings page's forge.
func TestWriteBackLabelsFailure(t *testing.T) {
	t.Parallel()
	f := writeBackFixtureLabels(t, &fakeTofu{}, true, true, "", func(o *server.Options) {
		o.WriteBackBackoff = []time.Duration{time.Millisecond, 2 * time.Millisecond}
	})
	f.gitlab.FailLabels(1000, http.StatusForbidden)
	p, sha := f.mrPlanOf("broken", "labels refused", 42)
	if p.Plan.Status != "preview" {
		t.Fatalf("plan is %s", p.Plan.Status)
	}
	f.waitNote(t, 42, "<!-- writ:plans:"+sha+" -->", "#### `app` in `prod`: Preview only")
	deadline := time.Now().Add(30 * time.Second)
	for {
		var doc server.ConfigDoc
		r := f.do("GET", "/v1/config", admin(f), nil)
		if err := json.Unmarshal(r.body, &doc); err != nil || len(doc.Forges) != 1 || doc.Forges[0].WriteBack == nil {
			t.Fatalf("GET /v1/config: %d %s", r.status, r.body)
		}
		wb := doc.Forges[0].WriteBack
		if wb.Failed >= 1 {
			if wb.Delivered < 1 || !strings.Contains(wb.Error, "label merge request 42: create label writ: ") || !strings.Contains(wb.Error, "the forge answered 403") {
				t.Errorf("write_back %+v", wb)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the label failure was not recorded: %+v", wb)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := f.gitlab.RequestLabels(4242, 42); len(got) != 0 {
		t.Errorf("labels %q after refused writes", got)
	}
}
