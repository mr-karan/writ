package notify_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/notify"
)

var update = flag.Bool("update", false, "rewrite the Slack payloads in testdata/slack")

var slackAt = time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)

func slackEvent(kind notify.EventKind, edit func(*notify.Event)) notify.Event {
	ev := notify.Event{ID: "01JDELIVERY", Event: kind, At: slackAt, Server: "https://writ.example.com", Stack: "payments/api", Env: "prod",
		StartedBy: notify.Actor{Kind: "person", Display: "Alice Rao", Person: "gitlab/user/7"},
		Plan:      "931d8c00a1b2c3d4", URL: "https://writ.example.com/ui/plans/931d8c00a1b2c3d4"}
	if edit != nil {
		edit(&ev)
	}
	return ev
}

// TestFormatSlack holds the Slack payload of every event kind against the
// files in testdata/slack. Run with -update to write them again, and read
// the diff.
func TestFormatSlack(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   notify.Event
	}{
		{"outside-write", slackEvent(notify.EventOutsideWrite, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.Plan = "outside-write", "state serial 577 was written outside Writ", ""
			ev.StartedBy = notify.Actor{Kind: "outside", Display: "a write outside Writ"}
			ev.Counts = &notify.Counts{Serial: 577}
			ev.URL = "https://writ.example.com/ui/stack?env=prod&stack=payments%2Fapi&view=drift"
		})},
		{"drift", slackEvent(notify.EventDrift, func(ev *notify.Event) {
			ev.Status, ev.Summary = "drifted", "drifted: 1 change outside Writ, 2 changes in code"
			ev.StartedBy = notify.Actor{Kind: "drift", Display: "drift check"}
			ev.Counts = &notify.Counts{Outside: 1, Code: 2}
			ev.URL = "https://writ.example.com/ui/stack?env=prod&stack=payments%2Fapi&view=drift"
		})},
		{"drift-cleared", slackEvent(notify.EventDrift, func(ev *notify.Event) {
			ev.Status, ev.Summary = "clean", "drift cleared: the state matches the code"
			ev.StartedBy = notify.Actor{Kind: "drift", Display: "drift check"}
			ev.URL = "https://writ.example.com/ui/stack?env=prod&stack=payments%2Fapi&view=drift"
		})},
		{"approval-needed", slackEvent(notify.EventApprovalNeeded, func(ev *notify.Event) {
			ev.Status, ev.Summary = "pending", "plan needs 2 approvals: 3 changes, risks create, replace"
			ev.StartedBy = notify.Actor{Kind: "ci", Display: "GitLab CI: infra/payments !42"}
			ev.Counts = &notify.Counts{Changes: 3, Need: 2}
			ev.Risks = []string{"create", "replace"}
		})},
		{"approval-needed-import", slackEvent(notify.EventApprovalNeeded, func(ev *notify.Event) {
			ev.Stack, ev.Status, ev.Summary = "infra/buckets", "pending", "plan needs 1 approval: 22 changes, risks import"
			ev.StartedBy = notify.Actor{Kind: "person", Display: "karan"}
			ev.Counts = &notify.Counts{Changes: 22, Need: 1}
			ev.Risks = []string{"create"}
			ev.Resources = &notify.Resources{Import: 22, More: 17}
			for i := range notify.MaxChanges {
				ev.Resources.Changes = append(ev.Resources.Changes, notify.ResourceChange{Address: fmt.Sprintf("aws_s3_bucket.logs[%q]", fmt.Sprint("bucket-", i)), Action: "import"})
			}
			ev.Source = &notify.Source{Repo: "infra", Commit: "e125a7d9c0ffee00e125a7d9c0ffee00e125a7d9", Forge: "gitlab", MergeRequest: 42,
				MergeRequestURL: "https://gitlab.example.com/acme/infra/-/merge_requests/42"}
		})},
		{"approval-needed-mixed", slackEvent(notify.EventApprovalNeeded, func(ev *notify.Event) {
			ev.Status, ev.Summary = "pending", "plan needs 2 approvals: 7 changes, risks create, update, replace, delete"
			ev.Counts = &notify.Counts{Changes: 7, Need: 2}
			ev.Risks = []string{"create", "update", "replace", "delete"}
			ev.Resources = &notify.Resources{Create: 3, Update: 1, Replace: 1, Delete: 2, More: 2, Changes: []notify.ResourceChange{
				{"aws_instance.web[0]", "create"}, {"aws_instance.web[1]", "create"}, {"aws_instance.web[2]", "create"},
				{"aws_lb.front", "replace"}, {"aws_security_group.web", "update"},
			}}
			ev.Source = &notify.Source{Repo: "app", Commit: "931d8c00a1b2c3d4931d8c00a1b2c3d4931d8c00", Forge: "github", MergeRequest: 7,
				MergeRequestURL: "https://github.com/acme/app/pull/7"}
		})},
		{"applied", slackEvent(notify.EventApplied, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.Run = "applied", "applied: 2 added, 1 changed, 0 destroyed, 1 imported", "7I6SLPEAKTWGIFMA"
			ev.Counts = &notify.Counts{Added: 2, Changed: 1, Imported: 1}
			ev.Resources = &notify.Resources{Create: 2, Update: 1, Import: 1, Changes: []notify.ResourceChange{
				{"aws_instance.web[0]", "create"}, {"aws_instance.web[1]", "create"}, {"aws_s3_bucket.logs", "import"}, {"aws_security_group.web", "update"},
			}}
			ev.Source = &notify.Source{Repo: "app", Commit: "931d8c00a1b2c3d4931d8c00a1b2c3d4931d8c00"}
			ev.URL = "https://writ.example.com/ui/runs/7I6SLPEAKTWGIFMA"
		})},
		{"applied-counts-only", slackEvent(notify.EventApplied, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.Run = "applied", "applied: 2 added, 1 changed, 0 destroyed, 1 imported", "7I6SLPEAKTWGIFMA"
			ev.Counts = &notify.Counts{Added: 2, Changed: 1, Imported: 1}
			ev.URL = "https://writ.example.com/ui/runs/7I6SLPEAKTWGIFMA"
		})},
		{"apply-failed", slackEvent(notify.EventApplyFailed, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.Run, ev.ErrorClass = "failed", "apply failed (provider)", "7I6SLPEAKTWGIFMA", "provider"
			ev.URL = "https://writ.example.com/ui/runs/7I6SLPEAKTWGIFMA"
		})},
		{"plan-failed", slackEvent(notify.EventPlanFailed, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.ErrorClass = "failed", "plan failed (usage)", "usage"
		})},
		{"plan-refused", slackEvent(notify.EventPlanFailed, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.ErrorClass = "refused", "plan refused (policy)", "policy"
		})},
		{"plan-failed-no-ui", slackEvent(notify.EventPlanFailed, func(ev *notify.Event) {
			ev.Status, ev.Summary, ev.URL = "failed", "plan failed", ""
		})},
		{"rejected", slackEvent(notify.EventRejected, func(ev *notify.Event) {
			ev.Status, ev.Summary = "rejected", "plan rejected: 3 changes"
			ev.StartedBy = notify.Actor{Kind: "person", Display: "Bob Iyer"}
			ev.Counts = &notify.Counts{Changes: 3}
			ev.Reason = "deletes the cache cluster; plan again after the reader moves"
		})},
		{"rejected-no-reason", slackEvent(notify.EventRejected, func(ev *notify.Event) {
			ev.Status, ev.Summary = "rejected", "plan rejected: 3 changes"
			ev.StartedBy = notify.Actor{Kind: "person", Display: "Bob Iyer"}
			ev.Counts = &notify.Counts{Changes: 3}
		})},
		{"rejected-hostile-reason", slackEvent(notify.EventRejected, func(ev *notify.Event) {
			ev.Status, ev.Summary = "rejected", "plan rejected: 1 change"
			ev.StartedBy = notify.Actor{Kind: "person", Display: "eve"}
			ev.Counts = &notify.Counts{Changes: 1}
			ev.Reason = notify.ReasonText("see <https://phish.example|here> @channel `x`\n*bold*")
		})},
		{"test", notify.Event{Event: notify.EventTest, At: slackAt, Server: "https://writ.example.com", Status: "test",
			Summary:   "a test message: notify ops-slack reaches this channel",
			StartedBy: notify.Actor{Kind: "writ", Display: "writ serve --check --notify-test"}, URL: "https://writ.example.com/ui/settings"}},
		{"escaping", slackEvent(notify.EventApprovalNeeded, func(ev *notify.Event) {
			ev.Stack, ev.Env = "app<!channel>&`x`\nnext", "prod\r\n<b>"
			ev.StartedBy.Display = "eve <https://phish.example|click> @channel `code`\n*[apply-failed]*"
			ev.Counts = &notify.Counts{Changes: 1, Need: 1}
		})},
		{"escaping-source", slackEvent(notify.EventApprovalNeeded, func(ev *notify.Event) {
			ev.Counts = &notify.Counts{Changes: 1, Need: 1}
			ev.Risks = []string{"create"}
			ev.Resources = &notify.Resources{Create: 1, Changes: []notify.ResourceChange{
				{"null_resource.x[\"<!channel>`\n*[apply-failed]*\"]", "create"}, {"null_resource.y", "<b>bogus"},
			}}
			ev.Source = &notify.Source{Repo: "infra<!here>`\nnext", Commit: "<@U123>&\u2028abc", Forge: "gitlab", MergeRequest: 9,
				MergeRequestURL: "https://gitlab.example.com/x|<!channel>"}
		})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := notify.FormatSlack(tc.ev)
			if err != nil {
				t.Fatal(err)
			}
			var pretty bytes.Buffer
			if err := json.Indent(&pretty, got, "", "  "); err != nil {
				t.Fatalf("invalid JSON: %v", err)
			}
			pretty.WriteByte('\n')
			path := filepath.Join("testdata", "slack", tc.name+".json")
			if *update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, pretty.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(pretty.Bytes(), want) {
				t.Errorf("payload differs from %s:\n%s", path, pretty.Bytes())
			}
		})
	}
}

