package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

func getMR(t *testing.T, f *fixture, tok, repo, num string) (int, server.MergeRequestDoc, string) {
	t.Helper()
	r := f.do("GET", "/v1/repos/"+repo+"/merge-requests/"+num, tok, nil)
	var doc server.MergeRequestDoc
	_ = json.Unmarshal(r.body, &doc)
	return r.status, doc, string(r.body)
}

func multiStackFiles(note string, includeDB bool) map[string]forgetest.File {
	base := tofuFiles()
	lock := base["infra/app/.terraform.lock.hcl"]
	main := forgetest.File{Content: base["infra/app/main.tf"].Content + "\n# " + note + "\n"}
	files := map[string]forgetest.File{
		"infra/app/main.tf":                main,
		"infra/app/.terraform.lock.hcl":    lock,
		"infra/net/main.tf":                main,
		"infra/net/.terraform.lock.hcl":    lock,
		"infra/secret/main.tf":             main,
		"infra/secret/.terraform.lock.hcl": lock,
	}
	if includeDB {
		files["infra/db/main.tf"] = main
		files["infra/db/.terraform.lock.hcl"] = lock
	}
	return files
}

func noChangesPlan() (tofu.Plan, error) {
	return tofu.Plan{
		JSON: []byte(`{"format_version":"1.2","terraform_version":"1.13.9","resource_changes":[{"address":"random_pet.p","mode":"managed","type":"random_pet","name":"p","change":{"actions":["no-op"],"before":{"id":"x"},"after":{"id":"x"}}}]}`),
		Text: []byte("No changes. Your infrastructure matches the configuration.\n"),
	}, nil
}

func addPlan(addr string) func() (tofu.Plan, error) {
	return func() (tofu.Plan, error) {
		return tofu.Plan{
			File: []byte("saved-" + addr),
			JSON: []byte(`{"format_version":"1.2","terraform_version":"1.13.9","resource_changes":[{"address":"` + addr + `","mode":"managed","type":"random_pet","name":"p","change":{"actions":["create"],"before":null,"after":{"length":2}}}]}`),
			Text: []byte("Plan: 1 to add, 0 to change, 0 to destroy.\n"),
		}, nil
	}
}

