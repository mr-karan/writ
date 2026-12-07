package server_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

func TestNotifyConfig(t *testing.T) {
	base := `
url      = "https://writ.example.com"
listen   = "127.0.0.1:8443"
database = "postgres://writ@localhost/writ"
provider_uids = "61000-61063"

tofu {
  binary       = "/usr/bin/tofu"
  plugin_cache = "/var/cache/writ/plugins"
  scratch_dir  = "/var/tmp/writ/runs"
}

drift {
  every = "6h"
}

issuer "gitlab" {
  kind     = "gitlab-ci"
  identity = "gitlab"
  url      = "https://gitlab.example.com"
}

team "eng" {
  issuer = "gitlab"
  match  = { project_id = ["4242"] }
}

env "prod" {
  key = "keys/prod.key"
}

env "staging" {
  key = "keys/staging.key"
}

grant {
  teams  = ["eng"]
  stacks = ["*"]
  envs   = ["*"]
  can    = ["read", "plan"]
}
`

	t.Run("slack and webhook", func(t *testing.T) {
		cfg, diags := server.ParseConfig("/etc/writ/serve", []byte(base+`
notify "ops-slack" {
  kind     = "slack"
  url_file = "secrets/slack_url"
  events   = ["drift", "plan-failed", "apply-failed", "applied", "outside-write", "approval-needed", "rejected", "ready-to-apply"]
  envs     = ["prod"]
  stacks   = ["payments/**"]
}

notify "pager" {
  kind        = "webhook"
  url_file    = "secrets/pager_url"
  secret_file = "secrets/pager_secret"
  events      = ["drift", "apply-failed"]
  drift_mode  = "every-check"
}
`))
		if diags.HasErrors() {
			t.Fatal(diags)
		}
		want := []server.Notifier{
			{Name: "ops-slack", Kind: notify.KindSlack, URLFile: "/etc/writ/secrets/slack_url", Events: notify.Events, Envs: []string{"prod"}, Stacks: []string{"payments/**"}, DriftMode: notify.DriftOnChange},
			{Name: "pager", Kind: notify.KindWebhook, URLFile: "/etc/writ/secrets/pager_url", SecretFile: "/etc/writ/secrets/pager_secret",
				Events: []notify.EventKind{notify.EventDrift, notify.EventApplyFailed}, DriftMode: notify.DriftEveryCheck},
		}
		if !reflect.DeepEqual(cfg.Notifiers, want) {
			t.Errorf("notifiers = %+v\nwant %+v", cfg.Notifiers, want)
		}
	})

	for _, tc := range []struct {
		name, attrs, want string
	}{
		{"name", "label=Ops", "lowercase letters"},
		{"no kind", "-kind", "needs kind"},
		{"kind", `kind = "email"`, "not slack or webhook"},
		{"no url_file", "-url_file", "needs url_file"},
		{"secret_file on slack", `kind = "slack"` + "\n" + `secret_file = "s"`, "secret_file goes with kind webhook"},
		{"no events", "-events", "needs events"},
		{"empty events", `events = []`, "events needs at least one"},
		{"unknown event", `events = ["bogus"]`, `"bogus" is not one of drift, plan-failed`},
		{"event twice", `events = ["drift", "drift"]`, "lists drift twice"},
		{"unknown env", `envs = ["dev"]`, "names env dev, which no env block defines"},
		{"empty envs", `envs = []`, "envs needs at least one env"},
		{"stack glob", `stacks = ["a/**/b/**"]`, `the stack pattern "a/**/b/**" holds ** more than once`},
		{"empty stacks", `stacks = []`, "stacks needs at least one pattern"},
		{"drift_mode", `drift_mode = "always"`, "not on-change or every-check"},
		{"drift_mode without drift", `drift_mode = "every-check"` + "\n" + `events = ["applied"]`, "sets drift_mode, and its events do not list drift"},
		{"approval_mentions on webhook", `events = ["approval-needed"]` + "\n" + `approval_mentions = ["@alice"]`, "approval_mentions needs kind slack"},
		{"approval_mentions without approval-needed", `kind = "slack"` + "\n" + `approval_mentions = ["@alice"]`, "approval_mentions needs kind slack and the approval-needed event"},
		{"approval_mentions broadcast", `kind = "slack"` + "\n" + `events = ["approval-needed"]` + "\n" + `approval_mentions = ["@channel"]`, "approval_mentions entries must be Slack user ids or Mattermost @usernames"},
		{"unknown attribute", `url = "https://hooks.example.com"`, "url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attrs := map[string]string{"kind": `kind = "webhook"`, "url_file": `url_file = "u"`, "events": `events = ["drift"]`}
			label := "ops"
			for _, line := range strings.Split(tc.attrs, "\n") {
				switch {
				case strings.HasPrefix(line, "label="):
					label = strings.TrimPrefix(line, "label=")
				case strings.HasPrefix(line, "-"):
					delete(attrs, line[1:])
				default:
					attrs[strings.Fields(line)[0]] = line
				}
			}
			block := "notify \"" + label + "\" {\n"
			for _, k := range slices.Sorted(maps.Keys(attrs)) {
				block += "  " + attrs[k] + "\n"
			}
			_, diags := server.ParseConfig("/etc/writ/serve", []byte(base+block+"}\n"))
			if !diags.HasErrors() {
				t.Fatalf("%s parsed", block)
			}
			if !strings.Contains(diagText(diags), tc.want) {
				t.Errorf("errors = %v, want %q", diags, tc.want)
			}
		})
	}

	t.Run("drift off", func(t *testing.T) {
		_, diags := server.ParseConfig("/etc/writ/serve", []byte(strings.Replace(base, "every = \"6h\"", "every = \"off\"", 1)+`
notify "ops" {
  kind     = "slack"
  url_file = "u"
  events   = ["drift"]
}
`))
		if diags.HasErrors() || !strings.Contains(diagText(diags), "notify ops subscribes to drift, and this config makes no drift checks") {
			t.Errorf("diags = %v", diags)
		}
	})
}

