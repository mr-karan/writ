package forge_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/forge/forgetest"
)

const writeToken = "write-token-forgetest-0123456789"

// writeHost is a stand-in with the calls the write tests make of it.
type writeHost interface {
	AddProject(id int, path, defaultBranch string)
	Commit(projectID int, branch string, files map[string]forgetest.File) string
	SetWriteToken(token string)
	FailWrites(n, status int)
	AddNote(projectID int, number int64, author int64, body string)
	Notes(projectID int, number int64) []forgetest.Note
	Statuses() []forgetest.Status
	Merge(projectID int, number int64, mergeCommit, head string)
	Calls() []string
}

// writers are the forges' write clients, each against its stand-in, and
// the forge's name of a failed status.
func writers(t *testing.T) []struct {
	name   string
	host   writeHost
	writer func(tok string) forge.Writer
	failed string
} {
	gl := forgetest.New(t, "glpat-read")
	gh := forgetest.NewGitHub(t, ghToken)
	return []struct {
		name   string
		host   writeHost
		writer func(tok string) forge.Writer
		failed string
	}{
		{"gitlab", gl, func(tok string) forge.Writer {
			w, err := forge.NewGitLabWriter(forge.GitLabOptions{URL: gl.URL, TokenFile: tokenFile(t, tok)})
			if err != nil {
				t.Fatal(err)
			}
			return w
		}, "failed"},
		{"github", gh, func(tok string) forge.Writer {
			w, err := forge.NewGitHubWriter(forge.GitHubOptions{URL: gh.URL, TokenFile: tokenFile(t, tok)})
			if err != nil {
				t.Fatal(err)
			}
			return w
		}, "failure"},
	}
}

func TestWriterComment(t *testing.T) {
	ctx := context.Background()
	const marker = "<!-- writ:plans -->"
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			tc.host.AddProject(4242, "acme/infra", "main")
			tc.host.SetWriteToken(writeToken)
			w := tc.writer(writeToken)
			// Another user's comment that copies the marker is not Writ's.
			tc.host.AddNote(4242, 42, 1001, marker+"\nnot from Writ")
			if err := w.Comment(ctx, "4242", 42, marker, marker+"\nfirst"); err != nil {
				t.Fatal(err)
			}
			if err := w.Comment(ctx, "4242", 42, marker, marker+"\nsecond"); err != nil {
				t.Fatal(err)
			}
			tc.host.Calls()
			if err := w.Comment(ctx, "4242", 42, marker, marker+"\nsecond"); err != nil {
				t.Fatal(err)
			}
			for _, c := range tc.host.Calls() {
				if !strings.HasPrefix(c, "GET ") {
					t.Errorf("a comment that has the body already was written again: %s", c)
				}
			}
			notes := tc.host.Notes(4242, 42)
			if len(notes) != 2 || notes[0].Body != marker+"\nnot from Writ" || notes[1].Author != forgetest.BotID || notes[1].Body != marker+"\nsecond" {
				t.Fatalf("notes %+v", notes)
			}
			if err := w.Comment(ctx, "4242", 42, marker, "no marker"); err == nil {
				t.Error("a body without its marker was posted")
			}
			if err := w.Comment(ctx, "4242", 42, marker, marker+strings.Repeat("x", forge.MaxCommentBytes)); err == nil {
				t.Error("a body over MaxCommentBytes was posted")
			}
		})
	}
}