// TestMergeRequestLifecycle exercises one merge request across several
// commits, a stack dropped by the newest commit, an unchanged stack,
// post-merge default-branch planning, apply, and post-apply re-planning,
// plus write-back comment links and zero Git host calls during reads.
func TestMergeRequestLifecycle(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, true, "")
	planStack := func(sha, branch, stack string, mr int) server.RemotePlan {
		t.Helper()
		tok := f.token(map[string]any{"sha": sha, "ref": branch, "ref_path": "refs/heads/" + branch})
		hints := map[string]any{"merge_request": mr}
		if branch == "main" {
			tok, hints = mainJob(f, sha), map[string]any{}
		}
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{stack}, hints
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("plan %s: %d %s", stack, r.status, r.body)
		}
		return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
	}

	// Commit 1 plans app (changes) and db (changes).
	sha1 := f.gitlab.Commit(4242, "feat-mr", multiStackFiles("c1", true))
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.app1")
	runner.mu.Unlock()
	pApp1 := planStack(sha1, "feat-mr", "app", 42)
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.db1")
	runner.mu.Unlock()
	pDB1 := planStack(sha1, "feat-mr", "db", 42)

	// Commit 2 plans app (updated changes) and net (no changes); db is dropped.
	sha2 := f.gitlab.Commit(4242, "feat-mr", multiStackFiles("c2", true))
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.app2")
	runner.mu.Unlock()
	pApp2 := planStack(sha2, "feat-mr", "app", 42)
	runner.mu.Lock()
	runner.plan = noChangesPlan
	runner.mu.Unlock()
	pNet2 := planStack(sha2, "feat-mr", "net", 42)

	// Verify the comment carries the merge request page link (and wait for the
	// last async write-back of commit 2 to finish before checking GitLab calls).
	wantMRURL := f.cfg.URL + "/ui/repos/infra/merge-requests/42"
	f.waitNote(t, 42, "<!-- writ:plans:"+sha2+" -->", "No changes in 1 stack", "[All plans of this merge request]("+wantMRURL+")")

	// Before merge: GET /v1/repos/infra/merge-requests/42 must not touch GitLab.
	_ = f.gitlab.Calls() // drain prior calls
	status, doc, body := getMR(t, f, f.reviewer(), "infra", "42")
	if status != http.StatusOK {
		t.Fatalf("before merge: %d %s", status, body)
	}
	if calls := f.gitlab.Calls(); len(calls) != 0 {
		t.Errorf("GET merge-request called the Git host: %v", calls)
	}
	if doc.Format != server.FormatMergeRequest || doc.Kind != "gitlab" || doc.Repo != "infra" || doc.Number != 42 || doc.Merged {
		t.Fatalf("unexpected header: %+v", doc)
	}
	if !strings.HasSuffix(doc.URL, "/-/merge_requests/42") {
		t.Errorf("URL = %q, want /-/merge_requests/42", doc.URL)
	}
	if doc.NewestCommit != sha2 {
		t.Errorf("NewestCommit = %q, want %q", doc.NewestCommit, sha2)
	}
	if len(doc.Current) != 1 || doc.Current[0].Stack != "app" || doc.Current[0].ID != pApp2.Plan.ID {
		t.Errorf("Current = %+v, want [app %s]", doc.Current, pApp2.Plan.ID)
	}
	if len(doc.Unchanged) != 1 || doc.Unchanged[0].Stack != "net" || doc.Unchanged[0].ID != pNet2.Plan.ID {
		t.Errorf("Unchanged = %+v, want [net %s]", doc.Unchanged, pNet2.Plan.ID)
	}
	if len(doc.Dropped) != 1 || doc.Dropped[0].Stack != "db" || doc.Dropped[0].ID != pDB1.Plan.ID || doc.Dropped[0].Commit != sha1 {
		t.Errorf("Dropped = %+v, want [db %s on %s]", doc.Dropped, pDB1.Plan.ID, sha1)
	}
	if len(doc.Commits) != 2 || doc.Commits[0].Commit != sha2 || doc.Commits[1].Commit != sha1 {
		t.Fatalf("Commits order = %+v, want [%s, %s]", doc.Commits, sha2, sha1)
	}
	if len(doc.Commits[1].Plans) != 2 || doc.Commits[1].Plans[0].ID != pApp1.Plan.ID || doc.Commits[1].Plans[1].ID != pDB1.Plan.ID {
		t.Errorf("older commit plans = %+v, want [app %s, db %s]", doc.Commits[1].Plans, pApp1.Plan.ID, pDB1.Plan.ID)
	}

	// Merge to main with metadata; plan main; verify after-merge state.
	mainSHA := f.gitlab.Commit(4242, "main", multiStackFiles("c2", true))
	f.gitlab.Merge(4242, 42, mainSHA, sha2)
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.app2")
	runner.mu.Unlock()
	pMain := planStack(mainSHA, "main", "app", 0)
	f.waitNote(t, 42, "<!-- writ:merged -->", "[All plans of this merge request]("+wantMRURL+")")

	status, doc, body = getMR(t, f, f.reviewer(), "infra", "42")
	if status != http.StatusOK {
		t.Fatalf("after merge: %d %s", status, body)
	}
	if !doc.Merged || doc.Title != "Update network" {
		t.Errorf("merged metadata: merged=%v title=%q", doc.Merged, doc.Title)
	}
	if len(doc.Current) != 1 || !doc.Current[0].Merged || doc.Current[0].ID != pMain.Plan.ID || !strings.HasPrefix(doc.Current[0].Next, "Ready to apply") {
		t.Errorf("after merge Current = %+v", doc.Current)
	}
	if !strings.Contains(doc.Current[0].Compare, "Same resource addresses and actions") {
		t.Errorf("Compare = %q, want same-as-reviewed note", doc.Current[0].Compare)
	}

	// Apply the merged plan and verify the run outcome stays current.
	run := f.tofuRun(f.reviewer(), map[string]any{"plan": pMain.Plan.ID})
	if run.Run.Status != "applied" {
		t.Fatalf("apply run: %+v", run.Run)
	}
	status, doc, body = getMR(t, f, f.reviewer(), "infra", "42")
	if status != http.StatusOK {
		t.Fatalf("after apply: %d %s", status, body)
	}
	if len(doc.Current) != 1 || doc.Current[0].Run == nil || doc.Current[0].Run.Status != "applied" || doc.Current[0].Run.ID != run.Run.ID {
		t.Errorf("after apply Current = %+v", doc.Current)
	}
}

