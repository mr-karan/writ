package ui

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

func TestWritStartedPlan(t *testing.T) {
	t.Parallel()
	assets, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: assets, now: time.Now}
	tmpl, err := parseTemplates(u)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, origin, want string }{
		{"known merge", `{"merged_request":42}`, `Writ after the merge of <code>!42</code>`},
		{"unknown merge", `{}`, "Writ from the default branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlan("abcdef0123456789abcdef0123456789", "app", server.PlanReady, "refs/heads/main", 10)
			p.StartedBy, p.Author = "writ", server.Principal{Display: "Writ", Person: "writ-serve"}
			p.Origin = json.RawMessage(tc.origin)
			for _, view := range []struct {
				template string
				data     any
			}{
				{"plan", &page{Session: &server.Session{Person: "viewer"}, Data: newPlanView(&p, "", 1)}},
				{"pending", []pendingRow{{Plan: p, Where: "app@prod", Href: "/ui/plans/" + p.ID}}},
			} {
				var b bytes.Buffer
				if err := tmpl.ExecuteTemplate(&b, view.template, view.data); err != nil {
					t.Fatal(err)
				}
				body := b.String()
				if !strings.Contains(body, tc.want) || strings.Contains(body, "from the CLI") || strings.Contains(body, "signed in</dd>") {
					t.Errorf("%s did not show the automatic plan's source:\n%s", view.template, body)
				}
			}
		})
	}
}

func TestSourceOf(t *testing.T) {
	t.Parallel()
	defaults := map[string]string{"infra": "main", "apps": "trunk"}
	for _, tc := range []struct {
		name, repo, ref, origin string
		want                    planSource
	}{
		{"the default branch", "infra", "refs/heads/main", `{"kind":"gitlab-pipeline"}`, planSource{Kind: sourceDefault, Name: "main"}},
		{"another repository's default branch", "apps", "refs/heads/trunk", `{}`, planSource{Kind: sourceDefault, Name: "trunk"}},
		{"main of a repository whose default is another", "apps", "refs/heads/main", `{}`, planSource{Kind: sourceBranch, Name: "main"}},
		{"a branch of a repository not read", "gone", "refs/heads/main", `{}`, planSource{Kind: sourceBranch, Name: "main"}},
		{"a branch", "infra", "refs/heads/fix/params", `{"kind":"session"}`, planSource{Kind: sourceBranch, Name: "fix/params"}},
		{"a merge request the job names", "infra", "refs/heads/add-replica", `{"kind":"gitlab-merge-request","merge_request":42}`, planSource{Kind: sourceMR, Name: "!42", Branch: "add-replica"}},
		{"a merge request of the default branch's name", "infra", "refs/heads/main", `{"merge_request":7}`, planSource{Kind: sourceMR, Name: "!7", Branch: "main"}},
		{"a merge request by its ref", "infra", "refs/merge-requests/9/head", `{}`, planSource{Kind: sourceMR, Name: "!9"}},
		{"a pull request by its ref", "infra", "refs/pull/12/merge", `{"kind":"github-run"}`, planSource{Kind: sourceMR, Name: "#12"}},
		{"a tag", "infra", "refs/tags/v1", `{}`, planSource{Kind: sourceBranch, Name: "refs/tags/v1"}},
		{"a commit alone", "infra", "", `{"kind":"dev"}`, planSource{Kind: sourceCommit}},
		{"an origin that does not parse", "infra", "", `[`, planSource{Kind: sourceCommit}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &server.PlanInfo{Origin: json.RawMessage(tc.origin), Source: server.PlanSourceInfo{Repo: tc.repo, Ref: tc.ref}}
			if got := sourceOf(p, defaults); got != tc.want {
				t.Errorf("sourceOf: %+v, want %+v", got, tc.want)
			}
		})
	}
}

// testPlan is a plan of stack@prod of repository infra, asked for min
// minutes after the first.
func testPlan(id, stack, status, ref string, min int) server.PlanInfo {
	p := server.PlanInfo{Ref: "REF" + id, ID: id, Status: status, Env: "prod", Stacks: []server.PlanStack{{Stack: stack, Changes: 1}}, Origin: json.RawMessage(`{}`),
		Author: server.Principal{Kind: "ci-job", Person: "gitlab/user/1001", Display: "gitlab acme/infra #1 (alice)"}, StartedBy: server.StartedByCI,
		RequestedAt: time.Date(2026, 12, 1, 10, min, 0, 0, time.UTC).Format(time.RFC3339), Source: server.PlanSourceInfo{Kind: server.SourceCommit, Repo: "infra", Ref: ref, Commit: strings.Repeat("c", 40)}}
	return p
}
