package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/server"
)

func rejectBody(reason string) *bytes.Reader {
	b, _ := json.Marshal(server.RejectRequest{Reason: reason})
	return bytes.NewReader(b)
}

// POST /v1/plans/{id}/reject: a person who may approve the plan, or its
// author, ends it with a reason. The answer is the plan, rejected, with
// who and why; a rejected notification goes out; and after it no
// approval, apply, or second rejection passes.
func TestRejectRoute(t *testing.T) {
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		sink := newHookSink(t)
		notifyHCL := fmt.Sprintf(`
notify "rejects" {
  kind     = "webhook"
  url_file = %q
  events   = ["rejected"]
}
`, writeSecretFile(t, "url", sink.srv.URL+"\n")) + peopleUI(t)
		f := tofuFixtureOn(t, e, &fakeTofu{}, `provider_uids = "61000-61063"`+"\n"+notifyHCL, withApprovals(t, withReviewers))
		f.gitlab.Commit(4242, "main", tofuFiles())
		if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
			t.Fatalf("add repo: %d %s", r.status, r.body)
		}
		p, _ := f.planCommit(tofuFiles(), "main")
		id := p.Plan.ID
		if p.Plan.Status != "pending" {
			t.Fatalf("the plan is %s", p.Plan.Status)
		}
		const why = "the subnet overlaps the VPN range"
		reject := func(tok, reason string) response {
			return f.do("POST", "/v1/plans/"+id+"/reject", tok, rejectBody(reason))
		}

		for _, c := range []struct {
			name   string
			tok    string
			reason string
			status int
			says   string
		}{
			{"a reason too short", bob(f), "no", http.StatusBadRequest, "a rejection's reason needs 10 to 500 characters"},
			{"a reason too long", bob(f), strings.Repeat("x", 501), http.StatusBadRequest, "a rejection's reason needs 10 to 500 characters"},
			{"neither author nor approver", f.token(map[string]any{"user_id": "3003", "user_login": "carol"}), why, http.StatusForbidden, "only its author or a person who may approve it may"},
			{"another pipeline's job", bob(f, map[string]any{"pipeline_id": "777"}), why, http.StatusForbidden, "its own pipeline"},
		} {
			t.Run(c.name, func(t *testing.T) {
				if r := reject(c.tok, c.reason); r.status != c.status || !strings.Contains(string(r.body), c.says) {
					t.Fatalf("%d %s, want %d with %q", r.status, r.body, c.status, c.says)
				}
			})
		}
		sink.quiet()

		r := reject(bob(f), why)
		if r.status != http.StatusOK {
			t.Fatalf("bob's rejection: %d %s", r.status, r.body)
		}
		var doc server.RemotePlan
		if err := json.Unmarshal(r.body, &doc); err != nil || doc.Format != server.FormatRemotePlan || doc.Plan == nil {
			t.Fatalf("the answer: %v %s", err, r.body)
		}
		if rj := doc.Plan.Rejection; doc.Plan.Status != "rejected" || rj == nil || rj.Reason != why || rj.Person == "" {
			t.Fatalf("the plan after the rejection: %s", r.body)
		}
		got := sink.waitFor(notify.EventRejected)
		if ev := got.event; ev.Plan != id || ev.Env != "prod" || ev.Stack != "app" || ev.Status != "rejected" || ev.StartedBy.Person != doc.Plan.Rejection.Person ||
			!strings.HasPrefix(ev.Summary, "plan rejected") || strings.Contains(ev.Summary, why) || ev.Reason != why || ev.URL != f.cfg.URL+"/ui/plans/"+id {
			t.Errorf("the rejected notification: %s", got.raw)
		}
		if g := f.waitPlan(f.token(nil), id); g.Plan.Status != "rejected" || g.Plan.Rejection == nil || g.Plan.Rejection.Reason != why {
			t.Fatalf("GET of the plan: %+v", g.Plan)
		}
		if r := f.do("GET", "/v1/plans?env=prod&status=rejected", f.token(nil), nil); r.status != http.StatusOK || !strings.Contains(string(r.body), id) {
			t.Fatalf("list of rejected plans: %d %s", r.status, r.body)
		}

		want := "was rejected by " + doc.Plan.Rejection.Display + ": " + why + ": plan again"
		if r := f.do("POST", "/v1/plans/"+id+"/approvals", bob(f), nil); r.status != http.StatusConflict || !strings.Contains(string(r.body), want) {
			t.Errorf("approve after reject: %d %s", r.status, r.body)
		}
		if r := f.do("POST", "/v1/runs", f.reviewer(), runRequest(map[string]any{"plan": id})); r.status != http.StatusConflict || !strings.Contains(string(r.body), "Rejected by "+doc.Plan.Rejection.Display+": "+why) {
			t.Errorf("apply after reject: %d %s", r.status, r.body)
		}
		if r := reject(bob(f), why); r.status != http.StatusConflict || !strings.Contains(string(r.body), want) {
			t.Errorf("reject twice: %d %s", r.status, r.body)
		}

		// The author rejects her own plan, with no approve grant.
		files := tofuFiles()
		files["infra/app/extra.tf"] = forgetest.File{Content: "# a second commit\n"}
		p2, _ := f.planCommit(files, "main")
		if r := f.do("POST", "/v1/plans/"+p2.Plan.ID+"/reject", f.token(nil), rejectBody("I pushed the wrong branch")); r.status != http.StatusOK || !strings.Contains(string(r.body), `"status":"rejected"`) {
			t.Fatalf("the author's rejection: %d %s", r.status, r.body)
		}
	})
}