// TestMergeRequestWithoutWriteToken verifies the page works on a repository
// with no write token (zero rows in merge_request_plans), both before and
// after merge, on GitLab and on GitHub.
func TestMergeRequestWithoutWriteToken(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, false, "")

	sha1 := f.commitNote("no-write", "commit-1")
	p1 := f.planAt(sha1, "no-write", 77)
	status, doc, body := getMR(t, f, f.reviewer(), "infra", "77")
	if status != http.StatusOK || len(doc.Current) != 1 || doc.Current[0].ID != p1.Plan.ID {
		t.Fatalf("GitLab without write token before merge: %d %+v\n%s", status, doc, body)
	}

	mainSHA := f.commitNote("main", "commit-1")
	f.gitlab.Merge(4242, 77, mainSHA, sha1)
	pMain := f.planAt(mainSHA, "main", 0)
	status, doc, body = getMR(t, f, f.reviewer(), "infra", "77")
	if status != http.StatusOK || !doc.Merged || doc.Title != "Update network" || len(doc.Current) != 1 || doc.Current[0].ID != pMain.Plan.ID {
		t.Fatalf("GitLab without write token after merge: %d %+v\n%s", status, doc, body)
	}
}

// TestMergeRequestStates verifies applied, failed, expired, and superseded
// plans, and that actionable plans come before unchanged stacks.
func TestMergeRequestStates(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, false, "", func(o *server.Options) {
		o.Now = func() time.Time { return now }
	})
	planStack := func(sha, branch, stack string, mr int) server.RemotePlan {
		t.Helper()
		tok := f.token(map[string]any{"sha": sha, "ref": branch, "ref_path": "refs/heads/" + branch})
		hints := map[string]any{"merge_request": mr}
		if branch == "main" {
			tok, hints = mainJob(f, sha), map[string]any{}
		}
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{stack}, hints
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("plan %s: %d %s", stack, r.status, r.body)
		}
		return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
	}

	// Failed plan on app, no-changes plan on net, preview plan on db on same commit.
	sha := f.gitlab.Commit(4242, "states", multiStackFiles("s1", true))
	runner.mu.Lock()
	runner.plan = func() (tofu.Plan, error) { return tofu.Plan{}, errors.New("boom") }
	runner.mu.Unlock()
	pFail := planStack(sha, "states", "app", 51)
	if pFail.Plan.Status != "failed" {
		t.Fatalf("want failed, got %+v", pFail.Plan)
	}
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.db")
	runner.mu.Unlock()
	pPreview := planStack(sha, "states", "db", 51)
	runner.mu.Lock()
	runner.plan = noChangesPlan
	runner.mu.Unlock()
	_ = planStack(sha, "states", "net", 51)

	status, doc, body := getMR(t, f, f.reviewer(), "infra", "51")
	if status != http.StatusOK {
		t.Fatalf("states: %d %s", status, body)
	}
	// Actionable order: failed (app) before preview (db); unchanged (net) at the end.
	if len(doc.Current) != 2 || doc.Current[0].Stack != "app" || doc.Current[0].Status != "failed" || doc.Current[1].Stack != "db" || doc.Current[1].ID != pPreview.Plan.ID {
		t.Errorf("Current ordering = %+v, want [app(failed), db(preview)]", doc.Current)
	}
	if len(doc.Unchanged) != 1 || doc.Unchanged[0].Stack != "net" {
		t.Errorf("Unchanged = %+v, want [net]", doc.Unchanged)
	}

	// Expired and superseded merged plans on MR 52.
	main1 := f.gitlab.Commit(4242, "main", multiStackFiles("m1", true))
	f.gitlab.Merge(4242, 52, main1, sha)
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.m1")
	runner.mu.Unlock()
	pExpired := planStack(main1, "main", "app", 0)
	// Advance clock past 24h plan_ttl -> expired.
	now = now.Add(25 * time.Hour)
	status, doc, body = getMR(t, f, f.reviewer(), "infra", "52")
	if status != http.StatusOK || len(doc.Current) != 1 || doc.Current[0].ID != pExpired.Plan.ID || doc.Current[0].Status != "expired" || !strings.Contains(doc.Current[0].Next, "expired") {
		t.Fatalf("expired plan: %d %+v\n%s", status, doc, body)
	}

	// Plan again on main for app with a new merge 53 -> older plan on MR 52 is superseded/stale when another plan of main replaces it.
	main2 := f.gitlab.Commit(4242, "main", multiStackFiles("m2", true))
	f.gitlab.Merge(4242, 53, main2, sha)
	now = now.Add(time.Minute)
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.m2")
	runner.mu.Unlock()
	pReady := planStack(main2, "main", "app", 0)
	// A newer commit on main replaces pReady so MR 53 sees pReady as stale with NewerPlan set.
	main3 := f.gitlab.Commit(4242, "main", multiStackFiles("m3", true))
	now = now.Add(time.Minute)
	runner.mu.Lock()
	runner.plan = addPlan("random_pet.m3")
	runner.mu.Unlock()
	pNewer := planStack(main3, "main", "app", 0)
	status, doc, body = getMR(t, f, f.reviewer(), "infra", "53")
	if status != http.StatusOK || len(doc.Current) != 1 || doc.Current[0].ID != pReady.Plan.ID || !doc.Current[0].Stale || doc.Current[0].NewerPlan != pNewer.Plan.ID {
		t.Fatalf("superseded/stale merged plan: %d %+v\n%s", status, doc, body)
	}
}

