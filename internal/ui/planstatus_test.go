package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// networkApply lets the people of team platform apply network@prod, so
// their page of a plan of it asks the Git host for the branch's head.
const networkApply = `
grant {
  teams  = ["platform"]
  stacks = ["network"]
  envs   = ["prod"]
  can    = ["apply"]
  risks  = ["create", "replace"]
}
`

// planStatusOf is the answer to the script of plan id's page.
func planStatusOf(t *testing.T, body string) server.PlanStatus {
	t.Helper()
	var st server.PlanStatus
	if err := json.Unmarshal([]byte(body), &st); err != nil || st.Format != server.FormatPlanStatus {
		t.Fatalf("the plan's status: %v: %s", err, body)
	}
	return st
}

// The script of a ready plan's page asks for the plan's status every 15
// seconds, and reloads the page when it differs from the page's own. An
// unchanged plan gives the page's own, and no ask reaches the Git host,
// whose request quota every open page would share.
func TestPlanPageWatchesItsStatus(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.Default(), networkApply)
	id := f.planMain()
	b := f.browser()
	b.signIn("/ui/")
	watch := func() string {
		t.Helper()
		v := ""
		each(b.get("/ui/plans/"+id).doc, func(n *html.Node) {
			if s, ok := attr(n, "data-watch"); ok {
				v = s
			}
		})
		return v
	}
	f.gitlab.Calls()
	was := watch()
	if was != "ready | " || len(f.gitlab.Calls()) == 0 {
		t.Fatalf("the page of a plan this person may apply watches %q, or never asked the Git host", was)
	}
	p := b.get("/ui/plans/" + id + "/status")
	if st := planStatusOf(t, p.body); p.status != http.StatusOK || st.Status+" | "+st.NewerPlan != was {
		t.Errorf("the status of an unchanged plan: %d %s, and the page watches %q", p.status, p.body, was)
	}
	if calls := f.gitlab.Calls(); len(calls) != 0 {
		t.Errorf("the status asked the Git host: %q", calls)
	}
	// The audit log names the plan and its stack, as for any read of it.
	rows := controltest.Audit(t, f.loc, controltest.AuditFilter{Plan: id, Stack: "network", Env: "prod", Limit: 1})
	if len(rows) != 1 || rows[0].Route != "/v1/plans/{id}/status" || rows[0].Person == "" || rows[0].Decision != control.Allowed {
		t.Errorf("the status left the audit row %+v", rows)
	}

	newer := f.planMain()
	p = b.get("/ui/plans/" + id + "/status")
	if st := planStatusOf(t, p.body); st.Status != server.PlanReady || st.NewerPlan != newer {
		t.Errorf("the status of a plan with newer plan %s: %s", newer, p.body)
	}

	for _, none := range []string{strings.Repeat("0", 32), "nonsense"} {
		if p := b.get("/ui/plans/" + none + "/status"); p.status != http.StatusNotFound {
			t.Errorf("the status of plan %s, which is not there: %d %s", none, p.status, p.body)
		}
	}
	if p := f.browser().get("/ui/plans/" + id + "/status"); strings.Contains(p.body, "plan-status") {
		t.Errorf("a browser with no session read the status: %d %s", p.status, p.body)
	}
}

// The page of a plan still being made follows it: its script holds one
// request until the plan ends. Only a browser with no script reloads.
func TestPlanningPageFollowsThePlan(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	gate := make(chan struct{})
	x.tofu.mu.Lock()
	x.tofu.gate = gate
	x.tofu.mu.Unlock()
	path := "/ui/plans/" + x.planStarted(second, server.DevEnv)
	page, doc := x.page(path)
	if first(doc, func(n *html.Node) bool { return hasAttr(n, "data-planning") }) == nil {
		t.Error("the script finds no plan to follow")
	}
	for _, want := range []string{`<noscript><meta http-equiv="refresh" content="3"></noscript>`, "follows the plan"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page of a plan being made lacks %q", want)
		}
	}
	type answer struct {
		status server.PlanStatus
		err    error
	}
	held := make(chan answer, 1)
	go func() {
		resp, err := x.c.Get(x.base + path + "/status")
		if err != nil {
			held <- answer{err: err}
			return
		}
		defer resp.Body.Close()
		var a answer
		if a.err = json.NewDecoder(resp.Body).Decode(&a.status); a.err == nil && resp.StatusCode != http.StatusOK {
			a.err = fmt.Errorf("status %d", resp.StatusCode)
		}
		held <- a
	}()
	select {
	case a := <-held:
		t.Fatalf("the status of a plan being made did not wait: %+v", a)
	case <-time.After(300 * time.Millisecond):
	}
	// A person who leaves the page ends the request, and no failure is logged.
	ctx, leave := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer leave()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, x.base+path+"/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := x.c.Do(req); err == nil {
		resp.Body.Close()
		t.Error("the status answered before the plan ended")
	}
	left := control.AuditFilter{Plan: strings.TrimPrefix(path, "/ui/plans/"), Limit: 1}
	var rows []control.Entry
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if rows, _, err = x.store.AuditRows(t.Context(), left); err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 && rows[0].Route == "/v1/plans/{id}/status" {
			break
		}
	}
	if len(rows) != 1 || rows[0].Route != "/v1/plans/{id}/status" || rows[0].Decision != control.Allowed {
		t.Errorf("leaving the page left the audit row %+v", rows)
	}
	close(gate)
	if a := <-held; a.err != nil || a.status.Status != server.PlanReady {
		t.Errorf("the status once the plan ended: %+v", a)
	}
	if page, _ := x.page(path); strings.Contains(page, "http-equiv") || strings.Contains(page, "data-planning") {
		t.Error("the page of a plan that ended still follows it")
	}
}
