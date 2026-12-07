package server_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/tofu"
)

// A stack that a stack_roles block of its env matches gets the block's
// roles, not the env's, in every run that assumes one: its plans, drift
// checks, refreshes of its index, and adoptions of its state on S3
// assume the block's plan role,
// and its applies the block's apply role. With aws.session_tags on, each
// session is tagged with the stack, the env, and the run's kind, and an
// apply's with its plan.
func TestStackRolesReachEveryRun(t *testing.T) {
	const (
		appPlan  = "arn:aws:iam::333333333333:role/writ-app-plan"
		appApply = "arn:aws:iam::333333333333:role/writ-app-apply"
	)
	runner := &fakeTofu{
		plan: func() (tofu.Plan, error) {
			return tofu.Plan{File: savedPlan(t, "L", 5), JSON: []byte(adoptPlanJSON)}, nil
		},
		pull: func() (tofu.State, error) {
			return tofu.State{Serial: tofu.Serial{Lineage: "L", Serial: 5}, Unmasked: []byte(adoptStateJSON)}, nil
		},
		applyS3: func() (tofu.Applied, error) {
			return tofu.Applied{Plan: []byte(adoptPlanJSON), State: tofu.State{Serial: tofu.Serial{Lineage: "L", Serial: 6}, Unmasked: []byte(adoptStateJSON)}}, nil
		},
	}
	f, st := tofuS3FixtureSTS(t, runner, adoptPeople(t), func(text string) string {
		text = strings.Replace(text, "  s3_endpoints = [", "  stack_roles {\n    stacks = [\"web\", \"a*\"]\n    plan_role = \""+appPlan+"\"\n    apply_role = \""+appApply+"\"\n  }\n  s3_endpoints = [", 1)
		return strings.Replace(text, "aws {\n", "aws {\n  session_tags = true\n", 1)
	})
	f.gitlab.Commit(4242, "main", tofuS3Files())
	f.srv.Poll()

	// A plan of the state the bucket held, which writ serve never wrote,
	// fails, and an adoption of it lets the next plan read it.
	if p, _ := f.planCommit(tofuS3Files(), "main"); p.Plan.Status != "failed" {
		t.Fatalf("a plan before the adoption: %+v\n%s", p.Plan, p.Text)
	}
	if r := adopt(f, "", []string{"stewards"}, map[string]any{"version": nil, "serial": 5}); r.status != http.StatusOK {
		t.Fatalf("the adoption: %d %s", r.status, r.body)
	}
	p, _ := f.planCommit(tofuS3Files(), "main")
	if p.Plan.Status != "pending" {
		t.Fatalf("a plan after the adoption: %+v\n%s", p.Plan, p.Text)
	}
	if r := f.do("POST", "/v1/plans/"+p.Plan.ID+"/approvals", bob(f), nil); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.body)
	}
	run := f.tofuRun(f.reviewer(), map[string]any{"plan": p.Plan.ID})
	if run.Run.Status != "applied" {
		t.Fatalf("the apply: %+v\n%s", run.Run, run.Text)
	}
	if run.Run.RoleSession == "" {
		t.Fatalf("the run names no role session: %+v", run.Run)
	}
	f.srv.RefreshIndexes()
	f.srv.LookForDrift(time.Hour)

	kinds := map[string]int{}
	for _, r := range st.Requests() {
		if r.Action != "AssumeRole" {
			continue
		}
		role, name := r.Form.Get("RoleArn"), r.Form.Get("RoleSessionName")
		tag := func(k string) string {
			for n := 1; r.Form.Has("Tags.member." + strconv.Itoa(n) + ".Key"); n++ {
				if r.Form.Get("Tags.member."+strconv.Itoa(n)+".Key") == k {
					return r.Form.Get("Tags.member." + strconv.Itoa(n) + ".Value")
				}
			}
			return ""
		}
		kind := tag("writ:run-kind")
		kinds[kind]++
		if tag("writ:stack") != "app" || tag("writ:env") != "prod" || r.Form.Has("TransitiveTagKeys.member.1") {
			t.Errorf("session %s of %s has tags %v, want writ:stack app, writ:env prod, none transitive", name, role, r.Form)
		}
		wantRole, wantPlan := appPlan, ""
		if kind == "apply" {
			wantRole, wantPlan = appApply, p.Plan.ID
		}
		if role != wantRole || tag("writ:plan") != wantPlan {
			t.Errorf("the %s session %s assumed %s with writ:plan %q, want %s with %q", kind, name, role, tag("writ:plan"), wantRole, wantPlan)
		}
		if kind == "apply" && name != run.Run.RoleSession {
			t.Errorf("the apply's session is %s, and its run names %s", name, run.Run.RoleSession)
		}
	}
	for _, k := range []string{"plan", "apply", "drift", "adopt", "index"} {
		if kinds[k] == 0 {
			t.Errorf("no %s session among %v", k, kinds)
		}
	}
	if len(kinds) != 5 {
		t.Errorf("sessions of kinds %v, want plan, apply, drift, adopt, and index alone", kinds)
	}
}