func TestWriterStatus(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			tc.host.AddProject(4242, "acme/infra", "main")
			tc.host.SetWriteToken(writeToken)
			sha := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "x"}})
			w := tc.writer(writeToken)
			long := strings.Repeat("é", 200)
			for _, st := range []forge.Status{
				{State: forge.StatusPending, Context: "writ/apply: app@prod", Description: "Applying", TargetURL: "https://writ.example.com/ui/runs/X"},
				{State: forge.StatusSuccess, Context: "writ/apply: app@prod", Description: "Applied"},
				{State: forge.StatusFailed, Context: "writ/apply: app@prod", Description: long},
			} {
				if err := w.SetStatus(ctx, "4242", sha, st); err != nil {
					t.Fatal(err)
				}
			}
			got := tc.host.Statuses()
			want := []forgetest.Status{
				{SHA: sha, State: "pending", Context: "writ/apply: app@prod", Description: "Applying", TargetURL: "https://writ.example.com/ui/runs/X"},
				{SHA: sha, State: "success", Context: "writ/apply: app@prod", Description: "Applied"},
				{SHA: sha, State: tc.failed, Context: "writ/apply: app@prod", Description: strings.Repeat("é", 137) + "..."},
			}
			if !slices.Equal(got, want) {
				t.Fatalf("statuses\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestWriterMergedRequest(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			tc.host.AddProject(4242, "acme/infra", "main")
			tc.host.SetWriteToken(writeToken)
			head := tc.host.Commit(4242, "add-subnet-d", map[string]forgetest.File{"a.tf": {Content: "x"}})
			merge := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "x"}})
			other := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "y"}})
			tc.host.Merge(4242, 42, merge, head)
			w := tc.writer(writeToken)
			for _, c := range []struct {
				sha  string
				want int64
			}{{merge, 42}, {head, 42}, {other, 0}} {
				got, err := w.MergedRequest(ctx, "4242", c.sha)
				if err != nil || got != c.want {
					t.Errorf("MergedRequest(%s) = %d, %v; want %d", c.sha[:8], got, err, c.want)
				}
			}
		})
	}
}

func TestWriterFailures(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			tc.host.AddProject(4242, "acme/infra", "main")
			tc.host.SetWriteToken(writeToken)
			sha := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "x"}})
			st := forge.Status{State: forge.StatusSuccess, Context: "writ/apply: app@prod", Description: "Applied"}

			tc.host.FailWrites(1, 502)
			err := tc.writer(writeToken).SetStatus(ctx, "4242", sha, st)
			if err == nil || !forge.Retryable(err) || !strings.Contains(err.Error(), "502") {
				t.Errorf("a 502: %v, retryable %v", err, forge.Retryable(err))
			}
			// The read token may not write: a 403, which no retry mends.
			err = tc.writer("glpat-read").SetStatus(ctx, "4242", sha, st)
			if tc.name == "github" {
				err = tc.writer(ghToken).SetStatus(ctx, "4242", sha, st)
			}
			if err == nil || forge.Retryable(err) || !strings.Contains(err.Error(), "the token needs") {
				t.Errorf("the read token: %v", err)
			}
			err = tc.writer("wrong-token-value").Comment(ctx, "4242", 42, "<!-- m -->", "<!-- m -->")
			if fe, ok := errors.AsType[*forge.Error](err); !ok || fe.Status != 401 || !strings.Contains(err.Error(), "write_token_file") || strings.Contains(err.Error(), "wrong-token-value") {
				t.Errorf("a wrong token: %v", err)
			}
			if len(tc.host.Statuses()) != 0 {
				t.Errorf("statuses %+v", tc.host.Statuses())
			}
		})
	}
}

func TestMergeOfCommitWithReadToken(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			tc.host.AddProject(4242, "example/infra", "main")
			head := tc.host.Commit(4242, "topic", map[string]forgetest.File{"a.tf": {Content: "old"}})
			merge := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "new"}})
			tc.host.Merge(4242, 42, merge, head)
			var reader interface {
				MergeOfCommit(context.Context, string, string) (forge.Merge, error)
			}
			if tc.name == "gitlab" {
				f := tc.host.(*forgetest.GitLab)
				c, err := forge.NewGitLab(forge.GitLabOptions{URL: f.URL, TokenFile: tokenFile(t, f.Token)})
				if err != nil {
					t.Fatal(err)
				}
				reader = c
			} else {
				f := tc.host.(*forgetest.GitHub)
				c, err := forge.NewGitHub(forge.GitHubOptions{URL: f.URL, TokenFile: tokenFile(t, f.Token)})
				if err != nil {
					t.Fatal(err)
				}
				reader = c
			}
			got, err := reader.MergeOfCommit(ctx, "4242", merge)
			if err != nil || got.Number != 42 || got.Branch != "main" || got.Title != "Update network" ||
				got.UserID != "2002" || !strings.EqualFold(got.Display, "carol") ||
				got.AuthorUserID != "1001" || !strings.EqualFold(got.AuthorDisplay, "alice") ||
				!strings.HasSuffix(got.URL, "/42") {
				t.Fatalf("merge = %+v, %v", got, err)
			}
		})
	}
}

