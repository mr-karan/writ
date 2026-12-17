package forge

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Writer posts back to a forge with a write token: one comment on a merge
// request or pull request, kept up to date, its labels, and a commit
// status. A GitLab
// or GitHub client made by NewGitLabWriter or NewGitHubWriter is one.
type Writer interface {
	// MergedRequest returns the number of the merged merge request or
	// pull request whose merge made commit sha, 0 when none did.
	MergedRequest(ctx context.Context, projectID, sha string) (int64, error)
	// Comment keeps one comment of the token's user on merge request or
	// pull request number: the first whose body starts with marker. It
	// edits that comment to body, or adds one when there is none. body
	// must start with marker.
	Comment(ctx context.Context, projectID string, number int64, marker, body string) error
	// SetStatus sets a commit status on sha.
	SetStatus(ctx context.Context, projectID, sha string, st Status) error
	// SetLabels makes the labels of merge request or pull request number
	// that start with prefix match want: it adds those it lacks, creating
	// a label the project lacks with its color and description, and
	// removes the rest that start with prefix. It never touches a label
	// without prefix.
	SetLabels(ctx context.Context, projectID string, number int64, prefix string, want []Label) error
}

// StatusState is a commit status's state, in Writ's words.
type StatusState string

const (
	StatusPending StatusState = "pending"
	StatusSuccess StatusState = "success"
	StatusFailed  StatusState = "failed"
)

// Status is one commit status. Context names it, such as
// writ/apply: app@prod: a later status of the same context replaces it.
type Status struct {
	State       StatusState
	Context     string
	Description string
	// TargetURL is the page the status links to, "" for none.
	TargetURL string
}

// MaxCommentBytes bounds a comment's body, under GitHub's limit of 65536
// characters.
const MaxCommentBytes = 60000

// maxStatusDescription is GitHub's bound on a status's description, in
// characters, which GitLab's is above.
const maxStatusDescription = 140

// commentPageSize and maxCommentPages bound the comments a search for
// Writ's own reads: 2000.
const (
	commentPageSize = 50
	maxCommentPages = 40
)

// Retryable reports whether a call that failed with err may work when
// tried again: a rate limit, a forge that failed, or a call that never
// got an answer. A refusal, such as 403 or 404, is not.
func Retryable(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := errors.AsType[*RateLimitError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*TooLargeError](err); ok {
		return false
	}
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Status == 429 || e.Status >= 500
	}
	if errors.Is(err, ErrNotFound) {
		return false
	}
	return true
}

func checkComment(marker, body string) error {
	if marker == "" || !strings.HasPrefix(body, marker) {
		return errors.New("a comment's body must start with its marker")
	}
	if len(body) > MaxCommentBytes {
		return fmt.Errorf("a comment's body is over %d bytes", MaxCommentBytes)
	}
	return nil
}

func statusDescription(d string) string {
	if utf8.RuneCountInString(d) <= maxStatusDescription {
		return d
	}
	return string([]rune(d)[:maxStatusDescription-3]) + "..."
}

// NewGitLabWriter makes a GitLab client that posts back with the write
// token in o.TokenFile: a project or group access token with the api
// scope and at least the Developer role.
func NewGitLabWriter(o GitLabOptions) (*GitLab, error) {
	g, err := NewGitLab(o)
	if err != nil {
		return nil, err
	}
	g.rest.write, g.rest.need = true, "the api scope and at least the Developer role"
	return g, nil
}

func mrPath(projectID string, number int64) string {
	return projectPath(projectID) + "/merge_requests/" + strconv.FormatInt(number, 10)
}

// Merge is the request that merged a commit, the user who merged it,
// and the user who opened it.
type Merge struct {
	Number                              int64
	Branch, Title, URL, UserID, Display string
	AuthorUserID, AuthorDisplay         string
}

type gitLabMergeUser struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Login string `json:"username"`
}

type gitLabMerge struct {
	IID         int64           `json:"iid"`
	State       string          `json:"state"`
	SHA         string          `json:"sha"`
	MergeCommit string          `json:"merge_commit_sha"`
	Squash      string          `json:"squash_commit_sha"`
	Branch      string          `json:"target_branch"`
	Title       string          `json:"title"`
	URL         string          `json:"web_url"`
	Author      gitLabMergeUser `json:"author"`
	MergeUser   gitLabMergeUser `json:"merge_user"`
	MergedBy    gitLabMergeUser `json:"merged_by"`
}

