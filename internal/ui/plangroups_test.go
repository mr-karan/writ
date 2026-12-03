package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

func TestWritStartedPlan(t *testing.T) {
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
			p := testPlan("abcdef0123456789abcdef0123456789", "app", server.PlanApproved, "refs/heads/main", 10)
			p.StartedBy, p.Author = "writ", server.Principal{Display: "Writ", Person: "writ-serve"}
			p.Origin = json.RawMessage(tc.origin)
			for _, view := range []struct {
				template string
				data     any
			}{
				{"plan", &page{Session: &server.Session{Person: "viewer"}, Data: newPlanView(&p, "", 1)}},
				{"plan-row", planRow{Plan: &p, Status: p.Status}},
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
func testPlan(id, stack, status, ref string, min int, edit ...func(*server.PlanInfo)) server.PlanInfo {
	p := server.PlanInfo{Ref: "REF" + id, ID: id, Status: status, Env: "prod", Stacks: []server.PlanStack{{Stack: stack, Changes: 1}}, Origin: json.RawMessage(`{}`),
		Author: server.Principal{Kind: "ci-job", Person: "gitlab/user/1001", Display: "gitlab acme/infra #1 (alice)"}, StartedBy: server.StartedByCI,
		RequestedAt: time.Date(2026, 12, 1, 10, min, 0, 0, time.UTC).Format(time.RFC3339), Source: server.PlanSourceInfo{Kind: server.SourceCommit, Repo: "infra", Ref: ref, Commit: strings.Repeat("c", 40)}}
	for _, fn := range edit {
		fn(&p)
	}
	return p
}

func mergeRequest(n int) func(*server.PlanInfo) {
	return func(p *server.PlanInfo) { p.Origin = json.RawMessage(fmt.Sprintf(`{"merge_request":%d}`, n)) }
}

func byPerson(name string) func(*server.PlanInfo) {
	return func(p *server.PlanInfo) {
		p.Author, p.StartedBy = server.Principal{Kind: "person", Person: "sso/" + name, Display: name}, server.StartedByPerson
	}
}

// estatePlans are the plans of four stacks, newest first as writ serve
// lists them. app is the case the page was made for: a merge request's
// plan A2, which replaced A1 of the same merge request, went stale when
// karan planned main from the CLI as B, four minutes later. main's older
// plan M0 was applied, and a second request for B made no plan of its
// own.
func estatePlans() []server.PlanInfo {
	newer := func(id string) func(*server.PlanInfo) { return func(p *server.PlanInfo) { p.NewerPlan = id } }
	return []server.PlanInfo{
		testPlan("", "app", server.PlanSuperseded, "refs/heads/main", 21, func(p *server.PlanInfo) { p.Ref, p.SupersededBy = "REFAGAIN", "B" }),
		testPlan("D1", "db", server.PlanPending, "refs/heads/fix/params", 20),
		testPlan("B", "app", server.PlanApproved, "refs/heads/main", 14, byPerson("karan")),
		testPlan("N1", "network", server.PlanNoChanges, "refs/heads/main", 12),
		testPlan("A2", "app", server.PlanApproved, "refs/heads/add-replica", 10, mergeRequest(42), newer("B")),
		testPlan("C2", "cache", server.PlanSuperseded, "refs/heads/main", 8, func(p *server.PlanInfo) {
			p.SupersededWhy = "run R1 applied to cache@prod after the plan was requested"
		}),
		testPlan("A1", "app", server.PlanApproved, "refs/heads/add-replica", 6, mergeRequest(42), newer("B"), func(p *server.PlanInfo) { p.SupersededBy = "A2" }),
		testPlan("C1", "cache", server.PlanExpired, "", 4, byPerson("meera")),
		testPlan("M0", "app", server.PlanApplied, "refs/heads/main", 2),
		testPlan("", "db", server.PlanSuperseded, "refs/heads/main", 1, func(p *server.PlanInfo) { p.Ref, p.SupersededBy = "REFOLD", "GONE" }),
	}
}

// laneText spells a group's lanes: each source, its newest plan, then its
// older ones, a plan as its id or ref, the status it shows, and what
// replaced it.
func laneText(g planGroup) []string {
	row := func(r planRow) string {
		s := planName(r.Plan) + " " + r.Status
		if w := r.Why; w != nil {
			s += " (" + w.Kind
			if w.By != "" {
				s += " by " + w.By
			}
			if w.Newer != nil {
				s += " of " + w.Newer.Source.key()
			}
			if w.Same {
				s += ", same source"
			}
			s += ")"
		}
		return s
	}
	var out []string
	for _, l := range g.Lanes {
		rows := []string{row(l.Head)}
		for _, o := range l.Older {
			rows = append(rows, row(o))
		}
		out = append(out, l.Source.key()+": "+strings.Join(rows, " > "))
	}
	return out
}

// Plans group by stack@env and then by source, each source's older plans
// under its newest; a stale plan names the plan that replaced it and that
// plan's source; and a stack is judged by its default branch's newest
// plan.
func TestGroupPlans(t *testing.T) {
	plans := estatePlans()
	groups := groupPlans(planRows(plans, map[string]string{"infra": "main"}))
	type want struct {
		stack, verdict, tone, main string
		rank                       int
		lanes                      []string
	}
	wants := []want{
		{"app", needsApply, "wait", "B", 0, []string{
			"default main: B approved > M0 applied",
			"mr !42: A2 stale (replaced by B of default main) > A1 stale (replaced by A2 of mr !42, same source)",
		}},
		// db's default branch has only a request for a plan the page did
		// not read, so none of its plans judges the stack, which ranks by
		// its newest plan, D1.
		{"db", "", "", "", 1, []string{
			"default main: REFOLD superseded (same by GONE)",
			"branch fix/params: D1 pending",
		}},
		{"network", server.PlanNoChanges, "none", "N1", 4, []string{"default main: N1 no-changes"}},
		{"cache", server.PlanSuperseded, "void", "C2", 4, []string{
			"default main: C2 superseded (superseded)",
			"commit : C1 expired (expired)",
		}},
	}
	if len(groups) != len(wants) {
		t.Fatalf("%d groups, want %d", len(groups), len(wants))
	}
	for i, w := range wants {
		g := groups[i]
		main := ""
		if g.Main != nil {
			main = g.Main.Plan.ID
		}
		if g.Stack != w.stack || g.Verdict != w.verdict || g.Tone != w.tone || main != w.main || g.rank() != w.rank {
			t.Errorf("group %d: %s is %q in tone %q by plan %q at rank %d, want %s %q %q %q %d", i, g.Stack, g.Verdict, g.Tone, main, g.rank(), w.stack, w.verdict, w.tone, w.main, w.rank)
		}
		if got := laneText(g); !slices.Equal(got, w.lanes) {
			t.Errorf("the lanes of %s:\n%s\nwant\n%s", g.Stack, strings.Join(got, "\n"), strings.Join(w.lanes, "\n"))
		}
	}
}

// A request that stands for a plan the page read is that plan, and one
// whose plan it did not read keeps its row, so nothing a reader was
// listed goes missing.
func TestPlanRowsFoldRepeatedRequests(t *testing.T) {
	rows := planRows(estatePlans(), map[string]string{"infra": "main"})
	var names []string
	for _, r := range rows {
		names = append(names, planName(r.Plan))
	}
	if want := []string{"D1", "B", "N1", "A2", "C2", "A1", "C1", "M0", "REFOLD"}; !slices.Equal(names, want) {
		t.Errorf("the rows are %q, want %q", names, want)
	}
}

func TestPlanFilter(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)
	rows := planRows(estatePlans(), map[string]string{"infra": "main"})
	for _, tc := range []struct {
		name   string
		filter planFilter
		want   []string
	}{
		{"every plan", planFilter{}, []string{"D1", "B", "N1", "A2", "C2", "A1", "C1", "M0", "REFOLD"}},
		{"a status", planFilter{Status: server.PlanApproved}, []string{"B"}},
		{"stale is a status", planFilter{Status: planStale}, []string{"A2", "A1"}},
		{"the default branch", planFilter{Source: sourceDefault}, []string{"B", "N1", "C2", "M0", "REFOLD"}},
		{"merge requests", planFilter{Source: sourceMR}, []string{"A2", "A1"}},
		{"branches", planFilter{Source: sourceBranch}, []string{"D1"}},
		{"the CLI is whatever a person started", planFilter{Source: sourceCLI}, []string{"B", "C1"}},
		{"an author by person", planFilter{Author: "sso/karan"}, []string{"B"}},
		{"a repository", planFilter{Repo: "other"}, nil},
		{"the last hour", planFilter{Made: "hour"}, []string{"D1", "B", "N1", "A2", "C2", "A1", "C1", "M0", "REFOLD"}},
		{"text of a branch, whatever its case", planFilter{Q: "ADD-Rep"}, []string{"A2", "A1"}},
		{"text of a merge request", planFilter{Q: "!42"}, []string{"A2", "A1"}},
		{"text of a stack", planFilter{Q: "cache"}, []string{"C2", "C1"}},
		{"text of an author", planFilter{Q: "meera"}, []string{"C1"}},
		{"text of a plan's id", planFilter{Q: "n1"}, []string{"N1"}},
		{"every field at once", planFilter{Q: "app", Source: sourceDefault, Status: server.PlanApplied}, []string{"M0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, r := range rows {
				if tc.filter.keep(r, now) {
					got = append(got, planName(r.Plan))
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("the filter keeps %q, want %q", got, tc.want)
			}
		})
	}
	// A window leaves out what was asked for before it.
	late := time.Date(2026, 12, 1, 11, 13, 0, 0, time.UTC)
	var got []string
	for _, r := range rows {
		if (planFilter{Made: "hour"}).keep(r, late) {
			got = append(got, planName(r.Plan))
		}
	}
	if want := []string{"D1", "B"}; !slices.Equal(got, want) {
		t.Errorf("an hour after 10:13 keeps %q, want %q", got, want)
	}
}

// A filter narrows a group's lanes and keeps its verdict: the stack still
// needs its apply while the page lists only the merge request's plans,
// and the newest plan that passes heads its lane.
func TestNarrowKeepsTheVerdict(t *testing.T) {
	groups := groupPlans(planRows(estatePlans(), map[string]string{"infra": "main"}))
	got := narrow(groups, func(r *planRow) bool { return r.Plan.ID == "A1" || r.Plan.ID == "M0" || r.Plan.ID == "N1" })
	if len(got) != 2 || got[0].Stack != "app" || got[1].Stack != "network" {
		t.Fatalf("the narrowed groups: %+v", got)
	}
	app := got[0]
	if app.Verdict != needsApply || app.Main.Plan.ID != "B" || app.Plans() != 2 {
		t.Errorf("app is %q by %s with %d plans, want needs apply by B with 2", app.Verdict, app.Main.Plan.ID, app.Plans())
	}
	if lanes, want := laneText(app), []string{"default main: M0 applied", "mr !42: A1 stale (replaced by A2 of mr !42, same source)"}; !slices.Equal(lanes, want) {
		t.Errorf("app's lanes: %q, want %q", lanes, want)
	}
	if len(groups[0].Lanes[1].Older) != 1 {
		t.Error("narrow changed the groups it read")
	}
}