func TestLoadNotifiers(t *testing.T) {
	cfg := func(url, secret string) *server.Config {
		n := server.Notifier{Name: "ops", Kind: notify.KindWebhook, URLFile: writeSecretFile(t, "url", url), Events: []notify.EventKind{notify.EventApplied}}
		if secret != "-" {
			n.SecretFile = writeSecretFile(t, "secret", secret)
		}
		return &server.Config{Notifiers: []server.Notifier{n}}
	}
	for _, tc := range []struct {
		name, url, secret, want string
	}{
		{"https", "https://hooks.example.com/T000/B000/XXXX\n", "-", ""},
		{"loopback http", "http://127.0.0.1:9/hook", "s3cret\n", ""},
		{"http elsewhere", "http://hooks.example.com/T000/B000/XXXX", "-", "must use https"},
		{"userinfo", "https://user:pass@hooks.example.com/x", "-", "must not contain userinfo"},
		{"empty url", "\n", "-", "webhook url is empty"},
		{"empty secret", "https://hooks.example.com/x", " \n", "secret_file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			targets, err := server.LoadNotifiers(cfg(tc.url, tc.secret))
			switch {
			case tc.want == "" && err != nil:
				t.Fatal(err)
			case tc.want == "":
				if len(targets) != 1 || targets[0].URL != strings.TrimSpace(tc.url) {
					t.Errorf("targets = %+v", targets)
				}
			case err == nil || !strings.Contains(err.Error(), tc.want):
				t.Errorf("err = %v, want %q", err, tc.want)
			default:
				for _, part := range []string{"XXXX", "pass", "/x"} {
					if strings.Contains(err.Error(), part) {
						t.Errorf("the error quotes the URL: %v", err)
					}
				}
			}
		})
	}
	if _, err := server.LoadNotifiers(&server.Config{Notifiers: []server.Notifier{{Name: "ops", URLFile: filepath.Join(t.TempDir(), "missing")}}}); err == nil || !strings.Contains(err.Error(), "notify ops: read url_file") {
		t.Errorf("a missing url_file: %v", err)
	}
}

func diagText(l diag.List) string {
	var b strings.Builder
	for _, d := range l {
		b.WriteString(d.Message + "\n")
	}
	return b.String()
}

type receivedHook struct {
	headers http.Header
	raw     []byte
	event   notify.Event
}

// slackTitles is the event kind of each Slack attachment's title.
var slackTitles = map[string]notify.EventKind{
	"State written outside Writ": notify.EventOutsideWrite,
	"Drift found":                notify.EventDrift,
	"Drift cleared":              notify.EventDrift,
	"Drift check failed":         notify.EventDrift,
	"Plan waiting for approval":  notify.EventApprovalNeeded,
	"Plan ready to apply":        notify.EventReadyToApply,
	"Plan rejected":              notify.EventRejected,
	"Apply succeeded":            notify.EventApplied,
	"Apply failed":               notify.EventApplyFailed,
	"Plan failed":                notify.EventPlanFailed,
	"Plan refused":               notify.EventPlanFailed,
	"Test message":               notify.EventTest,
}

// hookSink is a receiver of notifications that answers status, 200 when 0.
type hookSink struct {
	t      *testing.T
	srv    *httptest.Server
	status atomic.Int32
	mu     sync.Mutex
	got    []receivedHook
	ch     chan receivedHook
}

func newHookSink(t *testing.T) *hookSink {
	t.Helper()
	hs := &hookSink{t: t, ch: make(chan receivedHook, 256)}
	hs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var ev notify.Event
		_ = json.Unmarshal(raw, &ev)
		var slack struct {
			Attachments []struct{ Title string }
		}
		if json.Unmarshal(raw, &slack) == nil && len(slack.Attachments) == 1 {
			ev.Event = slackTitles[slack.Attachments[0].Title]
		}
		h := receivedHook{headers: r.Header.Clone(), raw: raw, event: ev}
		hs.mu.Lock()
		hs.got = append(hs.got, h)
		hs.mu.Unlock()
		hs.ch <- h
		if code := hs.status.Load(); code != 0 {
			w.WriteHeader(int(code))
		}
	}))
	t.Cleanup(hs.srv.Close)
	return hs
}

// next waits for the next delivery.
func (h *hookSink) next() receivedHook {
	h.t.Helper()
	return h.nextWithin(10 * time.Second)
}

func (h *hookSink) nextWithin(wait time.Duration) receivedHook {
	h.t.Helper()
	select {
	case rec := <-h.ch:
		return rec
	case <-time.After(wait):
		h.t.Fatalf("no notification came in %s", wait)
		return receivedHook{}
	}
}

// waitFor waits for the next delivery and requires it to be of kind.
func (h *hookSink) waitFor(kind notify.EventKind) receivedHook {
	h.t.Helper()
	rec := h.next()
	if rec.event.Event != kind {
		h.t.Fatalf("got a %s notification, want %s: %s", rec.event.Event, kind, rec.raw)
	}
	return rec
}

// quiet requires no delivery for a moment.
func (h *hookSink) quiet() {
	h.t.Helper()
	select {
	case rec := <-h.ch:
		h.t.Fatalf("an unexpected notification: %s", rec.raw)
	case <-time.After(200 * time.Millisecond):
	}
}