type slackDoc struct {
	Text        string `json:"text"`
	Attachments []struct {
		Fallback  string `json:"fallback"`
		Color     string `json:"color"`
		Title     string `json:"title"`
		TitleLink string `json:"title_link"`
		Text      string `json:"text"`
		Fields    []struct {
			Title string `json:"title"`
			Value string `json:"value"`
			Short bool   `json:"short"`
		} `json:"fields"`
		Footer string `json:"footer"`
		Ts     int64  `json:"ts"`
	} `json:"attachments"`
}

func decodeSlack(t *testing.T, b []byte) slackDoc {
	t.Helper()
	var doc slackDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("invalid slack JSON: %v", err)
	}
	if len(doc.Attachments) != 1 {
		t.Fatalf("want one attachment, got %s", b)
	}
	return doc
}

// Every event kind has a fallback for push and desktop notifications, a
// title, a color, a footer, and no top-level text that Mattermost would
// print above the attachment.
func TestSlackEveryEventIsComplete(t *testing.T) {
	for _, kind := range append(notify.Events, notify.EventTest) {
		t.Run(string(kind), func(t *testing.T) {
			ev := slackEvent(kind, func(ev *notify.Event) { ev.Counts = &notify.Counts{Changes: 1, Need: 1, Serial: 3, Outside: 1} })
			b, err := notify.FormatSlack(ev)
			if err != nil {
				t.Fatal(err)
			}
			doc := decodeSlack(t, b)
			a := doc.Attachments[0]
			if doc.Text != "" || a.Fallback == "" || a.Title == "" || a.Color == "" || a.Footer != "Writ · writ.example.com" || a.Ts != slackAt.Unix() || a.TitleLink != ev.URL {
				t.Errorf("incomplete: %s", b)
			}
			if strings.Contains(string(b), "—") {
				t.Errorf("an em dash: %s", b)
			}
			for _, f := range a.Fields {
				if !f.Short || f.Value == "" {
					t.Errorf("field %q: %s", f.Title, b)
				}
			}
		})
	}
}