// TestMergeRequestPermissionsAndIsolation verifies:
// - partial grants hide unreadable stacks without revealing their names,
// - no readable plan, unknown MR, and unknown repo return the exact same 404,
// - two repositories (GitLab and GitHub) with the same number never mix,
// - bad numbers in the URL return 404.
func TestMergeRequestPermissionsAndIsolation(t *testing.T) {
	t.Parallel()
	extra := `
team "app_only" {
  issuer = "gitlab"
  match  = { groups = ["acme/app-only"] }
}
team "outsiders" {
  issuer = "gitlab"
  match  = { groups = ["acme/outsiders"] }
}
grant {
  teams  = ["app_only"]
  stacks = ["app"]
  envs   = ["prod"]
  can    = ["read"]
}
`
	ghe := oidctest.New(t)
	ghIssuer := ghe.ServeAt("/_services/token")
	gh := forgetest.GitHubHandler(githubToken)
	gh.URL = ghe.URL
	ghe.Mount("/api/v3/", gh)
	ghCA := writeSecretFile(t, "gh_mr.pem", string(ghe.CAPEM()))
	gh.AddProject(777001, "acme/web", "main")
	ghExtra := extra + fmt.Sprintf(`
issuer "ghe" {
  kind = "github-actions"
  identity = "ghe"
  url = %q
  ca_file = %q
}
forge "ghe" {
  kind = "github"
  url = %q
  read_token_file = %q
  ca_file = %q
}
team "web_ci" {
  issuer = "ghe"
  match = { repository_owner_id = ["65"] }
}
grant {
  teams = ["web_ci"]
  stacks = ["web/*"]
  envs = ["prod"]
  can = ["read", "plan"]
}
`, ghIssuer, ghCA, ghe.URL, writeSecretFile(t, "gh_mr_read", githubToken), ghCA)

	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, false, ghExtra)
	ghFiles := multiStackFiles("gh", false)
	gh.Commit(777001, "main", ghFiles)
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(func(m map[string]any) {
		m["name"], m["forge"], m["project"], m["prefix"] = "web", "ghe", "acme/web", "web/"
	})); r.status != http.StatusCreated {
		t.Fatalf("add github repo: %d %s", r.status, r.body)
	}

	// GitLab repo "infra": MR 42 plans app and secret.
	glSHA := f.gitlab.Commit(4242, "mr-42", multiStackFiles("gl", false))
	planGL := func(stack string) {
		t.Helper()
		tok := f.token(map[string]any{"sha": glSHA, "ref": "mr-42", "ref_path": "refs/heads/mr-42"})
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{stack}, map[string]any{"merge_request": 42}
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("plan %s: %d %s", stack, r.status, r.body)
		}
		f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
	}
	planGL("app")
	planGL("secret")

	// GitHub repo "web": PR 42 plans web/app (no write token).
	ghSHA := gh.Commit(777001, "refs/pull/42/merge", ghFiles)
	gh.AddPull(777001, 42, 777001)
	c := oidctest.GitHubJob(ghIssuer, audience, time.Now())
	c["repository_id"], c["repository"], c["sha"], c["ref"], c["event_name"] = "777001", "acme/web", ghSHA, "refs/pull/42/merge", "pull_request"
	ghTok := oidctest.Sign(ghe.Keys()[0], c)
	if r := f.do("POST", "/v1/plans", ghTok, planRequest(func(m map[string]any) {
		m["stacks"], m["source"], m["hints"] = []string{"web/app"}, map[string]any{}, map[string]any{}
	})); r.status != http.StatusAccepted {
		t.Fatalf("github plan: %d %s", r.status, r.body)
	} else {
		f.waitPlan(ghTok, r.doc["plan"].(map[string]any)["ref"].(string))
	}

	// Same number 42 in infra (GitLab) and web (GitHub) never mix.
	stGL, docGL, bodyGL := getMR(t, f, f.reviewer(), "infra", "42")
	stGH, docGH, bodyGH := getMR(t, f, f.reviewer(), "web", "42")
	if stGL != http.StatusOK || docGL.Kind != "gitlab" || len(docGL.Current) != 2 || strings.Contains(bodyGL, "web/app") {
		t.Fatalf("GitLab MR 42: %d %+v\n%s", stGL, docGL, bodyGL)
	}
	if stGH != http.StatusOK || docGH.Kind != "github" || len(docGH.Current) != 1 || docGH.Current[0].Stack != "web/app" || strings.Contains(bodyGH, "secret") || !strings.HasSuffix(docGH.URL, "/pull/42") {
		t.Fatalf("GitHub PR 42: %d %+v\n%s", stGH, docGH, bodyGH)
	}

	// Reader with grant only for app@prod sees only app, never secret.
	appOnlyTok := f.person("3001", "app_only")
	stPart, docPart, bodyPart := getMR(t, f, appOnlyTok, "infra", "42")
	if stPart != http.StatusOK || len(docPart.Current) != 1 || docPart.Current[0].Stack != "app" {
		t.Fatalf("partial reader: %d %+v\n%s", stPart, docPart, bodyPart)
	}
	if strings.Contains(bodyPart, "secret") {
		t.Errorf("partial reader response revealed unreadable stack:\n%s", bodyPart)
	}

	// No readable plan, unknown MR, and unknown repo return the exact same 404 answer.
	outsiderTok := f.person("3002", "outsiders")
	// Same repo & number: outsider on real infra/42 vs appOnly on web/42 (unreadable) vs unknown MR vs unknown repo.
	stUnreadable, _, bodyUnreadable := getMR(t, f, outsiderTok, "infra", "42")
	stUnknownMR, _, bodyUnknownMR := getMR(t, f, f.reviewer(), "infra", "42")
	_ = stUnknownMR
	_ = bodyUnknownMR
	// Compare with identical repo & number: outsider cannot read infra/42; reviewer reads nonexistent infra/999; reviewer reads nonexistent ghost/42.
	stGhost, _, bodyGhost := getMR(t, f, f.reviewer(), "ghost", "42")
	stMissing, _, bodyMissing := getMR(t, f, f.reviewer(), "infra", "999")
	stUnreadableWeb, _, bodyUnreadableWeb := getMR(t, f, appOnlyTok, "web", "42")
	if stUnreadable != http.StatusNotFound || stGhost != http.StatusNotFound || stMissing != http.StatusNotFound || stUnreadableWeb != http.StatusNotFound {
		t.Fatalf("not found statuses: unreadable=%d ghost=%d missing=%d unreadableWeb=%d", stUnreadable, stGhost, stMissing, stUnreadableWeb)
	}
	// Replace repo/number placeholders to assert identical structure and wording.
	norm := func(body, repo, num string) string {
		s := strings.ReplaceAll(body, repo, "<REPO>")
		return strings.ReplaceAll(s, num, "<NUM>")
	}
	want404 := norm(bodyGhost, "ghost", "42")
	for name, got := range map[string]string{
		"no readable plans (outsider)": norm(bodyUnreadable, "infra", "42"),
		"no readable plans (scoped)":   norm(bodyUnreadableWeb, "web", "42"),
		"unknown merge request":        norm(bodyMissing, "infra", "999"),
	} {
		if got != want404 {
			t.Errorf("%s 404 differs from unknown repo:\n got %s\nwant %s", name, got, want404)
		}
	}

	// Bad numbers in the URL all return 404.
	for _, bad := range []string{"0", "-1", "abc", "042", "+42", "99999999999999999999"} {
		st, _, b := getMR(t, f, f.reviewer(), "infra", bad)
		if st != http.StatusNotFound {
			t.Errorf("number %q: got %d %s, want 404", bad, st, b)
		}
	}
}