func (h *hookSink) all() []receivedHook {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

func writeSecretFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// peopleUI is a people issuer, which turns the control UI on, so each
// notification links its page.
func peopleUI(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf(`
issuer "sso" {
  kind = "people"
  identity = "sso"
  url = %q
  client_id = "writ"
  client_secret_file = "synthetic-secret"
}
`, oidctest.New(t).URL)
}

// withReviewers adds the grant by which bob approves and applies app in
// prod.
func withReviewers(text string) string {
	return text + `grant {
  teams = ["reviewers"]
  stacks = ["app"]
  envs = ["prod"]
  can = ["read", "apply"]
  risks = ["create", "update", "replace", "delete", "data-loss"]
}
`
}

// TestNotifyEvents drives each event through its real code path, a plan,
// an apply, a drift check, and a read of a state on S3, and holds each to
// one delivery to each notifier that matches, a signature that verifies, a
// link to its page, and no secret.
func TestNotifyEvents(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		secret := "notify-hmac-secret-9876"
		webhook, slack, every, other := newHookSink(t), newHookSink(t), newHookSink(t), newHookSink(t)
		webhookURL := webhook.srv.URL + "/hooks/WEBHOOK_SECRET_PATH"
		urlFile := func(name, u string) string { return writeSecretFile(t, name, u+"\n") }
		notifyHCL := fmt.Sprintf(`
notify "ops-webhook" {
  kind        = "webhook"
  url_file    = %q
  secret_file = %q
  events      = ["drift", "plan-failed", "apply-failed", "applied", "outside-write", "approval-needed"]
  envs        = ["prod"]
  stacks      = ["app"]
}

notify "ops-slack" {
  kind     = "slack"
  url_file = %q
  events   = ["drift", "plan-failed", "apply-failed", "applied", "outside-write", "approval-needed"]
  approval_mentions = ["@approver", "U123ABC", "@approver"]
}

notify "drift-every" {
  kind       = "webhook"
  url_file   = %q
  events     = ["drift"]
  drift_mode = "every-check"
}

notify "other-stacks" {
  kind     = "webhook"
  url_file = %q
  events   = ["drift", "plan-failed", "apply-failed", "applied", "outside-write", "approval-needed"]
  envs     = ["*"]
  stacks   = ["other/**"]
}
`, urlFile("webhook_url", webhookURL), writeSecretFile(t, "webhook_secret", secret+"\n"), urlFile("slack_url", slack.srv.URL+"/services/SLACK_SECRET_PATH"),
			urlFile("every_url", every.srv.URL), urlFile("other_url", other.srv.URL)) + peopleUI(t)
		runner := &fakeTofu{}
		f := tofuFixtureOn(t, e, runner, `provider_uids = "61000-61063"`+"\n"+notifyHCL, withApprovals(t, withReviewers))
		f.gitlab.Commit(4242, "main", tofuFiles())
		if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
			t.Fatalf("add repo: %d %s", r.status, r.body)
		}
		approvalChats := 0
		both := func(kind notify.EventKind) receivedHook {
			t.Helper()
			if kind != notify.EventApprovalNeeded {
				for {
					rec := slack.next()
					if rec.event.Event == notify.EventApprovalNeeded {
						approvalChats++
						continue
					}
					if rec.event.Event != kind {
						t.Fatalf("got a %s chat notification, want %s: %s", rec.event.Event, kind, rec.raw)
					}
					break
				}
			}
			return webhook.waitFor(kind)
		}

		p1, _ := f.planCommit(tofuFiles(), "main")
		if p1.Plan.Status != "pending" {
			t.Fatalf("plan 1 is %s, want pending", p1.Plan.Status)
		}
		got := both(notify.EventApprovalNeeded)
		ev := got.event
		if ev.Format != notify.FormatNotification || ev.Stack != "app" || ev.Env != "prod" || ev.Plan != p1.Plan.ID || ev.Status != "pending" ||
			ev.Summary != "plan needs 1 approval: 2 changes, risks create, replace" || ev.Counts == nil || ev.Counts.Need != 1 || ev.StartedBy.Kind != "ci" || ev.Server != f.cfg.URL || ev.Server == "" {
			t.Errorf("approval-needed: %s", got.raw)
		}
		if ev.URL != f.cfg.URL+"/ui/plans/"+p1.Plan.ID || !slices.Equal(ev.Risks, []string{"create", "replace"}) {
			t.Errorf("approval-needed URL or risks: %s", got.raw)
		}
		ts, err := strconv.ParseInt(got.headers.Get("X-Writ-Timestamp"), 10, 64)
		if err != nil || !notify.Verify([]byte(secret), ts, got.raw, got.headers.Get("X-Writ-Signature-256")) || got.headers.Get("X-Writ-Event") != "approval-needed" {
			t.Errorf("approval-needed headers do not verify: %v", got.headers)
		}

		if r := f.do("POST", "/v1/plans/"+p1.Plan.ID+"/approvals", bob(f), nil); r.status != http.StatusOK {
			t.Fatalf("approve: %d %s", r.status, r.body)
		}
		run1 := f.tofuRun(f.reviewer(), map[string]any{"plan": p1.Plan.ID})
		if run1.Run.Status != "applied" {
			t.Fatalf("run 1 is %s, want applied", run1.Run.Status)
		}
		got = both(notify.EventApplied)
		if ev := got.event; ev.Run != run1.Run.ID || ev.Plan != p1.Plan.ID || ev.Status != "applied" || ev.StartedBy.Kind != "person" || !strings.HasPrefix(ev.Summary, "applied") ||
			ev.URL != f.cfg.URL+"/ui/runs/"+run1.Run.ID {
			t.Errorf("applied: %s", got.raw)
		}

		// A plan whose OpenTofu output quotes the provider_env secret.
		runner.mu.Lock()
		runner.plan = func() (tofu.Plan, error) {
			line := `{"type":"diagnostic","diagnostic":{"severity":"error","summary":"provider error with secret ` + tofuEnvSecret + ` and ` + tofuCanary + `"}}`
			return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1, Stdout: []byte(line + "\n")}
		}
		runner.mu.Unlock()
		files := tofuFiles()
		files["infra/app/extra.tf"] = forgetest.File{Content: "# a second commit\n"}
		branch, _ := f.planCommit(files, "mr-2")
		if branch.Plan.Status != server.PlanFailed && branch.Plan.Status != server.PlanRefused {
			t.Fatalf("merge request plan is %s, want an OpenTofu failure", branch.Plan.Status)
		}
		webhook.quiet()
		p2, _ := f.planCommit(files, "main")
		got = both(notify.EventPlanFailed)
		key := p2.Plan.ID
		if key == "" {
			key = p2.Plan.Ref
		}
		if ev := got.event; ev.Plan != key || ev.Status != p2.Plan.Status || ev.Summary != "plan "+p2.Plan.Status+" (tofu-error)" || ev.ErrorClass != "tofu-error" ||
			ev.URL != f.cfg.URL+"/ui/plans/"+url.PathEscape(key) {
			t.Errorf("plan-failed for a %s plan: %s", p2.Plan.Status, got.raw)
		}

		// An apply whose OpenTofu output quotes it.
		runner.mu.Lock()
		runner.plan = nil
		runner.apply = func(context.Context, stateCall) ([]byte, error) {
			line := `{"type":"diagnostic","diagnostic":{"severity":"error","summary":"apply error quoting ` + tofuEnvSecret + `"}}`
			return nil, &tofu.StepError{Step: "apply", Code: 1, Stdout: []byte(line + "\n")}
		}
		runner.mu.Unlock()
		files["infra/app/extra.tf"] = forgetest.File{Content: "# a third commit\n"}
		p3, _ := f.planCommit(files, "main")
		both(notify.EventApprovalNeeded)
		if r := f.do("POST", "/v1/plans/"+p3.Plan.ID+"/approvals", bob(f), nil); r.status != http.StatusOK {
			t.Fatalf("approve 3: %d %s", r.status, r.body)
		}
		run3 := f.tofuRun(f.reviewer(), map[string]any{"plan": p3.Plan.ID})
		if run3.Run.Status != "failed" {
			t.Fatalf("run 3 is %s, want failed", run3.Run.Status)
		}
		got = both(notify.EventApplyFailed)
		if ev := got.event; ev.Run != run3.Run.ID || ev.Status != "failed" || !strings.HasPrefix(ev.Summary, "apply failed") || ev.URL != f.cfg.URL+"/ui/runs/"+run3.Run.ID {
			t.Errorf("apply-failed: %s", got.raw)
		}

		// on-change hears each drift transition. every-check also hears
		// repeated findings. Both hear only the first failure.
		runner.mu.Lock()
		runner.apply = nil
		runner.plan = driftPlan(true)
		runner.mu.Unlock()
		look := func() {
			time.Sleep(5 * time.Millisecond)
			f.srv.LookForDrift(time.Millisecond)
		}
		stackDrift := f.cfg.URL + "/ui/stack?env=prod&stack=app&view=drift"
		look()
		got = both(notify.EventDrift)
		if ev := got.event; ev.Status != "drifted" || ev.Counts == nil || ev.Counts.Outside != 1 || ev.Counts.Code != 2 || ev.StartedBy.Kind != "drift" ||
			ev.Summary != "drifted: 1 change outside Writ, 2 changes in code" || ev.URL != stackDrift {
			t.Errorf("drift: %s", got.raw)
		}
		every.waitFor(notify.EventDrift)
		look()
		every.waitFor(notify.EventDrift)
		webhook.quiet()
		runner.mu.Lock()
		runner.plan = func() (tofu.Plan, error) {
			return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1}
		}
		runner.mu.Unlock()
		look()
		got = both(notify.EventDrift)
		if ev := got.event; ev.Status != "failed" || ev.Summary != "OpenTofu could not plan this stack" ||
			!strings.HasPrefix(ev.URL, f.cfg.URL+"/ui/drift/") {
			t.Errorf("drift failure: %s", got.raw)
		}
		every.waitFor(notify.EventDrift)
		look()
		every.quiet()
		webhook.quiet()
		slack.quiet()
		runner.mu.Lock()
		runner.plan = driftPlan(false)
		runner.mu.Unlock()
		look()
		got = both(notify.EventDrift)
		if ev := got.event; ev.Status != "clean" || ev.Summary != "drift cleared: the state matches the code" || ev.URL != stackDrift {
			t.Errorf("drift cleared: %s", got.raw)
		}
		every.waitFor(notify.EventDrift)
		look()
		every.quiet()
		webhook.quiet()

		// A serial no apply of writ serve wrote is judged once. The reads
		// start after the last apply ended, or the store judges nothing.
		time.Sleep(5 * time.Millisecond)
		since := time.Now().UTC()
		now := since.Add(time.Second)
		observe := func(serial int64) {
			t.Helper()
			if _, err := f.srv.ObserveS3("prod", "app", tofu.Serial{Lineage: "lin-1", Serial: serial}, since, func() time.Time { return now }); err != nil {
				t.Fatal(err)
			}
		}
		observe(1)
		observe(2)
		got = both(notify.EventOutsideWrite)
		if ev := got.event; ev.Counts == nil || ev.Counts.Serial != 2 || ev.StartedBy.Kind != "outside" || ev.Summary != "state serial 2 was written outside Writ" || ev.URL != stackDrift {
			t.Errorf("outside-write: %s", got.raw)
		}
		observe(2)
		webhook.quiet()
		if approvalChats == 0 {
			if rec := slack.nextWithin(75 * time.Second); rec.event.Event != notify.EventApprovalNeeded {
				t.Fatalf("want a chat approval notification, got %s", rec.raw)
			}
			approvalChats++
		}
		if approvalChats != 1 {
			t.Errorf("received %d chat approval notifications for the merge request, want 1", approvalChats)
		}
		slack.quiet()
		if n := len(other.all()); n != 0 {
			t.Errorf("other-stacks heard %d events of app", n)
		}

		canaries := []string{tofuCanary, tofuEnvSecret, tofuOutside, secret, "WEBHOOK_SECRET_PATH", "SLACK_SECRET_PATH", gitlabToken}
		for _, rec := range slices.Concat(webhook.all(), slack.all(), every.all()) {
			if rec.event.Plan == branch.Plan.Ref {
				t.Errorf("failed merge request plan sent a notification: %s", rec.raw)
			}
			for _, c := range canaries {
				for _, enc := range []string{c, base64.StdEncoding.EncodeToString([]byte(c)), hex.EncodeToString([]byte(c)), url.QueryEscape(c)} {
					if strings.Contains(string(rec.raw), enc) || strings.Contains(fmt.Sprint(rec.headers), enc) {
						t.Errorf("a notification holds %q: %s", c, rec.raw)
					}
				}
			}
		}
		for _, rec := range slack.all() {
			var doc struct {
				Text        string `json:"text"`
				Attachments []struct {
					Fallback  string `json:"fallback"`
					Title     string `json:"title"`
					TitleLink string `json:"title_link"`
					Footer    string `json:"footer"`
				} `json:"attachments"`
			}
			err := json.Unmarshal(rec.raw, &doc)
			if err != nil || len(doc.Attachments) != 1 || rec.headers.Get("X-Writ-Signature-256") != "" {
				t.Errorf("a Slack message: %s %v", rec.raw, rec.headers)
				continue
			}
			wantMention := ""
			if doc.Attachments[0].Title == "Plan waiting for approval" {
				wantMention = "@approver <@U123ABC>"
				if got, want := doc.Attachments[0].TitleLink, f.cfg.URL+"/ui/plans/"+p3.Plan.ID; got != want {
					t.Errorf("approval links to %q, want the merge request's latest plan %q", got, want)
				}
			}
			if doc.Text != wantMention {
				t.Errorf("%s chat mention text = %q, want %q", doc.Attachments[0].Title, doc.Text, wantMention)
			}
			if a := doc.Attachments[0]; a.Fallback == "" || a.Title == "" || !strings.HasPrefix(a.TitleLink, f.cfg.URL+"/ui/") || !strings.HasPrefix(a.Footer, "Writ · ") {
				t.Errorf("a Slack message's attachment: %s", rec.raw)
			}
		}

		r := f.do("GET", "/v1/config", admin(f), nil)
		if r.status != http.StatusOK {
			t.Fatalf("GET /v1/config: %d %s", r.status, r.body)
		}
		for _, leaked := range slices.Concat(canaries, []string{"webhook_url", "webhook_secret"}) {
			if strings.Contains(string(r.body), leaked) {
				t.Errorf("GET /v1/config holds %q", leaked)
			}
		}
		var doc server.ConfigDoc
		if err := json.Unmarshal(r.body, &doc); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, n := range doc.Notifiers {
			names = append(names, n.Name)
			if n.Name == "ops-webhook" && (n.Kind != "webhook" || n.Delivered != 9 || n.Failed != 0 || n.LastOKAt == "" || n.Error != "" || n.DriftMode != "on-change") {
				t.Errorf("ops-webhook in GET /v1/config: %+v", n)
			}
		}
		if !slices.Equal(names, []string{"drift-every", "ops-slack", "ops-webhook", "other-stacks"}) {
			t.Errorf("notifiers in GET /v1/config: %v", names)
		}
	})
}

