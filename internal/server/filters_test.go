package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

func TestPlansAndRunsAPIFilters(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		p1, _ := f.planCommit(driftFiles(), "main")
		r1 := f.tofuRun(f.reviewer(), map[string]any{"plan": p1.Plan.ID})
		if r1.Run.Status != server.RunApplied {
			t.Fatalf("r1 status %s", r1.Run.Status)
		}
		p2, _ := f.planCommit(driftFiles(), "feat")

		tok := f.reviewer()
		webOnly := f.token(map[string]any{"project_id": "4343"})

		// GET /v1/plans: stack_contains + mine + pagination.
		r := f.do("GET", "/v1/plans?stack_contains=AP&limit=1", tok, nil)
		var page1 server.RemotePlans
		if r.status != http.StatusOK || json.Unmarshal(r.body, &page1) != nil || len(page1.Plans) != 1 || page1.Next == "" {
			t.Fatalf("plans page 1: %d %s", r.status, r.body)
		}
		r = f.do("GET", "/v1/plans?stack_contains=AP&limit=1&cursor="+page1.Next, tok, nil)
		var page2 server.RemotePlans
		if r.status != http.StatusOK || json.Unmarshal(r.body, &page2) != nil || len(page2.Plans) < 1 {
			t.Fatalf("plans page 2: %d %s", r.status, r.body)
		}
		if page1.Plans[0].ID == page2.Plans[0].ID {
			t.Errorf("cursor repeated plan %s", page1.Plans[0].ID)
		}

		// Limited reader with stack_contains=app sees 0 plans and no next cursor.
		r = f.do("GET", "/v1/plans?stack_contains=app", webOnly, nil)
		var limitedPlans server.RemotePlans
		if r.status != http.StatusOK || json.Unmarshal(r.body, &limitedPlans) != nil || len(limitedPlans.Plans) != 0 || limitedPlans.Next != "" {
			t.Fatalf("limited plans: %d %s", r.status, r.body)
		}

		// Invalid plan filter combinations.
		for _, q := range []string{
			"mine=maybe",
			"stack=app&stack_contains=app",
			"stack_contains=" + strings.Repeat("a", 257),
			"policy_set=default&mine=true",
			"policy_set=default&stack_contains=app",
		} {
			if r := f.do("GET", "/v1/plans?"+q, tok, nil); r.status != http.StatusBadRequest {
				t.Errorf("GET /v1/plans?%s = %d, want 400", q, r.status)
			}
		}

		// GET /v1/applies: stack_contains, status, mine, override, cursor.
		r = f.do("GET", "/v1/applies?stack_contains=ap&status=applied&mine=true&limit=1", tok, nil)
		var runsPage server.RemoteRuns
		if r.status != http.StatusOK || json.Unmarshal(r.body, &runsPage) != nil || len(runsPage.Runs) != 1 || runsPage.Runs[0].ID != r1.Run.ID {
			t.Fatalf("applies filtered: %d %s", r.status, r.body)
		}
		if runsPage.More && runsPage.Next == "" {
			t.Errorf("more=true without next cursor")
		}
		// Override filter excludes non-override run.
		r = f.do("GET", "/v1/applies?override=true", tok, nil)
		var overrideRuns server.RemoteRuns
		if r.status != http.StatusOK || json.Unmarshal(r.body, &overrideRuns) != nil || len(overrideRuns.Runs) != 0 {
			t.Fatalf("override runs: %d %s", r.status, r.body)
		}
		// Limited reader sees 0 runs for app.
		r = f.do("GET", "/v1/applies?stack_contains=app", webOnly, nil)
		var webRuns server.RemoteRuns
		if r.status != http.StatusOK || json.Unmarshal(r.body, &webRuns) != nil || len(webRuns.Runs) != 0 || webRuns.More || webRuns.Next != "" {
			t.Fatalf("limited runs: %d %s", r.status, r.body)
		}
		// Invalid apply filters.
		for _, q := range []string{
			"status=bogus",
			"mine=yes",
			"override=yes",
			"stack=app&stack_contains=ap",
			"stack_contains=" + strings.Repeat("a", 257),
		} {
			if r := f.do("GET", "/v1/applies?"+q, tok, nil); r.status != http.StatusBadRequest {
				t.Errorf("GET /v1/applies?%s = %d, want 400", q, r.status)
			}
		}

		// API never accepts short IDs on reads or writes.
		shortPlan := p2.Plan.ID[:8]
		shortRun := r1.Run.ID[:8]
		for _, tc := range []struct {
			method, path string
			body         string
			want         int
		}{
			{"GET", "/v1/plans/" + shortPlan, "", http.StatusNotFound},
			{"GET", "/v1/runs/" + shortRun, "", http.StatusNotFound},
			{"GET", "/v1/audit?plan=" + shortPlan, "", http.StatusBadRequest},
			{"GET", "/v1/audit?run=" + shortRun, "", http.StatusBadRequest},
			{"POST", "/v1/runs", `{"format":"` + server.FormatRunRequest + `","plan":"` + shortPlan + `"}`, http.StatusNotFound},
		} {
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			if r := f.do(tc.method, tc.path, tok, body); r.status != tc.want {
				t.Errorf("%s %s = %d, want %d (%s)", tc.method, tc.path, r.status, tc.want, r.body)
			}
		}
	})
}

