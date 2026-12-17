package forgetest

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
)

// The write side of the stand-ins: the token's user, a merge request's
// notes or a pull request's comments, commit statuses, and the merge
// requests or pull requests of a commit, with the shapes of GitLab's API
// documentation (docs.gitlab.com/api/users, /api/notes,
// /api/commits#set-the-pipeline-status-of-a-commit, and
// /api/commits#list-merge-requests-associated-with-a-commit, read
// 2026-12-03) and GitHub's (docs.github.com/rest/users/users,
// /rest/issues/comments, /rest/commits/statuses, and
// /rest/commits/commits#list-pull-requests-associated-with-a-commit, read
// 2026-12-03). Labels follow docs.gitlab.com/api/labels and
// /api/merge_requests#update-a-merge-request, and
// docs.github.com/rest/issues/labels, read 2026-12-11. Only the write
// token may write, and it is a user of its own, BotID.

// BotID is the id of the write token's user.
const BotID = 9001

// Note is one comment on a merge request or pull request.
type Note struct {
	ID     int64
	Author int64
	Body   string
}

// Status is one commit status a stand-in was sent, in the forge's words.
type Status struct {
	SHA, State, Context, Description, TargetURL string
}

// MergeUser is a user on a merged merge request or pull request.
type MergeUser struct {
	ID    int64
	Name  string
	Login string
}

// MergeInfo describes a merged merge request or pull request for MergeWith.
type MergeInfo struct {
	Number            int64
	MergeCommit, Head string
	Title             string
	Author, Merger    MergeUser
	// ListMerger puts the merger on the commit association list response so
	// MergeOfCommit needs no second call.
	ListMerger bool
}

// merged is a merged merge request or pull request.
type merged struct {
	number            int64
	mergeCommit, head string
	title             string
	author, merger    MergeUser
	listMerger        bool
}

// writes is what a stand-in keeps of the write side.
type writes struct {
	writeToken string
	nextNote   int64
	// notes are by project id and number.
	notes    map[string][]*Note
	statuses []Status
	merges   map[string][]merged
	// requestLabels are a merge request's or pull request's labels, by
	// project id and number, and labels a project's, by project id.
	requestLabels map[string][]string
	labels        map[string][]Label
	// failing is how many writes from now answer failStatus, and
	// failingLabels how many label writes answer failLabelStatus.
	failing, failStatus            int
	failingLabels, failLabelStatus int
}

// SetWriteToken makes token the write token, whose user is BotID. Only
// it may write.
func (g *host) SetWriteToken(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.writeToken = token
}

// FailWrites makes the next n calls that write answer status.
func (g *host) FailWrites(n, status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failing, g.failStatus = n, status
}

// FailLabels makes the next n calls that write labels answer status:
// those that create a label or change a merge request's or pull
// request's labels. Other writes go through.
func (g *host) FailLabels(n, status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failingLabels, g.failLabelStatus = n, status
}

// failLabelWrite answers a label write that FailLabels set up to fail,
// and reports whether it did.
func (g *host) failLabelWrite(w http.ResponseWriter) bool {
	if g.failingLabels <= 0 {
		return false
	}
	g.failingLabels--
	writeJSON(w, g.failLabelStatus, map[string]string{"message": "the stand-in fails this label write"})
	return true
}

// AddNote adds a comment by author to number of a project, as another
// user writes one.
func (g *host) AddNote(projectID int, number int64, author int64, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.addNote(strconv.Itoa(projectID), number, author, body)
}

func (g *host) addNote(project string, number, author int64, body string) *Note {
	if g.notes == nil {
		g.notes = map[string][]*Note{}
	}
	g.nextNote++
	n := &Note{ID: 500 + g.nextNote, Author: author, Body: body}
	k := project + "/" + strconv.FormatInt(number, 10)
	g.notes[k] = append(g.notes[k], n)
	return n
}

// Notes returns the comments on number of a project, oldest first.
func (g *host) Notes(projectID int, number int64) []Note {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Note
	for _, n := range g.notes[strconv.Itoa(projectID)+"/"+strconv.FormatInt(number, 10)] {
		out = append(out, *n)
	}
	return out
}