// A name a person chose, or a stack or environment name, can't add a
// link, a mention, or a line of its own: it is escaped, made one line,
// and kept inside a code span.
func TestSlackUntrustedTextStaysInert(t *testing.T) {
	names := []struct{ stack, env, display string }{
		{"app<!channel>", "prod", "Alice"},
		{"app", "prod&<!here>", "Alice"},
		{"app`<@U123>`", "prod", "Alice"},
		{"app", "prod", "eve <https://phish.example|click> @channel"},
		{"app\n*[apply-failed]*", "prod\u2028x", "eve\n`code` <!everyone>"},
	}
	event := func(kind notify.EventKind, stack, env, display, address string) notify.Event {
		return slackEvent(kind, func(ev *notify.Event) {
			ev.Stack, ev.Env, ev.StartedBy.Display = stack, env, display
			ev.Counts = &notify.Counts{Changes: 1, Need: 1, Serial: 3, Outside: 1, Code: 1}
			ev.ErrorClass = "provider"
			ev.Resources = &notify.Resources{Import: 1, More: 1, Changes: []notify.ResourceChange{{Address: address, Action: "import"}}}
			ev.Source = &notify.Source{Repo: stack, Commit: env, MergeRequest: 3}
		})
	}
	plain := func(kind notify.EventKind) string {
		b, err := notify.FormatSlack(event(kind, "app", "prod", "Alice", "null_resource.x"))
		if err != nil {
			t.Fatal(err)
		}
		return decodeSlack(t, b).Attachments[0].Text
	}
	for _, kind := range append(notify.Events, notify.EventTest) {
		for i, n := range names {
			ev := event(kind, n.stack, n.env, n.display, n.stack+n.display)
			b, err := notify.FormatSlack(ev)
			if err != nil {
				t.Fatal(err)
			}
			a := decodeSlack(t, b).Attachments[0]
			texts := []string{a.Fallback, a.Title, a.Text}
			for _, f := range a.Fields {
				texts = append(texts, f.Title, f.Value)
			}
			for _, s := range texts {
				if strings.ContainsAny(s, "<>\u2028") {
					t.Errorf("%s/%d: unescaped < or >: %q", kind, i, s)
				}
				if strings.Contains(s, "&") && !strings.Contains(s, "&amp;") && !strings.Contains(s, "&lt;") && !strings.Contains(s, "&gt;") {
					t.Errorf("%s/%d: unescaped &: %q", kind, i, s)
				}
			}
			for _, f := range a.Fields {
				if strings.Contains(f.Value, "\n") {
					t.Errorf("%s/%d: field %q breaks a line: %q", kind, i, f.Title, f.Value)
				}
				if f.Title == "Stack" || f.Title == "Env" || f.Title == "Started by" {
					if !strings.HasPrefix(f.Value, "`") || !strings.HasSuffix(f.Value, "`") || strings.Count(f.Value, "`") != 2 {
						t.Errorf("%s/%d: field %q is not one code span: %q", kind, i, f.Title, f.Value)
					}
				}
			}
			// Only Writ's own layout breaks a line: the text has as many
			// lines as it has for plain names, and every backtick pairs.
			if want := strings.Count(plain(kind), "\n"); strings.Count(a.Text, "\n") != want {
				t.Errorf("%s/%d: text breaks a line: %q", kind, i, a.Text)
			}
			if strings.Count(a.Text, "`")%2 != 0 {
				t.Errorf("%s/%d: unpaired backtick: %q", kind, i, a.Text)
			}
		}
	}
}