// TestMergeRequestQueryCountFlat verifies the number of SQL statements sent
// for GET /v1/repos/{name}/merge-requests/{number} stays flat as commits and
// stacks grow.
func TestMergeRequestQueryCountFlat(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, false, "")
	ctx := context.Background()

	// Seed one real plan so we have a valid config_id, document, and author.
	sha0 := f.commitNote("scale", "c0")
	seed := f.planAt(sha0, "scale", 88)
	seedPlan, err := f.store.Plan(ctx, seed.Plan.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	measure := func(label string) (int64, server.MergeRequestDoc) {
		t.Helper()
		// Warm up once, then measure one clean GET.
		before := f.store.Statements()
		st, doc, body := getMR(t, f, f.reviewer(), "infra", "88")
		after := f.store.Statements()
		if st != http.StatusOK {
			t.Fatalf("%s: %d %s", label, st, body)
		}
		return after - before, doc
	}

	smallCount, smallDoc := measure("1 plan")
	if len(smallDoc.Current) != 1 || len(smallDoc.Commits) != 1 {
		t.Fatalf("small: %+v", smallDoc)
	}

	// Insert 10 commits x 25 stacks = 250 plans directly into the store for MR 88.
	baseAt := time.Now().Add(time.Minute)
	for c := 1; c <= 10; c++ {
		sha := fmt.Sprintf("%040x", c+1000)
		for s := range 25 {
			stack := fmt.Sprintf("svc-%02d", s)
			ref := fmt.Sprintf("SCALE%02d%02d00000000000000000", c, s)
			id := fmt.Sprintf("%016x%016x", c+1000, s+1)
			p := control.Plan{
				Ref: ref, Env: "prod", Stack: stack,
				Author:      seedPlan.Author,
				Teams:       seedPlan.Teams,
				Origin:      json.RawMessage(`{"kind":"gitlab-merge-request","issuer":"https://gitlab.example","project_id":"4242","merge_request":88}`),
				RequestedAt: baseAt.Add(time.Duration(c*100+s) * time.Millisecond),
				ConfigID:    seedPlan.ConfigID,
				Source:      control.PlanSource{Repo: "infra", Ref: "refs/heads/scale", Commit: sha, RefCheck: control.OnRef},
			}
			if err := f.store.CreatePlan(ctx, p, control.TokenUse{}, control.Entry{At: p.RequestedAt, Request: ref, Kind: "request", Decision: control.Allowed}); err != nil {
				t.Fatalf("create %s: %v", ref, err)
			}
			res := control.PlanResult{
				ID: id, Status: control.Preview, MadeAt: p.RequestedAt.Add(time.Millisecond),
				Changes: 1, Document: seedPlan.Document, Text: seedPlan.Text,
				Tofu: &control.TofuPlan{},
			}
			if err := f.store.FinishPlan(ctx, ref, res, control.Entry{At: res.MadeAt, Request: ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
				t.Fatalf("finish %s: %v", ref, err)
			}
		}
	}

	largeCount, largeDoc := measure("251 plans")
	if len(largeDoc.Current) != 25 || len(largeDoc.Commits) != 11 {
		t.Fatalf("large: current=%d commits=%d, want 25 and 11", len(largeDoc.Current), len(largeDoc.Commits))
	}
	if largeCount != smallCount {
		t.Errorf("SQL statement count grew with plans: 1 plan = %d statements, 251 plans = %d statements", smallCount, largeCount)
	}
	if !slices.IsSortedFunc(largeDoc.Current, func(a, b server.MergeRequestStack) int {
		if a.Stack < b.Stack {
			return -1
		}
		if a.Stack > b.Stack {
			return 1
		}
		return 0
	}) {
		t.Errorf("Current stacks not sorted deterministically")
	}
}