func (m gitLabMerge) merger() gitLabMergeUser {
	if m.MergeUser.ID > 0 {
		return m.MergeUser
	}
	return m.MergedBy
}

// MergedRequest returns the GitLab merge request that made sha.
func (g *GitLab) MergedRequest(ctx context.Context, projectID, sha string) (int64, error) {
	m, err := g.mergedRequest(ctx, projectID, sha)
	return m.IID, err
}

func (g *GitLab) mergedRequest(ctx context.Context, projectID, sha string) (gitLabMerge, error) {
	if !IsSHA(sha) {
		return gitLabMerge{}, fmt.Errorf("commit %q is not a full SHA-1", trunc(sha))
	}
	var mrs []gitLabMerge
	err := g.rest.call(func(tok string) error {
		_, err := g.rest.getJSON(ctx, tok, "read the merge requests of "+Short(sha), projectPath(projectID)+"/repository/commits/"+sha+"/merge_requests", nil, maxDoc, &mrs)
		return err
	})
	if err != nil {
		return gitLabMerge{}, err
	}
	for _, m := range mrs {
		if m.State == "merged" && m.IID > 0 && (m.MergeCommit == sha || m.Squash == sha || m.SHA == sha) {
			return m, nil
		}
	}
	return gitLabMerge{}, nil
}

// MergeOfCommit reads a merge request's detail when the commit
// association lacks the merger or author.
func (g *GitLab) MergeOfCommit(ctx context.Context, projectID, sha string) (Merge, error) {
	m, err := g.mergedRequest(ctx, projectID, sha)
	if err != nil || m.IID == 0 {
		return Merge{}, err
	}
	out := Merge{Number: m.IID, Branch: m.Branch, Title: m.Title, URL: m.URL}
	u, a := m.merger(), m.Author
	if u.ID <= 0 || a.ID <= 0 {
		var detail gitLabMerge
		err = g.rest.call(func(tok string) error {
			_, err := g.rest.getJSON(ctx, tok, "read merge request "+strconv.FormatInt(m.IID, 10), mrPath(projectID, m.IID), nil, maxDoc, &detail)
			return err
		})
		if err != nil {
			setGitLabMergeUsers(&out, u, a)
			return out, err
		}
		if u.ID <= 0 {
			u = detail.merger()
		}
		if a.ID <= 0 {
			a = detail.Author
		}
	}
	setGitLabMergeUsers(&out, u, a)
	return out, nil
}

func setGitLabMergeUsers(out *Merge, merger, author gitLabMergeUser) {
	if merger.ID > 0 {
		out.UserID, out.Display = strconv.FormatInt(merger.ID, 10), cmp.Or(merger.Name, merger.Login)
	}
	if author.ID > 0 {
		out.AuthorUserID, out.AuthorDisplay = strconv.FormatInt(author.ID, 10), cmp.Or(author.Name, author.Login)
	}
}

// Comment finds the token's user, then reads the merge request's notes
// oldest first until it finds that user's note that starts with marker.
func (g *GitLab) Comment(ctx context.Context, projectID string, number int64, marker, body string) error {
	if err := checkComment(marker, body); err != nil {
		return err
	}
	what := "comment on merge request " + strconv.FormatInt(number, 10)
	return g.rest.call(func(tok string) error {
		var me struct {
			ID int64 `json:"id"`
		}
		if _, err := g.rest.getJSON(ctx, tok, "read the write token's user", "/user", nil, maxDoc, &me); err != nil {
			return err
		}
		if me.ID <= 0 {
			return errors.New("read the write token's user: the answer has no id")
		}
		notes := mrPath(projectID, number) + "/notes"
		for page := 1; page <= maxCommentPages; page++ {
			var list []struct {
				ID     int64  `json:"id"`
				Body   string `json:"body"`
				System bool   `json:"system"`
				Author struct {
					ID int64 `json:"id"`
				} `json:"author"`
			}
			q := url.Values{"sort": {"asc"}, "order_by": {"created_at"}, "per_page": {strconv.Itoa(commentPageSize)}, "page": {strconv.Itoa(page)}}
			if _, err := g.rest.getJSON(ctx, tok, what+": read its notes", notes, q, maxDoc, &list); err != nil {
				return err
			}
			for _, n := range list {
				if n.System || n.Author.ID != me.ID || !strings.HasPrefix(n.Body, marker) {
					continue
				}
				if n.Body == body {
					return nil
				}
				var out struct{}
				_, err := g.rest.callJSON(ctx, tok, what+": edit note "+strconv.FormatInt(n.ID, 10), "PUT", notes+"/"+strconv.FormatInt(n.ID, 10), nil, map[string]string{"body": body}, maxDoc, &out)
				return err
			}
			if len(list) < commentPageSize {
				var out struct{}
				_, err := g.rest.callJSON(ctx, tok, what+": add a note", "POST", notes, nil, map[string]string{"body": body}, maxDoc, &out)
				return err
			}
		}
		return fmt.Errorf("%s: it has over %d notes, so writ serve did not look for its own", what, commentPageSize*maxCommentPages)
	})
}

