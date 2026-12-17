package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
)

func TestMergeRequestPageAndLinks(t *testing.T) {
	t.Parallel()
	extra := `
team "net_only" {
  issuer = "sso"
  match  = { groups = ["acme/net-only"] }
}
team "outsiders" {
  issuer = "sso"
  match  = { groups = ["acme/outsiders"] }
}
grant {
  teams  = ["net_only"]
  stacks = ["network"]
  envs   = ["prod"]
  can    = ["read"]
}
`
	f := newFixtureOn(t, controltest.SQLite, extra)
	ctx := context.Background()

	// Seed a real plan on MR 42 via CI to get valid config, author, and repo.
	p1ID := f.plan(nil)
	p1, err := f.store.Plan(ctx, p1ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// Seed a second stack ("db") on that same earlier commit (will be dropped by commit 2),
	// and a second commit that plans "network" (updated) and "unchanged" (no-changes).
	t1 := p1.RequestedAt.Add(time.Second)
	t2 := p1.RequestedAt.Add(2 * time.Minute)
	sha2 := strings.Repeat("b", 40)
	addPlanRow := func(ref, id, stack, commit string, status control.PlanStatus, changes int, docJSON string, at time.Time, merge control.PlanMerge, sourceRef string, origin string) {
		t.Helper()
		p := control.Plan{
			Ref: ref, Env: "prod", Stack: stack,
			Author:      p1.Author,
			Teams:       p1.Teams,
			Origin:      json.RawMessage(origin),
			RequestedAt: at,
			ConfigID:    p1.ConfigID,
			Source:      control.PlanSource{Repo: "infra", Ref: sourceRef, Commit: commit, RefCheck: control.OnRef},
			Merge:       merge,
		}
		if err := f.store.CreatePlan(ctx, p, control.TokenUse{}, control.Entry{At: at, Request: ref, Kind: "request", Decision: control.Allowed}); err != nil {
			t.Fatalf("create %s: %v", ref, err)
		}
		if status == control.Planning {
			return
		}
		var expires time.Time
		if status == control.Ready {
			expires = at.Add(24 * time.Hour)
		}
		res := control.PlanResult{
			ID: id, Status: status, MadeAt: at.Add(time.Second), ExpiresAt: expires,
			Changes: changes, Document: json.RawMessage(docJSON), Text: "plan text\n",
			Saved: []byte("saved-" + id), Merge: merge, Tofu: &control.TofuPlan{},
		}
		if err := f.store.FinishPlan(ctx, ref, res, control.Entry{At: res.MadeAt, Request: ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
			t.Fatalf("finish %s: %v", ref, err)
		}
	}
	const mrOrigin = `{"kind":"gitlab-merge-request","issuer":"https://gitlab.example","project_id":"4242","project":"acme/infra","merge_request":42}`
	const createDoc = `{"format_version":"1.2","terraform_version":"1.13.9","resource_changes":[{"address":"random_pet.a","mode":"managed","type":"random_pet","name":"a","change":{"actions":["create"],"before":null,"after":{"length":2}}}]}`
	const noopDoc = `{"format_version":"1.2","terraform_version":"1.13.9","resource_changes":[{"address":"random_pet.a","mode":"managed","type":"random_pet","name":"a","change":{"actions":["no-op"],"before":{"id":"1"},"after":{"id":"1"}}}]}`

	addPlanRow("MRDB0000000000000000000001", "11111111111111111111111111111111", "payments", p1.Source.Commit, control.Preview, 1, createDoc, t1, control.PlanMerge{}, "refs/heads/add-subnet-d", mrOrigin)
	addPlanRow("MRNET000000000000000000002", "22222222222222222222222222222222", "network", sha2, control.Preview, 1, createDoc, t2, control.PlanMerge{}, "refs/heads/add-subnet-d", mrOrigin)
	addPlanRow("MRNOOP00000000000000000003", "33333333333333333333333333333333", "unchanged", sha2, control.NoChanges, 0, noopDoc, t2.Add(time.Second), control.PlanMerge{}, "refs/heads/add-subnet-d", mrOrigin)

	// Sign in as platform reader (reads all stacks).
	b := f.browser()
	b.signIn("/ui/")

	// Before merge: page renders current plans, unchanged group, dropped stack,
	// commit history with older commit folded, GitLab wording, and no auto-refresh.
	pg := b.get("/ui/repos/infra/merge-requests/42")
	if pg.status != http.StatusOK {
		t.Fatalf("MR page before merge: %d %s", pg.status, pg.body)
	}
	checkPage(t, pg, "")
	txt := text(pg.doc)
	for _, want := range []string{
		"Merge request !42",
		"Open on GitLab",
		"Current plans",
		"network@prod",
		"No changes in 1 stack",
		"unchanged@prod",
		"Not planned on newest commit",
		"An earlier commit planned these stacks",
		"payments",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("MR page lacks %q:\n%s", want, txt)
		}
	}
	if strings.Contains(pg.body, `http-equiv="refresh"`) {
		t.Errorf("settled MR page should not auto-refresh")
	}
	// Verify newest commit is open and older commit is folded.
	commits := everyOf(pg.doc, classed("mr-commit"))
	if len(commits) != 2 {
		t.Fatalf("got %d commit folds, want 2", len(commits))
	}
	if _, open := attr(commits[0], "open"); !open {
		t.Errorf("newest commit should be open")
	}
	if _, open := attr(commits[1], "open"); open {
		t.Errorf("older commit should be folded")
	}

	// Twelve pushes of another merge request: the page lists the ten
	// newest commits and links to the rest.
	const manyOrigin = `{"kind":"gitlab-merge-request","issuer":"https://gitlab.example","project_id":"4242","project":"acme/infra","merge_request":77}`
	for i := range 12 {
		addPlanRow(fmt.Sprintf("MRMANY%020d", i), fmt.Sprintf("%032x", 0x7700+i), "network", fmt.Sprintf("%040x", 0x7700+i), control.Preview, 1, createDoc,
			t1.Add(time.Duration(i)*time.Second), control.PlanMerge{}, "refs/heads/many", manyOrigin)
	}
	many := b.get("/ui/repos/infra/merge-requests/77")
	checkPage(t, many, "")
	if got := len(everyOf(many.doc, classed("mr-commit"))); got != 10 || !strings.Contains(text(many.doc), "Show 2 older commits") {
		t.Errorf("a merge request of 12 commits lists %d, want 10 and a link to 2 older ones", got)
	}
	manyAll := b.get("/ui/repos/infra/merge-requests/77?commits=all")
	checkPage(t, manyAll, "")
	if got := len(everyOf(manyAll.doc, classed("mr-commit"))); got != 12 || strings.Contains(text(manyAll.doc), "older commit") {
		t.Errorf("?commits=all lists %d commits, want 12 and no link", got)
	}
	if bad := b.get("/ui/repos/infra/merge-requests/77?commits=5"); bad.status != http.StatusBadRequest {
		t.Errorf("?commits=5: %d, want 400", bad.status)
	}

	// Links to /ui/repos/infra/merge-requests/42 from plan page and Plans page.
	wantHref := `href="/ui/repos/infra/merge-requests/42"`
	planPg := b.get("/ui/plans/22222222222222222222222222222222")
	if planPg.status != http.StatusOK || !strings.Contains(planPg.body, wantHref) {
		t.Errorf("plan page missing link to MR page: %d", planPg.status)
	}
	checkPage(t, planPg, "")

	plansPg := b.get("/ui/plans?env=prod")
	if plansPg.status != http.StatusOK || !strings.Contains(plansPg.body, wantHref) {
		t.Errorf("Plans page missing link to MR page: %d", plansPg.status)
	}
	checkPage(t, plansPg, "")

	// Command palette includes the merge request for a reader with access.
	pal := b.get("/ui/palette")
	if pal.status != http.StatusOK {
		t.Fatalf("palette: %d", pal.status)
	}
	var palDoc struct {
		MergeRequests []paletteEntry `json:"merge_requests"`
	}
	if err := json.Unmarshal([]byte(pal.body), &palDoc); err != nil {
		t.Fatalf("decode palette: %v", err)
	}
	foundPal := false
	for _, it := range palDoc.MergeRequests {
		if it.Href == "/ui/repos/infra/merge-requests/42" && strings.Contains(it.Label, "!42") {
			foundPal = true
		}
	}
	if !foundPal {
		t.Errorf("palette merge_requests = %+v, want entry for !42", palDoc.MergeRequests)
	}

	// After merge: add a ready default-branch plan with PlanMerge -> Waiting to apply
	// links to MR page, MR page shows merged badge, title, and Review and apply.
	mergeSHA := strings.Repeat("c", 40)
	t3 := t2.Add(2 * time.Minute)
	addPlanRow("MRMERG00000000000000000004", "44444444444444444444444444444444", "network", mergeSHA, control.Ready, 1, createDoc, t3,
		control.PlanMerge{Number: 42, Title: "Expand prod network", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/42", Display: "Alice"},
		"refs/heads/main", `{}`)

	pgMerged := b.get("/ui/repos/infra/merge-requests/42")
	if pgMerged.status != http.StatusOK {
		t.Fatalf("MR page after merge: %d %s", pgMerged.status, pgMerged.body)
	}
	checkPage(t, pgMerged, "")
	txtMerged := text(pgMerged.doc)
	for _, want := range []string{"merged", "Expand prod network", "merged by Alice", "Review and apply"} {
		if !strings.Contains(txtMerged, want) {
			t.Errorf("merged MR page lacks %q:\n%s", want, txtMerged)
		}
	}

	pendingPg := b.get("/ui/pending")
	if pendingPg.status != http.StatusOK || !strings.Contains(pendingPg.body, wantHref) {
		t.Errorf("Waiting to apply page missing link to MR page: %d", pendingPg.status)
	}
	checkPage(t, pendingPg, "")

	// A planning plan on the MR turns on auto-refresh.
	addPlanRow("MRPLAN00000000000000000005", "", "payments", mergeSHA, control.Planning, 0, "", t3.Add(time.Second),
		control.PlanMerge{Number: 42}, "refs/heads/main", `{}`)
	pgActive := b.get("/ui/repos/infra/merge-requests/42")
	if pgActive.status != http.StatusOK || !strings.Contains(pgActive.body, `<meta http-equiv="refresh" content="30">`) {
		t.Errorf("active MR page missing 30s refresh: %d", pgActive.status)
	}
	checkPage(t, pgActive, "")

	// Scoped reader ("net_only") sees only network, never db or unchanged.
	claims, info := oidctest.GitLabPerson()
	claims["sub"], claims["preferred_username"], claims["name"], info["sub"], info["groups"] = "2002", "cara", "Cara", "2002", []string{"acme/net-only"}
	f.is.SetPerson(claims, info)
	scoped := f.browser()
	scoped.signIn("/ui/")
	pgScoped := scoped.get("/ui/repos/infra/merge-requests/42")
	if pgScoped.status != http.StatusOK {
		t.Fatalf("scoped reader: %d", pgScoped.status)
	}
	checkPage(t, pgScoped, "")
	if strings.Contains(pgScoped.body, "payments") || strings.Contains(pgScoped.body, "unchanged") {
		t.Errorf("scoped reader page leaked unreadable stacks")
	}

	// Outsider with no readable plans gets 404 identical to unknown MR and unknown repo.
	claims["sub"], claims["preferred_username"], claims["name"], info["sub"], info["groups"] = "2003", "dan", "Dan", "2003", []string{"acme/outsiders"}
	f.is.SetPerson(claims, info)
	outsider := f.browser()
	outsider.signIn("/ui/")
	pOut := outsider.get("/ui/repos/infra/merge-requests/42")
	pMissing := b.get("/ui/repos/infra/merge-requests/999")
	pNoRepo := b.get("/ui/repos/nope/merge-requests/42")
	if pOut.status != http.StatusNotFound || pMissing.status != http.StatusNotFound || pNoRepo.status != http.StatusNotFound {
		t.Fatalf("expected 404s: out=%d missing=%d norepo=%d", pOut.status, pMissing.status, pNoRepo.status)
	}
	// Bad number returns 404.
	if pBad := b.get("/ui/repos/infra/merge-requests/notanumber"); pBad.status != http.StatusNotFound {
		t.Errorf("bad number: got %d, want 404", pBad.status)
	}

	// GitHub repository wording: Pull request #42, Open on GitHub, /pull/42.
	if err := f.store.AddRepo(ctx, control.Repo{
		Name: "web", Forge: "ghe", Kind: control.GitHub, ForgeURL: "https://github.example.com",
		Project: "acme/web", ProjectID: "777001", DefaultBranch: "main", WebURL: "https://github.example.com/acme/web",
		Origin: control.FromAPI, AddedBy: "alice", AddedAt: t1,
	}, control.Commit{Repo: "web", SHA: strings.Repeat("d", 40), ReadAt: t1, Stacks: json.RawMessage("[]"), Diagnostics: json.RawMessage("[]")},
		control.Entry{At: t1, Request: "add-web", Kind: "repo-add", Decision: control.Allowed}, nil); err != nil {
		t.Fatalf("add github repo: %v", err)
	}
	ghPlan := control.Plan{
		Ref: "GHMR0000000000000000000001", Env: "prod", Stack: "network",
		Author: p1.Author, Teams: p1.Teams,
		Origin:      json.RawMessage(`{"kind":"github-run","repository_id":"777001","repository":"acme/web","run":"99","ref":"refs/pull/42/merge","event":"pull_request"}`),
		RequestedAt: t3.Add(2 * time.Second), ConfigID: p1.ConfigID,
		Source: control.PlanSource{Repo: "web", Ref: "refs/pull/42/merge", Commit: strings.Repeat("d", 40), RefCheck: control.OnRef},
	}
	if err := f.store.CreatePlan(ctx, ghPlan, control.TokenUse{}, control.Entry{At: ghPlan.RequestedAt, Request: ghPlan.Ref, Kind: "request", Decision: control.Allowed}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.FinishPlan(ctx, ghPlan.Ref, control.PlanResult{
		ID: "55555555555555555555555555555555", Status: control.Preview, MadeAt: ghPlan.RequestedAt.Add(time.Second),
		Changes: 1, Document: json.RawMessage(createDoc), Text: "gh plan\n", Tofu: &control.TofuPlan{},
	}, control.Entry{At: ghPlan.RequestedAt.Add(time.Second), Request: ghPlan.Ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
		t.Fatal(err)
	}
	pgGH := b.get("/ui/repos/web/merge-requests/42")
	if pgGH.status != http.StatusOK {
		t.Fatalf("GitHub PR page: %d %s", pgGH.status, pgGH.body)
	}
	checkPage(t, pgGH, "")
	txtGH := text(pgGH.doc)
	for _, want := range []string{"Pull request #42", "Open on GitHub"} {
		if !strings.Contains(txtGH, want) {
			t.Errorf("GitHub PR page lacks %q:\n%s", want, txtGH)
		}
	}
	if !strings.Contains(pgGH.body, `href="https://github.example.com/acme/web/pull/42"`) {
		t.Errorf("GitHub PR page missing external /pull/42 link")
	}
	// Ensure zero mixing with GitLab MR 42.
	if strings.Contains(txtGH, "Expand prod network") {
		t.Errorf("GitHub PR #42 mixed in GitLab MR !42 data")
	}
}