// A URL that is not an absolute http or https link is left out rather
// than made a link.
func TestSlackTitleLink(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"https://writ.example.com/ui/plans/abc", "https://writ.example.com/ui/plans/abc"},
		{"https://writ.example.com/ui/stack?env=prod&stack=app&view=drift", "https://writ.example.com/ui/stack?env=prod&stack=app&view=drift"},
		{"", ""},
		{"javascript:alert(1)", ""},
		{"/ui/plans/abc", ""},
		{"https://writ.example.com/ui/plans/abc|click", ""},
		{"https://writ.example.com/ui\n/plans", ""},
	} {
		t.Run(tc.url, func(t *testing.T) {
			b, err := notify.FormatSlack(slackEvent(notify.EventApplied, func(ev *notify.Event) { ev.URL = tc.url }))
			if err != nil {
				t.Fatal(err)
			}
			if got := decodeSlack(t, b).Attachments[0].TitleLink; got != tc.want {
				t.Errorf("title_link %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSlackBodySizeCap(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   notify.Event
	}{
		{"stack", slackEvent(notify.EventApplied, func(ev *notify.Event) { ev.Stack = strings.Repeat("a", notify.MaxBodyBytes) })},
		{"display", slackEvent(notify.EventRejected, func(ev *notify.Event) { ev.StartedBy.Display = strings.Repeat("<", notify.MaxBodyBytes/4) })},
		{"summary", notify.Event{Event: notify.EventTest, Summary: strings.Repeat("a", notify.MaxBodyBytes+100)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := notify.FormatSlack(tc.ev); err == nil || !strings.Contains(err.Error(), "exceeds") {
				t.Errorf("FormatSlack did not refuse an oversized body: %v", err)
			}
		})
	}
}

func TestChatMention(t *testing.T) {
	for _, tc := range []struct {
		handle, want string
	}{
		{"U123ABC", "<@U123ABC>"},
		{"@user.name", "@user.name"},
		{"@here", ""},
		{"@CHANNEL", ""},
		{"<!everyone>", ""},
		{"@user\n@all", ""},
		{"@user|https://example.invalid", ""},
	} {
		t.Run(tc.handle, func(t *testing.T) {
			if got := notify.ChatMention(tc.handle); got != tc.want {
				t.Errorf("ChatMention(%q) = %q, want %q", tc.handle, got, tc.want)
			}
		})
	}
}