func TestAuditResultAPI(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		// Trigger one allowed request and one refused request.
		webOnly := f.token(map[string]any{"project_id": "4343"})
		if r := f.do("GET", "/v1/index?env=prod&stack=app", webOnly, nil); r.status != http.StatusForbidden {
			t.Fatalf("expected 403 to create a refused audit row, got %d", r.status)
		}
		tok := f.reviewer()

		r := f.do("GET", "/v1/audit?result=refused", tok, nil)
		var refused server.AuditDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &refused) != nil || len(refused.Rows) == 0 {
			t.Fatalf("refused audit rows: %d %s", r.status, r.body)
		}
		for _, row := range refused.Rows {
			if row.Decision != string(control.Denied) {
				t.Errorf("result=refused returned decision %q", row.Decision)
			}
		}

		r = f.do("GET", "/v1/audit?result=done", tok, nil)
		var done server.AuditDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &done) != nil || len(done.Rows) == 0 {
			t.Fatalf("done audit rows: %d %s", r.status, r.body)
		}
		for _, row := range done.Rows {
			if row.Decision != string(control.Allowed) && row.Decision != string(control.NoDecision) {
				t.Errorf("result=done returned decision %q", row.Decision)
			}
		}

		// Default keeps refusals visible.
		r = f.do("GET", "/v1/audit", tok, nil)
		var def server.AuditDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &def) != nil {
			t.Fatalf("default audit: %d %s", r.status, r.body)
		}
		hasRefused := slices.ContainsFunc(def.Rows, func(row server.AuditRow) bool { return row.Decision == string(control.Denied) })
		if !hasRefused {
			t.Errorf("default audit hid refused rows")
		}

		if r := f.do("GET", "/v1/audit?result=maybe", tok, nil); r.status != http.StatusBadRequest {
			t.Errorf("GET /v1/audit?result=maybe = %d, want 400", r.status)
		}
	})
}

func TestDriftCheckMaskedValuesAndListStripping(t *testing.T) {
	t.Parallel()
	f := driftFixtureOn(t, controltest.SQLite, &fakeTofu{plan: driftPlan(true)})
	f.srv.LookForDrift(time.Hour)
	var driftRef string
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		r := f.do("GET", "/v1/drift?env=prod&stack=app", f.token(nil), nil)
		var doc server.DriftDoc
		if r.status == http.StatusOK && json.Unmarshal(r.body, &doc) == nil && len(doc.Stacks) == 1 && doc.Stacks[0].Check != nil && doc.Stacks[0].Check.Status == "drifted" {
			driftRef = doc.Stacks[0].Check.Ref
			// GET /v1/drift must strip Values so list/overview stay compact and never carry values.
			for _, ch := range doc.Stacks[0].Check.Changes {
				if len(ch.Values) != 0 {
					t.Errorf("GET /v1/drift exposed values on %s: %+v", ch.Address, ch.Values)
				}
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("drift check did not finish")
		}
	}

	// GET /v1/drift/{ref} serves masked Values and never leaks sensitive values.
	r := f.do("GET", "/v1/drift/"+driftRef, f.token(nil), nil)
	if r.status != http.StatusOK {
		t.Fatalf("GET /v1/drift/%s: %d %s", driftRef, r.status, r.body)
	}
	raw := string(r.body)
	if strings.Contains(raw, tofuCanary) || strings.Contains(raw, tofuOutside) {
		t.Fatalf("GET /v1/drift/%s leaked sensitive value: %s", driftRef, raw)
	}
	var check server.DriftCheckDoc
	if err := json.Unmarshal(r.body, &check); err != nil || check.Check == nil {
		t.Fatalf("decode drift check: %v", err)
	}
	foundPlain, foundMasked := false, false
	for _, ch := range check.Check.Changes {
		for _, val := range ch.Values {
			if val.Name == "length" && val.HasBefore && val.HasAfter {
				foundPlain = true
			}
			if val.Name == "keepers" && val.SecretChanges {
				foundMasked = true
			}
			if b, err := json.Marshal(val); err == nil && strings.Contains(string(b), mask.Sensitive) {
				foundMasked = true
			}
		}
	}
	if !foundPlain || !foundMasked {
		t.Errorf("drift check values: foundPlain=%v foundMasked=%v changes=%+v", foundPlain, foundMasked, check.Check.Changes)
	}

	// API rejects short drift IDs.
	if len(driftRef) >= 8 {
		if r := f.do("GET", "/v1/drift/"+driftRef[:8], f.token(nil), nil); r.status != http.StatusNotFound {
			t.Errorf("GET /v1/drift/%s = %d, want 404", driftRef[:8], r.status)
		}
	}
}