// gitlabStates are GitLab's names of the states.
var gitlabStates = map[StatusState]string{StatusPending: "pending", StatusSuccess: "success", StatusFailed: "failed"}

// SetStatus posts a commit status: one call. GitLab names it by the
// context.
func (g *GitLab) SetStatus(ctx context.Context, projectID, sha string, st Status) error {
	if !IsSHA(sha) {
		return fmt.Errorf("commit %q is not a full SHA-1", trunc(sha))
	}
	state, ok := gitlabStates[st.State]
	if !ok {
		return fmt.Errorf("commit status state %q is not one Writ sets", st.State)
	}
	body := map[string]string{"state": state, "name": st.Context, "description": statusDescription(st.Description)}
	if st.TargetURL != "" {
		body["target_url"] = st.TargetURL
	}
	return g.rest.call(func(tok string) error {
		var out struct{}
		_, err := g.rest.callJSON(ctx, tok, "set status "+st.Context+" on "+Short(sha), "POST", projectPath(projectID)+"/statuses/"+sha, nil, body, maxDoc, &out)
		return err
	})
}

// NewGitHubWriter makes a GitHub client that posts back with the write
// token in o.TokenFile: a fine-grained token with Commit statuses: write
// and Pull requests: write.
func NewGitHubWriter(o GitHubOptions) (*GitHub, error) {
	g, err := NewGitHub(o)
	if err != nil {
		return nil, err
	}
	g.rest.write, g.rest.need = true, "Commit statuses: write and Pull requests: write on the repository"
	return g, nil
}

type githubMergeUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

type githubMerge struct {
	Number      int64   `json:"number"`
	MergedAt    *string `json:"merged_at"`
	MergeCommit string  `json:"merge_commit_sha"`
	Head        struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Title    string          `json:"title"`
	URL      string          `json:"html_url"`
	User     githubMergeUser `json:"user"`
	MergedBy githubMergeUser `json:"merged_by"`
}

// MergedRequest returns the GitHub pull request that made sha.
func (g *GitHub) MergedRequest(ctx context.Context, projectID, sha string) (int64, error) {
	p, err := g.mergedPull(ctx, projectID, sha)
	return p.Number, err
}

func (g *GitHub) mergedPull(ctx context.Context, projectID, sha string) (githubMerge, error) {
	if !IsSHA(sha) {
		return githubMerge{}, fmt.Errorf("commit %q is not a full SHA-1", trunc(sha))
	}
	var pulls []githubMerge
	err := g.rest.call(func(tok string) error {
		_, err := g.rest.getJSON(ctx, tok, "read the pull requests of "+Short(sha), repoPath(projectID)+"/commits/"+sha+"/pulls", nil, maxDoc, &pulls)
		return err
	})
	if err != nil {
		return githubMerge{}, err
	}
	for _, p := range pulls {
		if p.MergedAt != nil && p.Number > 0 && (p.MergeCommit == sha || p.Head.SHA == sha) {
			return p, nil
		}
	}
	return githubMerge{}, nil
}

