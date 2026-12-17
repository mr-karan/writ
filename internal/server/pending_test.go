package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
)

// The plans that wait for an apply are the default branch's: GET
// /v1/overview and GET /v1/plans?pending=true list the same plans, one a
// stack@env, each that the caller may read, and never a preview.
func TestPendingApplies(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		preview, _ := f.planCommit(tofuFiles(), "feat")
		waiting, _ := f.planCommit(tofuFiles(), "main")
		if preview.Plan.Status != server.PlanPreview || waiting.Plan.Status != server.PlanReady {
			t.Fatalf("plans %s and %s, want a preview and a ready plan", preview.Plan.Status, waiting.Plan.Status)
		}
		ids := func(plans []server.PlanInfo) []string {
			var out []string
			for _, p := range plans {
				out = append(out, p.ID)
			}
			return out
		}
		for _, c := range []struct {
			name, tok, query string
			want             []string
		}{
			{"reader of every stack", f.token(nil), "", []string{waiting.Plan.ID}},
			{"reader of prod", f.token(nil), "&env=prod", []string{waiting.Plan.ID}},
			{"reader of app", f.token(nil), "&env=prod&stack=app", []string{waiting.Plan.ID}},
			{"reader of another stack", f.token(nil), "&env=prod&stack=web", nil},
			{"reader of web", f.token(map[string]any{"project_id": "4343"}), "", nil},
		} {
			t.Run(c.name, func(t *testing.T) {
				r := f.do("GET", "/v1/plans?pending=true"+c.query, c.tok, nil)
				var doc server.RemotePlans
				if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || doc.Next != "" {
					t.Fatalf("GET /v1/plans?pending=true%s: %d %s", c.query, r.status, r.body)
				}
				if got := ids(doc.Plans); !slices.Equal(got, c.want) {
					t.Errorf("pending %q, want %q", got, c.want)
				}
				if c.query != "" {
					return
				}
				r = f.do("GET", "/v1/overview", c.tok, nil)
				var ov server.OverviewDoc
				if r.status != http.StatusOK || json.Unmarshal(r.body, &ov) != nil {
					t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
				}
				if got := ids(ov.Pending); !slices.Equal(got, c.want) {
					t.Errorf("the overview's pending %q, want %q", got, c.want)
				}
			})
		}
		for _, q := range []string{"pending=yes", "pending=true&status=ready", "pending=true&limit=5", "pending=true&cursor=x"} {
			if r := f.do("GET", "/v1/plans?"+q, f.token(nil), nil); r.status != http.StatusBadRequest || r.class() != "usage" {
				t.Errorf("GET /v1/plans?%s: %d %s", q, r.status, r.body)
			}
		}

		// Once applied, the stack waits for nothing.
		if run := f.tofuRun(f.reviewer(), map[string]any{"plan": waiting.Plan.ID}); run.Run.Status != server.RunApplied {
			t.Fatalf("run %+v", run.Run)
		}
		r := f.do("GET", "/v1/plans?pending=true", f.token(nil), nil)
		if r.status != http.StatusOK || strings.Contains(string(r.body), waiting.Plan.ID) {
			t.Errorf("pending after the apply: %d %s", r.status, r.body)
		}
	})
}

