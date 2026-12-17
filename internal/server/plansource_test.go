package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// A person's plan may ask for the default branch's newest commit in
// place of a ref and a commit. writ serve reads the branch's head from
// the forge then, so it plans a commit pushed since its last poll, finds
// the repository by the stack when the request names none, and checks
// the commit as it checks one a request names. A CI job plans its own
// commit and may not ask for it.
func TestPlanDefaultBranch(t *testing.T) {
	t.Parallel()
	f := planFixture(t, withMainJobs(t))
	f.addInfra()
	// Pushed after the repository was read, which no poll has seen.
	head := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"pet9\" {}\n"))
	sess := &server.Session{ID: "S1", Display: "carol", Person: "gitlab/user/3003", Issuer: "sso", Subject: "3003", Teams: []string{"infra_mr"}, EndsAt: time.Now().Add(time.Hour)}
	post := func(edit func(map[string]any)) (int, []byte) {
		body, _ := io.ReadAll(planRequest(edit))
		return f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, "/v1/plans", body)
	}
	for _, source := range []map[string]any{{"default_branch": true}, {"repo": "infra", "default_branch": true}} {
		status, out := post(func(m map[string]any) { m["source"] = source; delete(m, "hints") })
		var started server.RemotePlan
		if err := json.Unmarshal(out, &started); status != http.StatusAccepted || err != nil || started.Plan == nil {
			t.Fatalf("a plan of %v: %d %s", source, status, out)
		}
		p := f.waitPlan(f.token(nil), started.Plan.Ref)
		if want := (server.PlanSourceInfo{Kind: "commit", Repo: "infra", Ref: "refs/heads/main", Commit: head, RefCheck: "on-ref"}); p.Plan.Source != want {
			t.Errorf("a plan of %v is of %+v, want %+v", source, p.Plan.Source, want)
		}
		if p.Plan.StartedBy != server.StartedByPerson || p.Plan.Author.Display != "carol" {
			t.Errorf("a plan of %v was started by %s as %q", source, p.Plan.StartedBy, p.Plan.Author.Display)
		}
	}
	for _, tc := range []struct {
		name   string
		edit   func(m map[string]any)
		status int
		want   string
	}{
		{"with a commit", func(m map[string]any) { m["source"] = map[string]any{"default_branch": true, "commit": head} }, 400, "takes no source.ref and no source.commit"},
		{"with a ref", func(m map[string]any) { m["source"] = map[string]any{"default_branch": true, "ref": "refs/heads/main"} }, 400, "takes no source.ref and no source.commit"},
		{"of a repository writ serve lacks", func(m map[string]any) { m["source"] = map[string]any{"default_branch": true, "repo": "payments"} }, 404, "no repository payments"},
		{"of a stack no repository holds", func(m map[string]any) {
			m["source"], m["stacks"] = map[string]any{"default_branch": true}, []string{"cellar"}
		}, 404, "no repository of this control plane holds cellar as an OpenTofu stack at the head of its default branch; name the repository"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, out := post(tc.edit)
			if status != tc.status || !strings.Contains(string(out), tc.want) {
				t.Errorf("got %d %s, want %d with %q", status, out, tc.status, tc.want)
			}
		})
	}
	if r := f.do("POST", "/v1/plans", f.token(map[string]any{"sha": head}), commitPlan(map[string]any{"default_branch": true})); r.status != http.StatusBadRequest || !strings.Contains(string(r.body), "a CI job plans its own commit") {
		t.Errorf("a CI job asking for the default branch: %d %s", r.status, r.body)
	}
}