// TestNotifyGivesUp holds a receiver that keeps failing to the retries
// writ serve allows, then to a failure the config document shows.
func TestNotifyGivesUp(t *testing.T) {
	sink := newHookSink(t)
	sink.status.Store(http.StatusBadGateway)
	notifyHCL := fmt.Sprintf(`
notify "flaky" {
  kind     = "webhook"
  url_file = %q
  events   = ["approval-needed"]
}
`, writeSecretFile(t, "url", sink.srv.URL))
	f := tofuFixtureEdit(t, &fakeTofu{}, `provider_uids = "61000-61063"`+"\n"+notifyHCL, withApprovals(t), func(o *server.Options) {
		o.NotifyBackoff = []time.Duration{time.Millisecond, 2 * time.Millisecond}
	})
	f.gitlab.Commit(4242, "main", tofuFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add repo: %d %s", r.status, r.body)
	}
	f.planCommit(tofuFiles(), "main")
	var ids []string
	for range 3 {
		ids = append(ids, sink.waitFor(notify.EventApprovalNeeded).headers.Get("X-Writ-Delivery"))
	}
	sink.quiet()
	if ids[0] == "" || ids[0] != ids[1] || ids[1] != ids[2] {
		t.Errorf("the retries carry deliveries %v, want one id", ids)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var doc server.ConfigDoc
		r := f.do("GET", "/v1/config", admin(f), nil)
		if err := json.Unmarshal(r.body, &doc); err != nil || len(doc.Notifiers) != 1 {
			t.Fatalf("GET /v1/config: %d %s", r.status, r.body)
		}
		n := doc.Notifiers[0]
		if n.Failed == 1 {
			if n.Delivered != 0 || n.Error != "http status 502" || n.LastErrorAt == "" || n.LastEvent != "approval-needed" {
				t.Errorf("flaky: %+v", n)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("flaky never failed: %+v", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestNotifyFullQueueDoesNotBlockPlans holds plans to finishing while the
// one receiver hangs and its queue is full.
func TestNotifyFullQueueDoesNotBlockPlans(t *testing.T) {
	block := make(chan struct{})
	reached := make(chan struct{}, 8)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached <- struct{}{}
		<-block
	}))
	defer slow.Close()
	defer close(block)
	notifyHCL := fmt.Sprintf(`
notify "slow" {
  kind     = "webhook"
  url_file = %q
  events   = ["approval-needed"]
}
`, writeSecretFile(t, "url", slow.URL))
	f := tofuFixtureEdit(t, &fakeTofu{}, `provider_uids = "61000-61063"`+"\n"+notifyHCL, withApprovals(t), func(o *server.Options) {
		o.NotifyQueueSize = 1
		o.NotifyTimeout = time.Minute
	})
	f.gitlab.Commit(4242, "main", tofuFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add repo: %d %s", r.status, r.body)
	}
	for i := range 4 {
		files := tofuFiles()
		files["infra/app/extra.tf"] = forgetest.File{Content: "# plan " + strconv.Itoa(i) + "\n"}
		start := time.Now()
		p, _ := f.planCommit(files, "main")
		if p.Plan.Status != "pending" || time.Since(start) > 5*time.Second {
			t.Fatalf("plan %d is %s after %v", i, p.Plan.Status, time.Since(start))
		}
		if i == 0 {
			select {
			case <-reached:
			case <-time.After(5 * time.Second):
				t.Fatal("the plan notification did not reach the sink")
			}
		}
	}
}

// importPlan is a plan of n imports of random_pet.q and nothing else.
func importPlan(n int) func() (tofu.Plan, error) {
	var changes []string
	for i := range n {
		changes = append(changes, fmt.Sprintf(`{"address":"random_pet.q[%d]","mode":"managed","type":"random_pet","name":"q","index":%d,"provider_name":"registry.opentofu.org/hashicorp/random",
   "change":{"actions":["no-op"],"before":{"id":"pet-%d","length":2},"after":{"id":"pet-%d","length":2},"after_unknown":{},"before_sensitive":{},"after_sensitive":{},"importing":{"id":"pet-%d"}}}`, i, i, i, i, i))
	}
	return func() (tofu.Plan, error) {
		return tofu.Plan{File: []byte("saved imports"), JSON: []byte(`{"format_version":"1.2","terraform_version":"1.13.9","resource_changes":[` + strings.Join(changes, ",") + `]}`)}, nil
	}
}

// TestNotifyPlanContext holds approval-needed and applied to what the plan
// does, named from its masked plan, and where it came from, and holds an
// apply that changed nothing to no notification.
func TestNotifyPlanContext(t *testing.T) {
	sink := newHookSink(t)
	notifyHCL := fmt.Sprintf(`
notify "ops" {
  kind     = "webhook"
  url_file = %q
  events   = ["approval-needed", "applied"]
}
`, writeSecretFile(t, "url", sink.srv.URL))
	runner := &fakeTofu{plan: importPlan(7)}
	f := tofuFixtureEdit(t, runner, `provider_uids = "61000-61063"`+"\n"+notifyHCL, withApprovals(t, withReviewers))
	f.gitlab.Commit(4242, "main", tofuFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add repo: %d %s", r.status, r.body)
	}
	plan := func(branch string, mr int) (server.RemotePlan, string) {
		t.Helper()
		files := tofuFiles()
		files["infra/app/extra.tf"] = forgetest.File{Content: "# " + branch + "\n"}
		sha := f.gitlab.Commit(4242, "main", files)
		tok := f.token(map[string]any{"sha": sha, "ref_path": "refs/heads/main"})
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			delete(m, "bundle")
			m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{"app"}, map[string]any{"merge_request": mr}
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("plan: %d %s", r.status, r.body)
		}
		return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string)), sha
	}
	apply := func(id string) {
		t.Helper()
		if r := f.do("POST", "/v1/plans/"+id+"/approvals", bob(f), nil); r.status != http.StatusOK {
			t.Fatalf("approve: %d %s", r.status, r.body)
		}
		if run := f.tofuRun(f.reviewer(), map[string]any{"plan": id}); run.Run.Status != "applied" {
			t.Fatalf("run is %s, want applied", run.Run.Status)
		}
	}

	p1, sha := plan("imports", 42)
	got := sink.waitFor(notify.EventApprovalNeeded)
	ev := got.event
	var imports []notify.ResourceChange
	for i := range notify.MaxChanges {
		imports = append(imports, notify.ResourceChange{Address: fmt.Sprintf("random_pet.q[%d]", i), Action: "import"})
	}
	wantSource := notify.Source{Repo: "infra", Commit: sha, Forge: "gitlab", MergeRequest: 42, MergeRequestURL: f.gitlab.URL + "/acme/infra/-/merge_requests/42"}
	if ev.Plan != p1.Plan.ID || ev.Summary != "plan needs 1 approval: 7 changes, risks import" || !slices.Equal(ev.Risks, []string{"create"}) ||
		!reflect.DeepEqual(ev.Resources, &notify.Resources{Import: 7, Changes: imports, More: 2}) || !reflect.DeepEqual(ev.Source, &wantSource) {
		t.Errorf("approval-needed of an import-only plan: %s", got.raw)
	}

	// An apply whose OpenTofu summary adds, changes, destroys, and
	// imports nothing is not news.
	runner.mu.Lock()
	runner.apply = func(context.Context, stateCall) ([]byte, error) {
		return []byte(`{"type":"change_summary","changes":{"add":0,"change":0,"import":0,"remove":0,"operation":"apply"}}` + "\n"), nil
	}
	runner.mu.Unlock()
	apply(p1.Plan.ID)
	sink.quiet()

	runner.mu.Lock()
	runner.apply, runner.plan = nil, nil
	runner.mu.Unlock()
	p2, sha2 := plan("mixed", 0)
	got = sink.waitFor(notify.EventApprovalNeeded)
	mixed := &notify.Resources{Create: 1, Replace: 1, Changes: []notify.ResourceChange{{Address: "random_pet.p", Action: "create"}, {Address: "module.cert.random_id.i", Action: "replace"}}}
	if ev := got.event; ev.Summary != "plan needs 1 approval: 2 changes, risks create, replace" || !reflect.DeepEqual(ev.Resources, mixed) ||
		!reflect.DeepEqual(ev.Source, &notify.Source{Repo: "infra", Commit: sha2, Forge: "gitlab"}) {
		t.Errorf("approval-needed of a mixed plan: %s", got.raw)
	}
	apply(p2.Plan.ID)
	got = sink.waitFor(notify.EventApplied)
	if ev := got.event; ev.Plan != p2.Plan.ID || !reflect.DeepEqual(ev.Resources, mixed) || ev.Source == nil || ev.Source.Commit != sha2 ||
		ev.Counts == nil || ev.Counts.Added != 3 {
		t.Errorf("applied: %s", got.raw)
	}
}

