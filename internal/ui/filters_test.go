package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

const limitedTeamConfig = `
team "api_only" {
  issuer = "sso"
  match  = { groups = ["acme/api"] }
}

grant {
  teams  = ["api_only"]
  stacks = ["api-*"]
  envs   = ["prod"]
  can    = ["read"]
}
`

func TestPlansRunsDriftStacksUIFilters(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, limitedTeamConfig)
	ctx := context.Background()
	cfgID, err := f.store.RecordConfig(ctx, "{}", "", "test", &f.opts.Config.Policy, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	now := f.clock.Now().Truncate(time.Second)
	entry := control.Entry{At: now, Kind: "request", Decision: control.Allowed, ConfigID: cfgID}

	alice := control.Principal{Issuer: "sso", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice"}
	bob := control.Principal{Issuer: "sso", Subject: "2002", Person: "gitlab/user/2002", Display: "Bob"}
	marshalPrincipal := func(p control.Principal) []byte {
		b, _ := json.Marshal(server.Principal{Kind: "person", Issuer: p.Issuer, Subject: p.Subject, Person: p.Person, Display: p.Display})
		return b
	}
	alice.Detail = marshalPrincipal(alice)
	bob.Detail = marshalPrincipal(bob)

	seedPlan := func(idx int, env, stack string, status control.PlanStatus, author control.Principal) string {
		t.Helper()
		ref := fmt.Sprintf("UIFILTPLAN%016d", idx)
		id := fmt.Sprintf("aa%030x", idx)
		at := now.Add(time.Duration(idx) * time.Second)
		p := control.Plan{
			Ref: ref, Env: env, Stack: stack, Author: author, RequestedAt: at, ConfigID: cfgID,
			Source: control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("a", 40), RefCheck: control.OnRef},
		}
		if err := f.store.CreatePlan(ctx, p, control.TokenUse{}, entry); err != nil {
			t.Fatal(err)
		}
		res := control.PlanResult{
			ID: id, Status: status, MadeAt: at, ExpiresAt: at.Add(24 * time.Hour),
			Risks: []string{"create"}, Changes: 1, Saved: []byte("saved"),
		}
		if err := f.store.FinishPlan(ctx, ref, res, entry); err != nil {
			t.Fatal(err)
		}
		return id
	}

	pApiAlice := seedPlan(1, "prod", "api-core", control.Ready, alice)
	pApiBob := seedPlan(2, "prod", "api-worker", control.Failed, bob)
	pBillAlice := seedPlan(3, "prod", "billing", control.Ready, alice)
	_ = seedPlan(4, "staging", "api-core", control.Ready, alice)
	pSecAlice := seedPlan(5, "prod", "secret", control.Ready, alice)

	// Seed runs for B.
	seedRun := func(idx int, runID, planID string, actor control.Principal, override string, status control.RunStatus) {
		t.Helper()
		at := now.Add(time.Duration(10+idx) * time.Second)
		if _, err := f.store.BeginApply(ctx, control.ApplyRequest{
			RunID: runID, PlanID: planID, Actor: actor, Via: "browser", Override: override,
			Now: at, Audit: entry, Owner: "test",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.FinishRun(ctx, runID, control.RunResult{Status: status, EndedAt: at.Add(time.Second)}, entry); err != nil {
			t.Fatal(err)
		}
	}
	rApiAlice := "UIFILTRUN00000000000000001"
	rBillBob := "UIFILTRUN00000000000000002"
	rSecAlice := "UIFILTRUN00000000000000003"
	seedRun(1, rApiAlice, pApiAlice, alice, "", control.RunApplied)
	seedRun(2, rBillBob, pBillAlice, bob, "emergency override reason", control.RunFailed)
	seedRun(3, rSecAlice, pSecAlice, alice, "secret override reason", control.RunApplied)

	// Seed states and drift checks for C (Stacks and Drift).
	for _, st := range []struct {
		env, stack string
		status     control.DriftStatus
		outside    int
		code       int
	}{
		{"prod", "api-core", control.DriftDrifted, 1, 0},
		{"prod", "api-worker", control.DriftDrifted, 0, 2},
		{"prod", "api-edge", control.DriftDrifted, 1, 2},
		{"prod", "billing", control.DriftFailed, 0, 0},
		{"prod", "clean-app", control.DriftClean, 0, 0},
		{"prod", "secret", control.DriftDrifted, 3, 0},
		{"staging", "api-core", control.DriftClean, 0, 0},
	} {
		sealState(t, f.opts.Config, f.loc, st.env, st.stack, 1,
			`{"version":4,"serial":1,"lineage":"lin-`+st.stack+`","resources":[{"mode":"managed","type":"random_pet","name":"p","provider":"provider[\"registry.opentofu.org/hashicorp/random\"]","instances":[{"attributes":{"id":"pet-1"}}]}]}`,
			nil)
		ref := fmt.Sprintf("UIFILTDRIFT%s%s", strings.ToUpper(st.env[:2]), strings.ToUpper(strings.ReplaceAll(st.stack, "-", "")))
		ref = (ref + strings.Repeat("0", 26))[:26]
		at := now.Add(30 * time.Second)
		if err := f.store.BeginDrift(ctx, ref, st.env, st.stack, at); err != nil {
			t.Fatal(err)
		}
		dc := control.DriftCheck{
			Ref: ref, Env: st.env, Stack: st.stack, Status: st.status, StartedAt: at, MadeAt: at.Add(time.Second),
			Outside: st.outside, Code: st.code,
		}
		if st.status == control.DriftFailed {
			dc.Error = "drift plan failed"
		}
		if _, _, err := f.store.FinishDrift(ctx, dc); err != nil {
			t.Fatal(err)
		}
	}

	b := signInGroup(f, "1001", "alice", "acme/platform")
	lim := signInGroup(f, "3003", "limited", "acme/api")

	// A. Plans filters: partial stack name, show=mine, combined, env tab Keep, bad value, empty state.
	p := b.get("/ui/plans?env=prod&stack=api&show=mine")
	if p.status != http.StatusOK {
		t.Fatalf("/ui/plans: %d", p.status)
	}
	checkPage(t, p, "")
	if !strings.Contains(p.body, pApiAlice) || strings.Contains(p.body, pApiBob) || strings.Contains(p.body, pBillAlice) {
		t.Errorf("plans ?env=prod&stack=api&show=mine mismatch: has apiAlice=%v apiBob=%v billAlice=%v",
			strings.Contains(p.body, pApiAlice), strings.Contains(p.body, pApiBob), strings.Contains(p.body, pBillAlice))
	}
	if !strings.Contains(p.body, `href="/ui/plans?env=staging&amp;show=mine&amp;stack=api"`) {
		t.Errorf("plans env tab did not keep stack and show filters")
	}
	p = b.get("/ui/plans?env=prod&stack=no-such-stack")
	if p.status != http.StatusOK || !strings.Contains(p.body, "Clear filters") {
		t.Errorf("plans empty state: %d lacks Clear filters", p.status)
	}
	if bad := b.get("/ui/plans?show=invalid"); bad.status != http.StatusBadRequest {
		t.Errorf("/ui/plans?show=invalid = %d, want 400", bad.status)
	}

	// Limited reader sees only api-* plans, never secret or billing.
	lp := lim.get("/ui/plans?env=prod&stack=secret")
	if lp.status != http.StatusOK || strings.Contains(lp.body, pSecAlice) || !strings.Contains(lp.body, "Clear filters") {
		t.Errorf("limited reader saw secret on /ui/plans")
	}

	// B. Runs filters: stack, status, show=mine, override=true, combined, env tab Keep, empty state, bad values.
	p = b.get("/ui/runs?env=prod&stack=api&show=mine&status=applied")
	if p.status != http.StatusOK || !strings.Contains(p.body, rApiAlice) || strings.Contains(p.body, rBillBob) {
		t.Errorf("runs filtered mismatch: status=%d hasApi=%v hasBill=%v", p.status, strings.Contains(p.body, rApiAlice), strings.Contains(p.body, rBillBob))
	}
	checkPage(t, p, "")
	if !strings.Contains(p.body, `href="/ui/runs?env=staging&amp;show=mine&amp;stack=api&amp;status=applied"`) {
		t.Errorf("runs env tab did not keep filters")
	}
	p = b.get("/ui/runs?env=prod&override=true&status=failed")
	if p.status != http.StatusOK || !strings.Contains(p.body, rBillBob) || strings.Contains(p.body, rApiAlice) || strings.Contains(p.body, rSecAlice) {
		t.Errorf("runs override+failed mismatch: status=%d", p.status)
	}
	p = b.get("/ui/runs?env=prod&stack=no-such-stack")
	if p.status != http.StatusOK || !strings.Contains(p.body, "Clear filters") {
		t.Errorf("runs empty state lacks Clear filters: %d", p.status)
	}
	for _, badPath := range []string{"/ui/runs?show=bogus", "/ui/runs?override=bogus", "/ui/runs?status=bogus"} {
		if bad := b.get(badPath); bad.status != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", badPath, bad.status)
		}
	}
	// Limited reader sees no secret runs even with override=true.
	lr := lim.get("/ui/runs?env=prod&override=true")
	if lr.status != http.StatusOK || strings.Contains(lr.body, rSecAlice) || strings.Contains(lr.body, rBillBob) {
		t.Errorf("limited reader saw unauthorized runs")
	}

	// C. Drift filters: find, status (drifted, outside, code, failed), env tab Keep, empty state, bad value.
	p = b.get("/ui/drift?env=prod&find=api&status=outside")
	if p.status != http.StatusOK || !strings.Contains(p.body, "api-core") || strings.Contains(p.body, "api-worker") || strings.Contains(p.body, "billing") {
		t.Errorf("drift find+outside mismatch: status=%d", p.status)
	}
	checkPage(t, p, "")
	if !strings.Contains(p.body, `href="/ui/drift?env=staging&amp;find=api&amp;status=outside"`) {
		t.Errorf("drift env tab did not keep find and status")
	}
	p = b.get("/ui/drift?env=prod&status=code")
	if p.status != http.StatusOK || !strings.Contains(p.body, "api-edge") || strings.Contains(p.body, "api-core") || strings.Contains(p.body, "api-worker") {
		t.Errorf("drift status=code mismatch")
	}
	// api-worker's check found only merged code not applied yet: it is
	// unapplied, not drift, so the Drift page leaves it out and the
	// Stacks page says it waits.
	p = b.get("/ui/drift?env=prod")
	if p.status != http.StatusOK || strings.Contains(p.body, "api-worker") || !strings.Contains(p.body, "api-edge") {
		t.Errorf("drift list shows unapplied api-worker, or misses api-edge")
	}
	p = b.get("/ui/stacks?env=prod&status=waiting")
	if p.status != http.StatusOK || !strings.Contains(p.body, "api-worker") || strings.Contains(p.body, "api-edge") {
		t.Errorf("stacks status=waiting mismatch: %d", p.status)
	}
	var row string
	for _, r := range strings.Split(p.body, "<tr>")[1:] {
		if r, _, _ = strings.Cut(r, "</tr>"); strings.Contains(r, ">api-worker</a>") {
			row = r
		}
	}
	if !strings.Contains(row, "</span>waiting</td>") || !strings.Contains(row, `class="st-drift">unapplied</td>`) {
		t.Errorf("api-worker's stacks row = %q, want waiting and unapplied", row)
	}
	p = b.get("/ui/drift?env=prod&status=failed")
	if p.status != http.StatusOK || !strings.Contains(p.body, "billing") || strings.Contains(p.body, "api-core") {
		t.Errorf("drift status=failed mismatch")
	}
	p = b.get("/ui/drift?env=prod&find=does-not-exist")
	if p.status != http.StatusOK || !strings.Contains(p.body, "Clear filters") {
		t.Errorf("drift empty state lacks Clear filters")
	}
	if bad := b.get("/ui/drift?status=bogus"); bad.status != http.StatusBadRequest {
		t.Errorf("/ui/drift?status=bogus = %d, want 400", bad.status)
	}
	ld := lim.get("/ui/drift?env=prod&status=outside")
	if ld.status != http.StatusOK || !strings.Contains(ld.body, "api-core") || strings.Contains(ld.body, "secret") {
		t.Errorf("limited reader saw secret on /ui/drift")
	}

	// C. Stacks filters: status (waiting, drifted, failed, clean), find + status surviving env tab, empty state, bad value.
	p = b.get("/ui/stacks?env=prod&find=api&status=drifted")
	if p.status != http.StatusOK || !strings.Contains(p.body, "api-core") || !strings.Contains(p.body, "api-edge") || strings.Contains(p.body, "api-worker") || strings.Contains(p.body, "billing") {
		t.Errorf("stacks find+drifted mismatch: %d", p.status)
	}
	checkPage(t, p, "")
	if !strings.Contains(p.body, `href="/ui/stacks?env=staging&amp;find=api&amp;status=drifted"`) {
		t.Errorf("stacks env tab did not keep find and status")
	}
	p = b.get("/ui/stacks?env=prod&status=clean")
	if p.status != http.StatusOK || !strings.Contains(p.body, "clean-app") || strings.Contains(p.body, "api-core") {
		t.Errorf("stacks status=clean mismatch")
	}
	p = b.get("/ui/stacks?env=prod&status=failed")
	if p.status != http.StatusOK || !strings.Contains(p.body, "billing") || strings.Contains(p.body, "clean-app") {
		t.Errorf("stacks status=failed mismatch")
	}
	p = b.get("/ui/stacks?env=prod&find=nothing-matches")
	if p.status != http.StatusOK || !strings.Contains(p.body, "Clear the filter") {
		t.Errorf("stacks find empty state lacks Clear the filter")
	}
	p = b.get("/ui/stacks?env=prod&find=nothing-matches&status=drifted")
	if p.status != http.StatusOK || !strings.Contains(p.body, "Clear filters") {
		t.Errorf("stacks status empty state lacks Clear filters")
	}
	if bad := b.get("/ui/stacks?status=bogus"); bad.status != http.StatusBadRequest {
		t.Errorf("/ui/stacks?status=bogus = %d, want 400", bad.status)
	}
	ls := lim.get("/ui/stacks?env=prod&status=drifted")
	if ls.status != http.StatusOK || !strings.Contains(ls.body, "api-core") || strings.Contains(ls.body, "secret") {
		t.Errorf("limited reader saw secret on /ui/stacks")
	}
}

func TestAuditUIFiltersAndShortIDs(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, limitedTeamConfig)
	ctx := context.Background()
	cfgID, err := f.store.RecordConfig(ctx, "{}", "", "test", &f.opts.Config.Policy, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 19, 10, 30, 0, 0, time.UTC)

	alice := control.Principal{Issuer: "sso", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice"}
	alice.Detail, _ = json.Marshal(server.Principal{Kind: "person", Issuer: "sso", Subject: "1001", Person: alice.Person, Display: alice.Display})

	// Seed plan + run on api-core (readable by both) and another plan on secret (unreadable by limited).
	planRef := "AUDITSHORTPLAN000000000001"
	planID := "fedcba9876543210fedcba9876543210"
	secRef := "AUDITSECRETPLN000000000001"
	secID := "9876543210fedcba9876543210fedcba"

	if err := f.store.CreatePlan(ctx, control.Plan{
		Ref: planRef, Env: "prod", Stack: "api-core", Author: alice, RequestedAt: at, ConfigID: cfgID,
		Source: control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("b", 40), RefCheck: control.OnRef},
	}, control.TokenUse{}, control.Entry{At: at, Request: "REQ-PLAN", Kind: "request", Op: "plan", Env: "prod", Stacks: []string{"api-core"}, Person: "idp/sam1", Principal: "Sam Chen", Decision: control.Allowed, ConfigID: cfgID}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.FinishPlan(ctx, planRef, control.PlanResult{
		ID: planID, Status: control.Ready, MadeAt: at.Add(time.Second), ExpiresAt: at.Add(24 * time.Hour),
		Risks: []string{"create"}, Changes: 1, Saved: []byte("saved"),
	}, control.Entry{At: at.Add(time.Second), Request: "REQ-PLAN-FIN", Kind: "plan-finished", Op: "plan", Env: "prod", Stacks: []string{"api-core"}, Plan: planID, Person: "idp/sam1", Principal: "Sam Chen", Decision: control.NoDecision, ConfigID: cfgID}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CreatePlan(ctx, control.Plan{
		Ref: secRef, Env: "prod", Stack: "secret", Author: alice, RequestedAt: at, ConfigID: cfgID,
		Source: control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("b", 40), RefCheck: control.OnRef},
	}, control.TokenUse{}, control.Entry{At: at, Request: "REQ-SEC", Kind: "request", Op: "plan", Env: "prod", Stacks: []string{"secret"}, Person: "idp/sam3", Principal: "Sam Hidden", Decision: control.Allowed, ConfigID: cfgID}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.FinishPlan(ctx, secRef, control.PlanResult{
		ID: secID, Status: control.Ready, MadeAt: at.Add(time.Second), ExpiresAt: at.Add(24 * time.Hour),
		Risks: []string{"create"}, Changes: 1, Saved: []byte("saved"),
	}, control.Entry{At: at.Add(time.Second), Request: "REQ-SEC-FIN", Kind: "plan-finished", Op: "plan", Env: "prod", Stacks: []string{"secret"}, Plan: secID, Person: "idp/sam3", Principal: "Sam Hidden", Decision: control.NoDecision, ConfigID: cfgID}); err != nil {
		t.Fatal(err)
	}

	runID := "AUDITSHORTRUNAAAAAAAAAAAA2"
	if _, err := f.store.BeginApply(ctx, control.ApplyRequest{
		RunID: runID, PlanID: planID, Actor: alice, Via: "browser", Now: at.Add(2 * time.Second),
		Audit: control.Entry{At: at.Add(2 * time.Second), Request: "REQ-RUN", Kind: "request", Op: "apply", Env: "prod", Stacks: []string{"api-core"}, Plan: planID, Run: runID, Person: "idp/sam2", Principal: "Sam Patel", Decision: control.Allowed, ConfigID: cfgID},
		Owner: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Audit(ctx, control.Entry{
		At: at.Add(3 * time.Second), Request: "REQ-REFUSED", Kind: "request", Op: "apply", Env: "prod",
		Stacks: []string{"api-core"}, Person: "idp/sam2", Principal: "Sam Patel", Decision: control.Denied, Reason: "no grant", ConfigID: cfgID,
	}); err != nil {
		t.Fatal(err)
	}

	b := signInGroup(f, "1001", "alice", "acme/platform")
	lim := signInGroup(f, "3003", "limited", "acme/api")

	// Date-only Since/Until in UTC, refusals visible by default.
	p := b.get("/ui/audit?since=2026-11-19&until=2026-11-19")
	if p.status != http.StatusOK || !strings.Contains(p.body, "Since (UTC)") || !strings.Contains(p.body, "Until (UTC)") {
		t.Fatalf("audit date-only: status=%d", p.status)
	}
	checkPage(t, p, "")
	if !strings.Contains(p.body, "REQ-REFUSED") {
		t.Errorf("default audit should keep refused rows visible")
	}

	// Result filter: done vs refused.
	pDone := b.get("/ui/audit?result=done")
	if pDone.status != http.StatusOK || strings.Contains(pDone.body, "REQ-REFUSED") || !strings.Contains(pDone.body, "REQ-RUN") {
		t.Errorf("audit result=done failed")
	}
	pRef := b.get("/ui/audit?result=refused")
	if pRef.status != http.StatusOK || !strings.Contains(pRef.body, "REQ-REFUSED") || strings.Contains(pRef.body, "REQ-RUN") {
		t.Errorf("audit result=refused failed")
	}

	// Bad since/until keeps every typed value and renders inline error beside form.
	pBad := b.get("/ui/audit?env=prod&stack=api-core&since=not-a-date&until=also-bad&person=Sam+Chen")
	if pBad.status != http.StatusBadRequest {
		t.Fatalf("audit bad since: status=%d, want 400", pBad.status)
	}
	for _, kept := range []string{`value="not-a-date"`, `value="also-bad"`, `value="Sam Chen"`, `value="api-core"`, "Since must be a UTC date"} {
		if !strings.Contains(pBad.body, kept) {
			t.Errorf("audit bad form did not preserve/show %q", kept)
		}
	}

	// Person by display name: single match filters directly; multi-match lists choices; limited reader never sees Sam Hidden.
	pSingle := b.get("/ui/audit?person=Sam+Chen")
	if pSingle.status != http.StatusOK || !strings.Contains(pSingle.body, "Sam Chen") || strings.Contains(pSingle.body, "REQ-REFUSED") {
		t.Errorf("audit person single name match failed")
	}
	pMulti := b.get("/ui/audit?person=Sam")
	if pMulti.status != http.StatusOK || !strings.Contains(pMulti.body, "Sam Chen") || !strings.Contains(pMulti.body, "Sam Patel") || !strings.Contains(pMulti.body, "idp%2Fsam1") {
		t.Errorf("audit person disambiguation failed: %d", pMulti.status)
	}
	checkPage(t, pMulti, "")
	pLimMulti := lim.get("/ui/audit?person=Sam")
	if pLimMulti.status != http.StatusOK || strings.Contains(pLimMulti.body, "Sam Hidden") || !strings.Contains(pLimMulti.body, "Sam Chen") {
		t.Errorf("limited reader saw hidden person in disambiguation")
	}

	// Short Plan and Run IDs on /ui/audit.
	pShortPlan := b.get("/ui/audit?plan=" + planID[:8])
	if pShortPlan.status != http.StatusOK || !strings.Contains(pShortPlan.body, planID) {
		t.Errorf("audit short plan failed: %d", pShortPlan.status)
	}
	pShortRun := b.get("/ui/audit?run=" + runID[:8])
	if pShortRun.status != http.StatusOK || !strings.Contains(pShortRun.body, "REQ-RUN") {
		t.Errorf("audit short run failed: %d", pShortRun.status)
	}
	if pTooShort := b.get("/ui/audit?plan=" + planID[:7]); pTooShort.status != http.StatusBadRequest {
		t.Errorf("audit <8 plan = %d, want 400", pTooShort.status)
	}
	// Unreadable and unknown short plan IDs give the exact same 404 not-found answer.
	pUnreadable := lim.get("/ui/audit?plan=" + secID[:8])
	pUnknown := lim.get("/ui/audit?plan=99999999")
	if pUnreadable.status != http.StatusNotFound || pUnknown.status != http.StatusNotFound ||
		!strings.Contains(pUnreadable.body, "Plan could not be found:") || !strings.Contains(pUnknown.body, "Plan could not be found:") {
		t.Errorf("audit unreadable=%d unknown=%d, want identical 404", pUnreadable.status, pUnknown.status)
	}
}

func TestShortIDRedirectsAndNoWriteAccept(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t, func(cfg *server.Config) { cfg.DriftEvery = 6 * time.Hour })
	x.driftCheck(second)

	p1 := x.plan(second)
	r1 := x.apply(p1.Plan.ID)

	status, body := x.srv.Call(nilReq(), devSession(t, x.srv), "/v1/drift?env=dev&stack=app")
	var ddoc server.DriftDoc
	if status != http.StatusOK || json.Unmarshal(body, &ddoc) != nil || len(ddoc.Stacks) != 1 || ddoc.Stacks[0].Check == nil {
		t.Fatalf("GET /v1/drift: %d %s", status, body)
	}
	driftRef := ddoc.Stacks[0].Check.Ref

	noFollow := &http.Client{
		Jar:       x.c.Jar,
		Transport: x.c.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Unique short IDs redirect 303 to full pages (preserving query params).
	for _, tc := range []struct {
		from, wantLoc string
	}{
		{"/ui/plans/" + p1.Plan.ID[:8] + "?risk=replace", "/ui/plans/" + p1.Plan.ID + "?risk=replace"},
		{"/ui/runs/" + r1.Run.ID[:8], "/ui/runs/" + r1.Run.ID},
		{"/ui/drift/" + driftRef[:8], "/ui/drift/" + driftRef},
	} {
		resp, err := noFollow.Get(x.base + tc.from)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != tc.wantLoc {
			t.Errorf("GET %s = %d Location=%q, want 303 %q", tc.from, resp.StatusCode, resp.Header.Get("Location"), tc.wantLoc)
		}
	}

	// Too short (<8) and unknown return 404.
	for _, path := range []string{
		"/ui/plans/" + p1.Plan.ID[:7],
		"/ui/plans/00000000",
		"/ui/runs/" + r1.Run.ID[:7],
		"/ui/runs/ZZZZZZZZ",
		"/ui/drift/" + driftRef[:7],
		"/ui/drift/ZZZZZZZZ",
	} {
		resp, err := noFollow.Get(x.base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
	}

	// Write route POST /ui/plans/{short}/apply MUST NOT accept a short ID.
	status, _, _ = visit(t, noFollow, "POST", x.base+"/ui/plans/"+p1.Plan.ID[:8]+"/apply", url.Values{})
	if status != http.StatusNotFound {
		t.Errorf("POST /ui/plans/{short}/apply = %d, want 404", status)
	}
}

func TestShortIDAmbiguousAndUnreadableIdentical(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, limitedTeamConfig)
	ctx := context.Background()
	cfgID, err := f.store.RecordConfig(ctx, "{}", "", "test", &f.opts.Config.Policy, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	now := f.clock.Now().Truncate(time.Second)
	entry := control.Entry{At: now, Kind: "request", Decision: control.Allowed, ConfigID: cfgID}
	alice := control.Principal{Issuer: "sso", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice"}
	alice.Detail, _ = json.Marshal(server.Principal{Kind: "person", Issuer: "sso", Subject: "1001", Person: alice.Person, Display: alice.Display})

	seedPlan := func(ref, id, stack string, i int) {
		at := now.Add(time.Duration(i) * time.Second)
		if err := f.store.CreatePlan(ctx, control.Plan{
			Ref: ref, Env: "prod", Stack: stack, Author: alice, RequestedAt: at, ConfigID: cfgID,
			Source: control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("d", 40), RefCheck: control.OnRef},
		}, control.TokenUse{}, entry); err != nil {
			t.Fatal(err)
		}
		if err := f.store.FinishPlan(ctx, ref, control.PlanResult{
			ID: id, Status: control.Ready, MadeAt: at, ExpiresAt: at.Add(time.Hour),
			Risks: []string{"create"}, Changes: 1, Saved: []byte("saved"),
		}, entry); err != nil {
			t.Fatal(err)
		}
	}
	// Two readable plans on api-core sharing "aaaaaaaa", one unreadable plan on secret starting with "bbbbbbbb".
	seedPlan("AMBIGPLAN00000000000000001", "aaaaaaaa111111111111111111111111", "api-core", 1)
	seedPlan("AMBIGPLAN00000000000000002", "aaaaaaaa222222222222222222222222", "api-core", 2)
	seedPlan("HIDDENPLN00000000000000001", "bbbbbbbb111111111111111111111111", "secret", 3)

	lim := signInGroup(f, "3003", "limited", "acme/api")
	pAmbig := lim.get("/ui/plans/aaaaaaaa")
	pHidden := lim.get("/ui/plans/bbbbbbbb")
	pUnknown := lim.get("/ui/plans/cccccccc")
	if pAmbig.status != http.StatusNotFound || pHidden.status != http.StatusNotFound || pUnknown.status != http.StatusNotFound {
		t.Fatalf("statuses: ambig=%d hidden=%d unknown=%d, want all 404", pAmbig.status, pHidden.status, pUnknown.status)
	}
	norm := func(body, id string) string { return strings.ReplaceAll(body, id, "<ID>") }
	if norm(pAmbig.body, "aaaaaaaa") != norm(pHidden.body, "bbbbbbbb") || norm(pHidden.body, "bbbbbbbb") != norm(pUnknown.body, "cccccccc") {
		t.Errorf("ambiguous, hidden, and unknown short ID 404 pages differ")
	}
}

func TestPlanSearchAndPagersAndStackResourcesPagination(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	ctx := context.Background()
	cfgID, err := f.store.RecordConfig(ctx, "{}", "", "test", &f.opts.Config.Policy, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	now := f.clock.Now().Truncate(time.Second)
	alice := control.Principal{Issuer: "sso", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice"}
	alice.Detail, _ = json.Marshal(server.Principal{Kind: "person", Issuer: "sso", Subject: "1001", Person: alice.Person, Display: alice.Display})

	// E: Plan with 210 changes across create and replace.
	planDoc := mask.Plan{FormatVersion: "1.2", TerraformVersion: "1.13.9"}
	for i := range 210 {
		act := []string{"create"}
		addr := fmt.Sprintf("aws_s3_bucket.b%03d", i)
		if i%30 == 0 {
			act = []string{"delete", "create"}
			addr = fmt.Sprintf("aws_db_instance.db%03d", i)
		}
		planDoc.ResourceChanges = append(planDoc.ResourceChanges, mask.ResourceChange{
			Address: addr, Mode: "managed", Type: "aws_s3_bucket", Name: fmt.Sprintf("n%03d", i),
			Change: mask.Change{Actions: act, After: map[string]any{"id": fmt.Sprintf("id-%d", i)}},
		})
	}
	docBytes, err := json.Marshal(planDoc)
	if err != nil {
		t.Fatal(err)
	}
	planRef := "BIGPLAN0000000000000000001"
	planID := "11112222333344445555666677778888"
	if err := f.store.CreatePlan(ctx, control.Plan{
		Ref: planRef, Env: "prod", Stack: "bigstack", Author: alice, RequestedAt: now, ConfigID: cfgID,
		Source: control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("c", 40), RefCheck: control.OnRef},
	}, control.TokenUse{}, control.Entry{At: now, Kind: "request", Decision: control.Allowed, ConfigID: cfgID}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.FinishPlan(ctx, planRef, control.PlanResult{
		ID: planID, Status: control.Ready, MadeAt: now.Add(time.Second), ExpiresAt: now.Add(24 * time.Hour),
		Risks: []string{"create", "replace"}, Changes: 210, Document: docBytes, Saved: []byte("saved"),
	}, control.Entry{At: now.Add(time.Second), Kind: "plan-finished", Decision: control.NoDecision, ConfigID: cfgID}); err != nil {
		t.Fatal(err)
	}

	var indexRows []control.IndexRow
	for i := range 150 {
		indexRows = append(indexRows, control.IndexRow{
			Address: fmt.Sprintf("module.net.aws_subnet.sub_%03d", i), Type: "aws_subnet",
			Provider: "registry.opentofu.org/hashicorp/aws", ID: fmt.Sprintf("subnet-%03d", i),
		})
	}
	for i := range 80 {
		indexRows = append(indexRows, control.IndexRow{
			Address: fmt.Sprintf("aws_s3_bucket.bkt_%03d", i), Type: "aws_s3_bucket",
			Provider: "registry.opentofu.org/hashicorp/aws", ID: fmt.Sprintf("bkt-%03d", i),
		})
	}
	if _, err := f.store.ReplaceIndex(ctx, control.IndexWrite{
		Env: "prod", Stack: "bigstack", Backend: control.BackendHTTP, Version: 1, At: now, Rows: indexRows,
	}); err != nil {
		t.Fatal(err)
	}

	b := signInGroup(f, "1001", "alice", "acme/platform")

	// E: Plan page has pager BOTH above and below, and q combines with action/risk.
	p := b.get("/ui/plans/" + planID)
	if p.status != http.StatusOK {
		t.Fatalf("big plan page: %d", p.status)
	}
	if strings.Count(p.body, `aria-label="Pages of changes"`) != 2 {
		t.Errorf("expected 2 change pagers (top and bottom), got %d", strings.Count(p.body, `aria-label="Pages of changes"`))
	}
	pSearch := b.get("/ui/plans/" + planID + "?action=replace&q=db030")
	if pSearch.status != http.StatusOK || !strings.Contains(pSearch.body, "aws_db_instance.db030") || !strings.Contains(text(pSearch.doc), "1 of 210 changes match") {
		t.Errorf("plan search+action filter failed: %d", pSearch.status)
	}
	pEmpty := b.get("/ui/plans/" + planID + "?q=no-such-addr")
	if pEmpty.status != http.StatusOK || !strings.Contains(pEmpty.body, "Clear filters") {
		t.Errorf("plan empty search lacks Clear filters")
	}

	// H: Stack Resources page paginates at 200 with top+bottom pagers and whole-set counts.
	s1 := b.get("/ui/stack?stack=bigstack&env=prod")
	if s1.status != http.StatusOK {
		t.Fatalf("big stack page 1: %d", s1.status)
	}
	checkPage(t, s1, "")
	if strings.Count(s1.body, `aria-label="Pages of resources"`) != 2 {
		t.Errorf("expected 2 resource pagers (top and bottom), got %d", strings.Count(s1.body, `aria-label="Pages of resources"`))
	}
	if !strings.Contains(text(s1.doc), "150") || !strings.Contains(text(s1.doc), "80") || !strings.Contains(text(s1.doc), "Page 1 of 2") {
		t.Errorf("stack page 1 missing whole-set strip counts or Page 1 of 2")
	}
	if got := strings.Count(s1.body, `<details class="res">`); got != 200 {
		t.Errorf("stack page 1 rendered %d resources, want 200", got)
	}
	s2 := b.get("/ui/stack?stack=bigstack&env=prod&page=2")
	if s2.status != http.StatusOK || !strings.Contains(text(s2.doc), "Page 2 of 2") {
		t.Fatalf("big stack page 2: %d", s2.status)
	}
	if got := strings.Count(s2.body, `<details class="res">`); got != 30 {
		t.Errorf("stack page 2 rendered %d resources, want 30", got)
	}
	sq := b.get("/ui/stack?stack=bigstack&env=prod&q=bkt_079")
	if sq.status != http.StatusOK || !strings.Contains(sq.body, "bkt_079") || !strings.Contains(text(sq.doc), "1 of 230 resources match") {
		t.Errorf("stack search across pages failed")
	}
	sEmpty := b.get("/ui/stack?stack=bigstack&env=prod&q=does-not-exist")
	if sEmpty.status != http.StatusOK || !strings.Contains(sEmpty.body, "Clear filters") {
		t.Errorf("stack empty search lacks Clear filters")
	}
	if !strings.Contains(s1.body, `href="/ui/audit?env=prod&amp;stack=bigstack"`) {
		t.Errorf("stack page lacks Audit log link")
	}
}

func TestDriftCheckLinksAndMaskedValuesUI(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t, func(cfg *server.Config) { cfg.DriftEvery = 6 * time.Hour })
	x.driftCheck(second)

	status, body := x.srv.Call(nilReq(), devSession(t, x.srv), "/v1/drift?env=dev&stack=app")
	var doc server.DriftDoc
	if status != http.StatusOK || json.Unmarshal(body, &doc) != nil || len(doc.Stacks) != 1 || doc.Stacks[0].Check == nil {
		t.Fatalf("GET /v1/drift: %d %s", status, body)
	}
	driftRef := ddocRef(doc)

	if _, err := x.store.ReplaceIndex(context.Background(), control.IndexWrite{
		Env: server.DevEnv, Stack: "app", Backend: control.BackendHTTP, Version: 2, At: time.Now(),
		Rows: []control.IndexRow{
			{Address: "random_pet.kept", Type: "random_pet", Provider: "registry.opentofu.org/hashicorp/random", ID: "kept-pet"},
			{Address: "random_pet.rotated", Type: "random_pet", Provider: "registry.opentofu.org/hashicorp/random", ID: "rot-pet"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	htmlBody, _ := x.page("/ui/drift/" + driftRef)
	if !strings.Contains(htmlBody, `/ui/stack/resource?address=random_pet.rotated&amp;env=dev&amp;stack=app`) {
		t.Errorf("drift page missing resource link for random_pet.rotated")
	}
	if strings.Contains(htmlBody, `address=local_file.note`) {
		t.Errorf("drift page linked unindexed resource local_file.note")
	}
	if !strings.Contains(htmlBody, "Changed values") || !strings.Contains(htmlBody, mask.Sensitive) {
		t.Errorf("drift page missing Changed values or masked sensitive value")
	}
	if strings.Contains(htmlBody, canaryFirst) || strings.Contains(htmlBody, canarySecond) {
		t.Errorf("drift page leaked raw canary secret")
	}
}

func ddocRef(doc server.DriftDoc) string {
	return doc.Stacks[0].Check.Ref
}