// TestPendingYoursAndMergeAuthor checks every way a plan counts as yours
// through GET /v1/plans?pending=true, GET /v1/overview, and GET /v1/plans/{id}:
// started by you, MR opened by you, MR merged by you, someone else's plan
// (including a matching display name with a different person id), an old row
// with no stored author, and two forges whose users share numeric id 1001.
func TestPendingYoursAndMergeAuthor(t *testing.T) {
	t.Parallel()
	ghe := oidctest.New(t)
	gheIssuer := ghe.ServeAt("/_services/token")
	gh := forgetest.GitHubHandler(githubToken)
	gh.URL = ghe.URL
	ghe.Mount("/api/v3/", gh)
	gh.AddProject(777001, "acme/web", "main")
	gh.Commit(777001, "main", infraFiles())

	dir := t.TempDir()
	gheCA, ghTok := filepath.Join(dir, "ghe.pem"), filepath.Join(dir, "gh_read")
	if err := os.WriteFile(gheCA, ghe.CAPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ghTok, []byte(githubToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	f := tofuFixtureOn(t, controltest.SQLite, &fakeTofu{plan: createOnly}, `provider_uids = "61000-61063"`+"\n", withForge(t, fmt.Sprintf(`
poll_every = "1h"

issuer "ghe" {
  kind     = "github-actions"
  identity = "ghe"
  url      = %q
  ca_file  = %q
}

forge "ghe" {
  kind            = "github"
  url             = %q
  read_token_file = %q
  ca_file         = %q
}

grant {
  teams  = ["reviewers"]
  stacks = ["*"]
  envs   = ["*"]
  can    = ["read"]
}
`, gheIssuer, gheCA, ghe.URL, ghTok, gheCA)))

	ctx := context.Background()
	f.gitlab.Commit(4242, "main", infraFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add infra repo: %d %s", r.status, r.body)
	}
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(func(m map[string]any) {
		m["name"], m["forge"], m["project"], m["prefix"] = "web", "ghe", "acme/web", "web/"
	})); r.status != http.StatusCreated {
		t.Fatalf("add web repo: %d %s", r.status, r.body)
	}
	cfgID, err := f.store.RecordConfig(ctx, "{}", "", "test", &f.cfg.Policy, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	entry := control.Entry{At: now, Kind: "plan-started", Decision: control.Allowed}

	seed := func(idx int, repo, stack string, author control.Principal, merge control.PlanMerge) string {
		t.Helper()
		ref := fmt.Sprintf("REFPEND%019d", idx)
		id := fmt.Sprintf("%032x", idx)
		if len(author.Detail) == 0 {
			b, _ := json.Marshal(server.Principal{Kind: control.StartedByWrit, Person: author.Person, Display: author.Display})
			author.Detail = b
		}
		p := control.Plan{
			Ref: ref, Env: "prod", Stack: stack, RequestedAt: now.Add(time.Duration(idx) * time.Second), ConfigID: cfgID,
			Author: author,
			Source: control.PlanSource{Repo: repo, Ref: "refs/heads/main", Commit: strings.Repeat(fmt.Sprintf("%x", idx), 40)[:40], RefCheck: control.OnRef},
			Merge:  merge,
		}
		if err := f.store.CreatePlan(ctx, p, control.TokenUse{}, entry); err != nil {
			t.Fatal(err)
		}
		res := control.PlanResult{
			ID: id, Status: control.Ready, MadeAt: p.RequestedAt, ExpiresAt: now.Add(time.Hour),
			Changes: 1, Risks: []string{"update"}, Saved: []byte("saved"), Tofu: &control.TofuPlan{}, Merge: merge,
		}
		if err := f.store.FinishPlan(ctx, ref, res, entry); err != nil {
			t.Fatal(err)
		}
		return id
	}

	aliceDetail, _ := json.Marshal(server.Principal{Kind: "person", Issuer: "gitlab", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice"})
	writAuthor := control.Principal{Person: control.DefaultPlanPerson, Display: "Writ"}

	startedID := seed(1, "infra", "started", control.Principal{Issuer: "gitlab", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice", Detail: aliceDetail}, control.PlanMerge{})
	openedMergedID := seed(2, "infra", "opened-merged", writAuthor, control.PlanMerge{
		Number: 42, Title: "Update network", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/42",
		Display: "Carol", UserID: "2002", AuthorDisplay: "Alice", AuthorUserID: "1001", ForgeURL: f.gitlab.URL,
	})
	otherID := seed(3, "infra", "other", writAuthor, control.PlanMerge{
		Number: 43, Title: "Other change", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/43",
		Display: "Dave", UserID: "4004", AuthorDisplay: "Bob", AuthorUserID: "3003", ForgeURL: f.gitlab.URL,
	})
	oldRowID := seed(4, "infra", "old-row", writAuthor, control.PlanMerge{})
	raw := controltest.Raw(t, f.loc)
	oldJSON := fmt.Sprintf(`{"number":7,"title":"Old MR","url":"%s/acme/infra/-/merge_requests/7","display":"Carol","user_id":"2002","forge_url":"%s"}`, f.gitlab.URL, f.gitlab.URL)
	if _, err := raw.ExecContext(ctx, "UPDATE plans SET merge_info = ? WHERE id = ?", oldJSON, oldRowID); err != nil {
		t.Fatal(err)
	}
	ghSameID := seed(5, "web", "gh-stack", writAuthor, control.PlanMerge{
		Number: 9, Title: "GitHub PR", URL: ghe.URL + "/acme/web/pull/9",
		Display: "gh-alice", UserID: "1001", AuthorDisplay: "gh-alice", AuthorUserID: "1001", ForgeURL: ghe.URL,
	})

	callAs := func(person, display, path string) (int, []byte) {
		t.Helper()
		sess := &server.Session{ID: "sess-" + person, Display: display, Person: person, Issuer: "gitlab", Subject: "s", Teams: []string{"reviewers"}, EndsAt: now.Add(time.Hour)}
		return f.srv.Call(httptest.NewRequest("GET", "/", nil), sess, path)
	}

	yoursSet := func(plans []server.PlanInfo) []string {
		var out []string
		for _, p := range plans {
			if p.Yours {
				out = append(out, p.Stacks[0].Stack)
			}
		}
		slices.Sort(out)
		return out
	}

	for _, tc := range []struct {
		name, person, display string
		want                  []string
	}{
		{"gitlab Alice (started + opened)", "gitlab/user/1001", "Alice", []string{"opened-merged", "started"}},
		{"gitlab Carol (merged + old row merger)", "gitlab/user/2002", "Carol", []string{"old-row", "opened-merged"}},
		{"gitlab Bob (opened other)", "gitlab/user/3003", "Bob", []string{"other"}},
		{"imposter with display Alice but other id", "gitlab/user/9999", "Alice", nil},
		{"github user 1001 matches only github forge", "ghe/user/1001", "gh-alice", []string{"gh-stack"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := callAs(tc.person, tc.display, "/v1/plans?pending=true")
			var pending server.RemotePlans
			if status != http.StatusOK || json.Unmarshal(body, &pending) != nil {
				t.Fatalf("GET /v1/plans?pending=true: %d %s", status, body)
			}
			if got := yoursSet(pending.Plans); !slices.Equal(got, tc.want) {
				t.Errorf("/v1/plans?pending=true yours = %q, want %q", got, tc.want)
			}

			status, ovBody := callAs(tc.person, tc.display, "/v1/overview")
			var ov server.OverviewDoc
			if status != http.StatusOK || json.Unmarshal(ovBody, &ov) != nil {
				t.Fatalf("GET /v1/overview: %d %s", status, ovBody)
			}
			if got := yoursSet(ov.Pending); !slices.Equal(got, tc.want) {
				t.Errorf("/v1/overview pending yours = %q, want %q", got, tc.want)
			}

			// Verify single-plan endpoint agrees for each plan.
			for stack, id := range map[string]string{
				"started": startedID, "opened-merged": openedMergedID, "other": otherID, "old-row": oldRowID, "gh-stack": ghSameID,
			} {
				st, pb := callAs(tc.person, tc.display, "/v1/plans/"+id)
				var doc server.RemotePlan
				if st != http.StatusOK || json.Unmarshal(pb, &doc) != nil || doc.Plan == nil {
					t.Fatalf("GET /v1/plans/%s: %d %s", id, st, pb)
				}
				wantYours := slices.Contains(tc.want, stack)
				if doc.Plan.Yours != wantYours {
					t.Errorf("GET /v1/plans/%s (%s) yours = %v, want %v", id, stack, doc.Plan.Yours, wantYours)
				}
			}
		})
	}

	// Verify API merge fields: author_display present on new row, omitted on old
	// row, and no forge user ids leak into PlanMergeInfo JSON.
	status, body := callAs("gitlab/user/1001", "Alice", "/v1/plans?pending=true")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/plans?pending=true: %d %s", status, body)
	}
	var rawDoc struct {
		Plans []struct {
			ID    string         `json:"id"`
			Merge map[string]any `json:"merge"`
		} `json:"plans"`
	}
	if err := json.Unmarshal(body, &rawDoc); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, p := range rawDoc.Plans {
		byID[p.ID] = p.Merge
	}
	if got := byID[openedMergedID]; got["author_display"] != "Alice" || got["display"] != "Carol" {
		t.Errorf("new row merge JSON = %v, want author_display=Alice and display=Carol", got)
	}
	if got := byID[oldRowID]; got["display"] != "Carol" || got["author_display"] != nil {
		t.Errorf("old row merge JSON = %v, want display=Carol and no author_display", got)
	}
	for id, m := range byID {
		for _, forbidden := range []string{"user_id", "author_user_id", "forge_url"} {
			if _, ok := m[forbidden]; ok {
				t.Errorf("plan %s merge JSON leaks %q: %v", id, forbidden, m)
			}
		}
	}
}