func TestReadyToApplyNotification(t *testing.T) {
	t.Parallel()
	for _, requireApproval := range []bool{false, true} {
		t.Run(fmt.Sprintf("approval=%t", requireApproval), func(t *testing.T) {
			t.Parallel()
			webhook, slack, mattermost, plain := newHookSink(t), newHookSink(t), newHookSink(t), newHookSink(t)
			notifyHCL := func(name, kind string, sink *hookSink, mentions string) string {
				return fmt.Sprintf(`
notify %q {
  kind = %q
  url_file = %q
  events = ["ready-to-apply"]
  %s
}
`, name, kind, writeSecretFile(t, name+"-url", sink.srv.URL), mentions)
			}
			more := defaultPlanConfig + peopleUI(t) +
				notifyHCL("ready", "webhook", webhook, "") +
				notifyHCL("slack", "slack", slack, `mentions = {"gitlab/user/2002" = "U123ABC"}`) +
				notifyHCL("mattermost", "slack", mattermost, `mentions = {"gitlab/user/2002" = "@carol"}`) +
				notifyHCL("plain", "slack", plain, "")
			edit := withForge(t, more)
			if requireApproval {
				edit = withApprovals(t, func(text string) string { return text + more })
			}
			f := tofuFixtureEdit(t, &fakeTofu{plan: createOnly}, uidLines(t), edit)
			f.addInfra()
			files := changed("resource \"random_pet\" \"ready\" {}\n")
			branch := f.gitlab.Commit(4242, "topic", files)
			f.mrPlan(branch, "topic", "network", "52")
			webhook.quiet()
			head := f.gitlab.Commit(4242, "main", files)
			f.gitlab.Merge(4242, 42, head, branch)
			status := server.PlanApproved
			if requireApproval {
				status = server.PlanPending
			}
			p := waitWritPlan(t, f, "", status)
			approve := "/v1/plans/" + p.ID + "/approvals"
			if requireApproval {
				webhook.quiet()
				if r := postAsPerson(f, approve, nil, "3003"); r.status != http.StatusOK {
					t.Fatalf("approve: %d %s", r.status, r.body)
				}
			}
			got := webhook.waitFor(notify.EventReadyToApply).event
			if got.Plan != p.ID || got.Stack != "network" || got.Env != "prod" || got.Status != server.PlanApproved ||
				got.StartedBy.Kind != server.StartedByWrit || got.MergedBy == nil || got.MergedBy.Person != "gitlab/user/2002" ||
				got.Source == nil || got.Source.MergeRequest != 42 || got.Source.MergeRequestTitle != "Update network" ||
				!strings.HasSuffix(got.Source.MergeRequestURL, "/-/merge_requests/42") || !strings.HasSuffix(got.URL, "/ui/plans/"+p.ID) ||
				got.Resources == nil || got.Resources.Create != 1 || got.Counts.Changes != 1 {
				t.Fatalf("ready event = %+v", got)
			}
			for _, tc := range []struct {
				sink    *hookSink
				mention string
			}{{slack, "<@U123ABC>"}, {mattermost, "@carol"}, {plain, "`Carol`"}} {
				rec := tc.sink.nextWithin(75 * time.Second)
				if rec.event.Event != notify.EventReadyToApply ||
					!strings.Contains(string(rec.raw), `"title":"Merged by","value":"`+tc.mention+`"`) ||
					!strings.Contains(string(rec.raw), `"text":"Adds 1.`) ||
					strings.Contains(string(rec.raw), "The default branch's plan is ready to apply") {
					t.Fatalf("want the ready plan's changes and %s in %s", tc.mention, rec.raw)
				}
			}
			if requireApproval {
				if r := postAsPerson(f, approve, nil, "3003"); r.status != http.StatusOK {
					t.Fatalf("approve again: %d %s", r.status, r.body)
				}
				webhook.quiet()
			}
		})
	}
}

