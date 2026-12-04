package notify

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type receiveChat func(*http.Request) (*http.Response, error)

func (f receiveChat) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestChatGroupsPlansByMergeRequestOrCommit(t *testing.T) {
	for _, tc := range []struct {
		name, reviewer, merger, mentions string
	}{
		{"Slack", "UAPPROVER", "UMERGER", "<@UMERGER> <@UAPPROVER>"},
		{"Mattermost", "@reviewer", "@merger", "@merger @reviewer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				received := make(chan slackMessage, 16)
				d := New(Options{Targets: []Target{{
					Kind: KindSlack, URL: "http://localhost",
					Events:           []EventKind{EventReadyToApply, EventApprovalNeeded, EventApplied},
					ApprovalMentions: []string{tc.reviewer, tc.reviewer},
					Mentions:         map[string]string{"forge/user/42": tc.merger},
				}}})
				defer d.Close()
				d.client.Transport = receiveChat(func(r *http.Request) (*http.Response, error) {
					var msg slackMessage
					defer r.Body.Close()
					if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
						return nil, err
					}
					received <- msg
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
				})
				merge := &Source{Repo: "infra", Commit: "a", Forge: "gitlab", MergeRequest: 42,
					MergeRequestTitle: "Update network", MergeRequestURL: "https://git.example.com/infra/-/merge_requests/42"}
				waiting := Event{ID: "p1", Event: EventApprovalNeeded, Source: merge, Stack: "cache", Env: "prod",
					Counts: &Counts{Need: 2}, Resources: &Resources{Import: 7},
					ApplyBlocked: "This plan has 0 of the 2 approvals its rules need. Get the remaining approvals."}
				d.Emit(waiting)
				d.Emit(waiting)
				d.Emit(Event{Event: EventApplied, Stack: "db", Env: "prod", MergedBy: &Actor{Person: "forge/user/42"}})
				synctest.Wait()
				if len(received) != 1 {
					t.Fatalf("received %d messages before the debounce", len(received))
				}
				if msg := <-received; msg.Attachments[0].Title != "Apply succeeded" || msg.Text != "" {
					t.Fatalf("unexpected immediate message %+v", msg)
				}

				time.Sleep(59 * time.Second)
				next := *merge
				next.Commit = "b"
				d.Emit(Event{Event: EventReadyToApply, Source: &next, Stack: "network", Env: "prod",
					Resources: &Resources{Create: 2}, MergedBy: &Actor{Person: "forge/user/42"}})
				other := *merge
				other.Repo = "other"
				d.Emit(Event{Event: EventReadyToApply, Source: &other, Stack: "web", Env: "prod", Resources: &Resources{Update: 1}})
				commit := &Source{Repo: "infra", Commit: "c"}
				for _, env := range []string{"prod", "staging"} {
					d.Emit(Event{Event: EventReadyToApply, Source: commit, Stack: "dns", Env: env, Resources: &Resources{Create: 1}})
				}
				synctest.Wait()
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if len(received) != 0 {
					t.Fatalf("received %d messages before the last event's debounce", len(received))
				}
				time.Sleep(58 * time.Second)
				synctest.Wait()
				if len(received) != 3 {
					t.Fatalf("received %d batches, want 3", len(received))
				}
				checks := map[string]struct{ text, mentions string }{
					"!42 Update network: 2 stacks planned in prod": {
						"• `cache`: imports 7 existing objects · This plan has 0 of the 2 approvals its rules need. Get the remaining approvals.\n• `network`: adds 2 · ready to apply", tc.mentions},
					"Plan ready to apply": {"Changes 1.", ""},
					"1 stack ready to apply across 2 environments": {
						"• `dns@prod`: adds 1\n• `dns@staging`: adds 1", ""},
				}
				for range 3 {
					msg := <-received
					a := msg.Attachments[0]
					want, ok := checks[a.Title]
					if !ok || a.Text != want.text || msg.Text != want.mentions {
						t.Fatalf("unexpected message %+v, mentions %q", a, msg.Text)
					}
					delete(checks, a.Title)
					t.Logf("%s\n%s", a.Title, a.Text)
				}
			})
		})
	}
}