// Statuses returns the commit statuses sent, oldest first.
func (g *host) Statuses() []Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Status(nil), g.statuses...)
}

// Merge records that number of a project was merged as mergeCommit, from
// a branch whose head was head, with default author Alice (1001) and
// merger Carol (2002).
func (g *host) Merge(projectID int, number int64, mergeCommit, head string) {
	g.MergeWith(projectID, MergeInfo{
		Number:      number,
		MergeCommit: mergeCommit,
		Head:        head,
		Title:       "Update network",
		Author:      MergeUser{ID: 1001, Name: "Alice", Login: "alice"},
		Merger:      MergeUser{ID: 2002, Name: "Carol", Login: "carol"},
	})
}

// MergeWith records a merged merge request or pull request with explicit
// metadata.
func (g *host) MergeWith(projectID int, m MergeInfo) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.merges == nil {
		g.merges = map[string][]merged{}
	}
	k := strconv.Itoa(projectID)
	g.merges[k] = append(g.merges[k], merged{
		number:      m.Number,
		mergeCommit: m.MergeCommit,
		head:        m.Head,
		title:       m.Title,
		author:      m.Author,
		merger:      m.Merger,
		listMerger:  m.ListMerger,
	})
}

// Label is a project's or repository's label, with the color as the
// forge's API takes it: #RRGGBB on GitLab, RRGGBB on GitHub.
type Label struct {
	Name, Color, Description string
}

// LabelRequest sets the labels of number of a project, as a person sets
// them.
func (g *host) LabelRequest(projectID int, number int64, names ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.requestLabels == nil {
		g.requestLabels = map[string][]string{}
	}
	g.requestLabels[strconv.Itoa(projectID)+"/"+strconv.FormatInt(number, 10)] = names
}

// RequestLabels returns the labels of number of a project, sorted.
func (g *host) RequestLabels(projectID int, number int64) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Sorted(slices.Values(g.requestLabels[strconv.Itoa(projectID)+"/"+strconv.FormatInt(number, 10)]))
}

// AddLabel adds a label to a project, as an admin creates one.
func (g *host) AddLabel(projectID int, l Label) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.addLabel(strconv.Itoa(projectID), l)
}

func (g *host) addLabel(project string, l Label) {
	if g.labels == nil {
		g.labels = map[string][]Label{}
	}
	g.labels[project] = append(g.labels[project], l)
}

// Labels returns a project's labels, oldest first.
func (g *host) Labels(projectID int) []Label {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.labels[strconv.Itoa(projectID)])
}

func (g *host) label(project, name string) (Label, bool) {
	i := slices.IndexFunc(g.labels[project], func(l Label) bool { return l.Name == name })
	if i < 0 {
		return Label{}, false
	}
	return g.labels[project][i], true
}

// addRequestLabels adds names to the labels of a merge request or pull
// request, each once.
func (g *host) addRequestLabels(key string, names []string) {
	if g.requestLabels == nil {
		g.requestLabels = map[string][]string{}
	}
	for _, n := range names {
		if !slices.Contains(g.requestLabels[key], n) {
			g.requestLabels[key] = append(g.requestLabels[key], n)
		}
	}
}

// writer reports whether a request carries the write token.
func (g *host) writer(token string) bool { return g.writeToken != "" && token == g.writeToken }

// failWrite answers a write that FailWrites set up to fail, and reports
// whether it did.
func (g *host) failWrite(w http.ResponseWriter) bool {
	if g.failing <= 0 {
		return false
	}
	g.failing--
	writeJSON(w, g.failStatus, map[string]string{"message": "the stand-in fails this write"})
	return true
}

// page is one page of a listing, numbered from 1, as ?page= and
// ?per_page= ask.
func page[T any](all []T, r *http.Request) []T {
	q := r.URL.Query()
	size, _ := strconv.Atoi(q.Get("per_page"))
	if size <= 0 {
		size = 20
	}
	n, _ := strconv.Atoi(q.Get("page"))
	if n <= 0 {
		n = 1
	}
	start := min((n-1)*size, len(all))
	return all[start:min(start+size, len(all))]
}

// readBody decodes a request's JSON body into v.
func readBody(r *http.Request, v any) bool {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	return err == nil && json.Unmarshal(b, v) == nil
}