func TestDefaultBranchPlanReuseAndDriftNotification(t *testing.T) {
	ready, chat := newHookSink(t), newHookSink(t)
	more := fmt.Sprintf(`
plan_ttl = "1m"
notify "ready" {
  kind = "webhook"
  url_file = %q
  events = ["ready-to-apply"]
}
notify "drift" {
  kind = "slack"
  url_file = %q
  events = ["drift"]
}
`, writeSecretFile(t, "ready-url", ready.srv.URL), writeSecretFile(t, "drift-url", chat.srv.URL))
	gate := make(chan struct{})
	var open sync.Once
	unblock := func() { open.Do(func() { close(gate) }) }
	defer unblock()
	runner := &fakeTofu{plan: createOnly, gate: gate}
	var advance atomic.Int64
	now := func() time.Time { return time.Now().Add(time.Duration(advance.Load())) }
	f := tofuFixtureEdit(t, runner, uidLines(t), withForge(t, more), func(o *server.Options) {
		o.Now = now
	})
	head := f.gitlab.Commit(4242, "main", tofuFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add repo: %d %s", r.status, r.body)
	}
	token := func() string { return f.token(map[string]any{"sha": head, "ref_path": "refs/heads/main"}) }
	submit := func(tok string) server.PlanInfo {
		t.Helper()
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["source"], m["stacks"] = map[string]any{}, []string{"app"}
		}))
		var doc server.RemotePlan
		if err := json.Unmarshal(r.body, &doc); err != nil || r.status != http.StatusAccepted || doc.Plan == nil {
			t.Fatalf("plan: %d %s", r.status, r.body)
		}
		return *doc.Plan
	}
	tok := token()
	first := submit(tok)
	if p := submit(token()); p.Ref != first.Ref || p.Status != server.PlanPlanning {
		t.Fatalf("second request did not reuse the in-flight plan: %+v", p)
	}
	unblock()
	initial := f.waitPlan(tok, first.Ref)
	if ev := ready.waitFor(notify.EventReadyToApply).event; ev.Plan != initial.Plan.ID {
		t.Fatalf("ready plan = %s, want %s", ev.Plan, initial.Plan.ID)
	}
	if p := submit(token()); p.Ref != first.Ref || p.ID != initial.Plan.ID {
		t.Fatalf("second request did not reuse the saved plan: %+v", p)
	}

	if err := f.srv.FillIndex("prod", "app", 1, []byte(tofuStateJSON)); err != nil {
		t.Fatal(err)
	}
	look := func(plan func() (tofu.Plan, error)) {
		t.Helper()
		runner.mu.Lock()
		runner.plan = plan
		runner.mu.Unlock()
		advance.Add(int64(time.Millisecond))
		f.srv.LookForDrift(time.Millisecond)
	}
	look(createOnly)
	chat.quiet()
	look(driftPlan(true))
	got := chat.waitFor(notify.EventDrift)
	if !strings.Contains(string(got.raw), "1 change was made outside OpenTofu.") ||
		strings.Contains(string(got.raw), "Merged code not applied yet") {
		t.Fatalf("outside drift notification: %s", got.raw)
	}
	look(driftPlan(false))
	if got := chat.waitFor(notify.EventDrift); !strings.Contains(string(got.raw), "Drift cleared") {
		t.Fatalf("cleared notification: %s", got.raw)
	}

	advance.Add(int64(2 * time.Minute))
	if pruned, err := f.store.Prune(context.Background(), now(), control.Retention{Plans: time.Minute}); err != nil || pruned.Plans != 1 {
		t.Fatalf("prune the original plan: %+v, %v", pruned, err)
	}
	runner.mu.Lock()
	runner.plan = func() (tofu.Plan, error) {
		p, err := createOnly()
		p.File = []byte("replacement saved plan")
		return p, err
	}
	runner.mu.Unlock()
	tok = token()
	replacement := f.waitPlan(tok, submit(tok).Ref)
	if replacement.Plan.Status != server.PlanApproved || replacement.Plan.ID == initial.Plan.ID {
		t.Fatalf("request did not replace the expired plan: %+v", replacement.Plan)
	}
	ready.quiet()
}