// MergeOfCommit reads the full pull request when the commit's list of
// pull requests lacks the merger or author.
func (g *GitHub) MergeOfCommit(ctx context.Context, projectID, sha string) (Merge, error) {
	p, err := g.mergedPull(ctx, projectID, sha)
	if err != nil || p.Number == 0 {
		return Merge{}, err
	}
	out := Merge{Number: p.Number, Branch: p.Base.Ref, Title: p.Title, URL: p.URL}
	if p.MergedBy.ID <= 0 || p.User.ID <= 0 {
		var detail githubMerge
		n := strconv.FormatInt(p.Number, 10)
		err = g.rest.call(func(tok string) error {
			_, err := g.rest.getJSON(ctx, tok, "read pull request "+n, repoPath(projectID)+"/pulls/"+n, nil, maxDoc, &detail)
			return err
		})
		if err != nil {
			setGitHubMergeUsers(&out, p.MergedBy, p.User)
			return out, err
		}
		if p.MergedBy.ID <= 0 {
			p.MergedBy = detail.MergedBy
		}
		if p.User.ID <= 0 {
			p.User = detail.User
		}
	}
	setGitHubMergeUsers(&out, p.MergedBy, p.User)
	return out, nil
}

func setGitHubMergeUsers(out *Merge, merger, author githubMergeUser) {
	if merger.ID > 0 {
		out.UserID, out.Display = strconv.FormatInt(merger.ID, 10), merger.Login
	}
	if author.ID > 0 {
		out.AuthorUserID, out.AuthorDisplay = strconv.FormatInt(author.ID, 10), author.Login
	}
}

// Comment finds the token's user, then reads the pull request's comments
// oldest first until it finds that user's comment that starts with
// marker.
func (g *GitHub) Comment(ctx context.Context, projectID string, number int64, marker, body string) error {
	if err := checkComment(marker, body); err != nil {
		return err
	}
	what := "comment on pull request " + strconv.FormatInt(number, 10)
	return g.rest.call(func(tok string) error {
		var me struct {
			ID int64 `json:"id"`
		}
		if _, err := g.rest.getJSON(ctx, tok, "read the write token's user", "/user", nil, maxDoc, &me); err != nil {
			return err
		}
		if me.ID <= 0 {
			return errors.New("read the write token's user: the answer has no id")
		}
		comments := repoPath(projectID) + "/issues/" + strconv.FormatInt(number, 10) + "/comments"
		for page := 1; page <= maxCommentPages; page++ {
			var list []struct {
				ID   int64  `json:"id"`
				Body string `json:"body"`
				User struct {
					ID int64 `json:"id"`
				} `json:"user"`
			}
			q := url.Values{"per_page": {strconv.Itoa(commentPageSize)}, "page": {strconv.Itoa(page)}}
			if _, err := g.rest.getJSON(ctx, tok, what+": read its comments", comments, q, maxDoc, &list); err != nil {
				return err
			}
			for _, c := range list {
				if c.User.ID != me.ID || !strings.HasPrefix(c.Body, marker) {
					continue
				}
				if c.Body == body {
					return nil
				}
				var out struct{}
				_, err := g.rest.callJSON(ctx, tok, what+": edit comment "+strconv.FormatInt(c.ID, 10), "PATCH", repoPath(projectID)+"/issues/comments/"+strconv.FormatInt(c.ID, 10), nil, map[string]string{"body": body}, maxDoc, &out)
				return err
			}
			if len(list) < commentPageSize {
				var out struct{}
				_, err := g.rest.callJSON(ctx, tok, what+": add a comment", "POST", comments, nil, map[string]string{"body": body}, maxDoc, &out)
				return err
			}
		}
		return fmt.Errorf("%s: it has over %d comments, so writ serve did not look for its own", what, commentPageSize*maxCommentPages)
	})
}

// githubStates are GitHub's names of the states.
var githubStates = map[StatusState]string{StatusPending: "pending", StatusSuccess: "success", StatusFailed: "failure"}

// SetStatus posts a commit status: one call. It is a commit status, not a
// check run, which only a GitHub App may create.
func (g *GitHub) SetStatus(ctx context.Context, projectID, sha string, st Status) error {
	if !IsSHA(sha) {
		return fmt.Errorf("commit %q is not a full SHA-1", trunc(sha))
	}
	state, ok := githubStates[st.State]
	if !ok {
		return fmt.Errorf("commit status state %q is not one Writ sets", st.State)
	}
	body := map[string]string{"state": state, "context": st.Context, "description": statusDescription(st.Description)}
	if st.TargetURL != "" {
		body["target_url"] = st.TargetURL
	}
	return g.rest.call(func(tok string) error {
		var out struct{}
		_, err := g.rest.callJSON(ctx, tok, "set status "+st.Context+" on "+Short(sha), "POST", repoPath(projectID)+"/statuses/"+sha, nil, body, maxDoc, &out)
		return err
	})
}