func TestMergeOfCommitAuthorAndCalls(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			tc.host.AddProject(4242, "example/infra", "main")
			head1 := tc.host.Commit(4242, "topic1", map[string]forgetest.File{"a.tf": {Content: "1"}})
			merge1 := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "1"}})
			head2 := tc.host.Commit(4242, "topic2", map[string]forgetest.File{"a.tf": {Content: "2"}})
			merge2 := tc.host.Commit(4242, "main", map[string]forgetest.File{"a.tf": {Content: "2"}})

			var reader interface {
				MergeOfCommit(context.Context, string, string) (forge.Merge, error)
			}
			var mergeWith func(int, forgetest.MergeInfo)
			if tc.name == "gitlab" {
				f := tc.host.(*forgetest.GitLab)
				c, err := forge.NewGitLab(forge.GitLabOptions{URL: f.URL, TokenFile: tokenFile(t, f.Token)})
				if err != nil {
					t.Fatal(err)
				}
				reader, mergeWith = c, f.MergeWith
			} else {
				f := tc.host.(*forgetest.GitHub)
				c, err := forge.NewGitHub(forge.GitHubOptions{URL: f.URL, TokenFile: tokenFile(t, f.Token)})
				if err != nil {
					t.Fatal(err)
				}
				reader, mergeWith = c, f.MergeWith
			}

			// When the list endpoint already returns both merger and author,
			// MergeOfCommit makes no second API call.
			mergeWith(4242, forgetest.MergeInfo{
				Number: 51, MergeCommit: merge1, Head: head1, Title: "List has both",
				Author:     forgetest.MergeUser{ID: 1001, Name: "Alice", Login: "alice"},
				Merger:     forgetest.MergeUser{ID: 2002, Name: "Carol", Login: "carol"},
				ListMerger: true,
			})
			tc.host.Calls()
			got, err := reader.MergeOfCommit(ctx, "4242", merge1)
			calls := tc.host.Calls()
			if err != nil || got.AuthorUserID != "1001" || !strings.EqualFold(got.AuthorDisplay, "alice") ||
				got.UserID != "2002" || !strings.EqualFold(got.Display, "carol") {
				t.Fatalf("merge with list merger = %+v, %v", got, err)
			}
			if len(calls) != 1 {
				t.Errorf("MergeOfCommit made %d calls %q, want 1 when list response already has merger and author", len(calls), calls)
			}

			// When the list endpoint has author and lacks merger, MergeOfCommit
			// reads the detail once and keeps both users.
			mergeWith(4242, forgetest.MergeInfo{
				Number: 52, MergeCommit: merge2, Head: head2, Title: "Detail adds merger",
				Author: forgetest.MergeUser{ID: 3003, Name: "Bob", Login: "bob"},
				Merger: forgetest.MergeUser{ID: 2002, Name: "Carol", Login: "carol"},
			})
			tc.host.Calls()
			got, err = reader.MergeOfCommit(ctx, "4242", merge2)
			calls = tc.host.Calls()
			if err != nil || got.AuthorUserID != "3003" || !strings.EqualFold(got.AuthorDisplay, "bob") ||
				got.UserID != "2002" || !strings.EqualFold(got.Display, "carol") {
				t.Fatalf("merge with detail merger = %+v, %v", got, err)
			}
			if len(calls) != 2 {
				t.Errorf("MergeOfCommit made %d calls %q, want 2 when list response lacks merger", len(calls), calls)
			}
		})
	}
}