func TestChatOpenTofuFailuresMentionMerger(t *testing.T) {
	chat := newHookSink(t)
	more := fmt.Sprintf(`
notify "failures" {
  kind = "slack"
  url_file = %q
  events = ["plan-failed", "apply-failed", "applied"]
  mentions = {"gitlab/user/2002" = "@merger"}
}
grant {
  teams = ["infra_mr"]
  stacks = ["network"]
  envs = ["prod"]
  can = ["apply"]
  risks = ["create"]
}
`, writeSecretFile(t, "chat-url", chat.srv.URL)) + peopleUI(t)
	runner := &fakeTofu{plan: func() (tofu.Plan, error) {
		return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1, Stdout: []byte(
			`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Unsupported argument","detail":"` + tofuCanary + `","range":{"filename":"main.tf","start":{"line":3,"column":5}}}}` + "\n")}
	}}
	f := tofuFixtureEdit(t, runner, uidLines(t), withForge(t, more))
	f.addInfra()
	merge := func(n int64, note string) string {
		t.Helper()
		files := changed("# " + note + "\n")
		branch := f.gitlab.Commit(4242, note, files)
		head := f.gitlab.Commit(4242, "main", files)
		f.gitlab.Merge(4242, n, head, branch)
		return head
	}
	f.mrPlan(merge(42, "broken-plan"), "main", "network", "104")
	got := chat.waitFor(notify.EventPlanFailed)
	if raw := string(got.raw); !strings.Contains(raw, `"text":"OpenTofu could not plan this commit.\nUnsupported argument"`) ||
		!strings.Contains(raw, `"title":"Merged by","value":"@merger"`) ||
		strings.Contains(raw, tofuCanary) || strings.Contains(raw, "Details are on") {
		t.Fatalf("plan failure: %s", raw)
	}

	runner.mu.Lock()
	runner.plan = createOnly
	runner.apply = func(context.Context, stateCall) ([]byte, error) {
		line := `{"type":"diagnostic","diagnostic":{"severity":"error","summary":"provider returned an unknown value ` + tofuCanary + `"}}`
		return nil, &tofu.StepError{Step: "apply", Code: 1, Stdout: []byte(line + "\n")}
	}
	runner.mu.Unlock()
	head := merge(43, "broken-apply")
	p := f.mrPlan(head, "main", "network", "105")
	other := f.mrPlan(head, "main", "network", "106")
	if other.Plan.ID != p.Plan.ID || other.Plan.Ref != p.Plan.Ref {
		t.Fatalf("the new pipeline did not reuse plan %s: %+v", p.Plan.ID, other.Plan)
	}
	if run := f.tofuRun(f.person("2002", "infra_mr"), map[string]any{"plan": p.Plan.ID}); run.Run.Status != "failed" {
		t.Fatalf("run: %+v", run.Run)
	}
	got = chat.waitFor(notify.EventApplyFailed)
	if raw := string(got.raw); !strings.Contains(raw, `"text":"OpenTofu could not apply this commit."`) ||
		!strings.Contains(raw, `"title":"Merged by","value":"@merger"`) || strings.Contains(raw, tofuCanary) ||
		strings.Contains(raw, "unknown value") {
		t.Fatalf("apply failure: %s", raw)
	}
}
