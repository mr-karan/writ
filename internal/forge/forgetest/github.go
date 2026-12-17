package forgetest

import (
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// GitHub is a running stand-in for GitHub's REST API, as GitHub
// Enterprise Server serves it under /api/v3/: the repository, ref, Git
// commit, Git tree, compare, and raw Git blob endpoints that writ serve
// reads, with the response shapes of GitHub's REST API documentation
// (docs.github.com/rest/repos/repos, /rest/git/refs, /rest/git/commits,
// /rest/git/trees, /rest/git/blobs, and /rest/commits/commits, read
// 2026-11-22). A repository is read by OWNER/REPO under /repos/ and by id
// under /repositories/. A repository the token may not see answers 404,
// as GitHub answers.
type GitHub struct {
	URL string
	// Token is the one token it accepts, as Authorization: Bearer.
	Token string
	*host
	// trees maps each tree id the stand-in sent to its commit and
	// directory.
	trees map[string]treeRef
	// pulls maps a repository's id and a pull request's number to the id
	// of the repository its head is in.
	pulls map[string]int
	// limited is how many calls from now answer 429 with Retry-After of
	// retryAfter seconds, as GitHub's secondary rate limit answers.
	limited, retryAfter int
}

// Limit makes the next n calls answer 429, Retry-After retryAfter
// seconds.
func (g *GitHub) Limit(n, retryAfter int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.limited, g.retryAfter = n, retryAfter
}

type treeRef struct {
	project      *project
	commit, path string
}

// NewGitHub starts a GitHub stand-in that accepts token, and stops it
// when the test ends. Its URL is the instance's; the API is at
// URL/api/v3.
func NewGitHub(t testing.TB, token string) *GitHub {
	g := GitHubHandler(token)
	mux := http.NewServeMux()
	mux.Handle("/api/v3/", g)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	g.URL = srv.URL
	return g
}

// GitHubHandler makes a GitHub stand-in to mount under /api/v3/ on
// another test server, such as an OIDC issuer's, as GitHub Enterprise
// Server serves both from one host. The caller sets URL.
func GitHubHandler(token string) *GitHub {
	return &GitHub{Token: token, host: newHost(), trees: map[string]treeRef{}, pulls: map[string]int{}}
}

// AddPull adds pull request number of a repository, whose head is in the
// repository headRepo: the repository's own id, or a fork's.
func (g *GitHub) AddPull(projectID, number, headRepo int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pulls[strconv.Itoa(projectID)+"/"+strconv.Itoa(number)] = headRepo
}

// ServeHTTP answers the API's calls.
func (g *GitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, r.Method+" "+r.URL.EscapedPath())
	if g.limited > 0 {
		g.limited--
		w.Header().Set("Retry-After", strconv.Itoa(g.retryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"message": "You have exceeded a secondary rate limit."})
		return
	}
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	writer := g.writer(tok)
	if tok != g.Token && !writer {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials", "documentation_url": "https://docs.github.com/rest"})
		return
	}
	notFound := func() {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found", "documentation_url": "https://docs.github.com/rest"})
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/api/v3/"), "/")
	if len(parts) == 1 && parts[0] == "user" && r.Method == http.MethodGet {
		id, login := 77, "writ-reader"
		if writer {
			id, login = BotID, "writ-bot"
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "login": login, "type": "User"})
		return
	}
	if r.Method != http.MethodGet {
		if !writer {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Resource not accessible by personal access token", "documentation_url": "https://docs.github.com/rest"})
			return
		}
		if g.failWrite(w) {
			return
		}
	}
	if len(parts) < 2 {
		notFound()
		return
	}
	var p *project
	var rest []string
	switch {
	case parts[0] == "repos" && len(parts) == 3:
		full, _ := url.PathUnescape(parts[1] + "/" + parts[2])
		for _, q := range g.projects {
			if strings.EqualFold(q.path, full) {
				p = q
			}
		}
	case parts[0] == "repositories":
		p, rest = g.projects[parts[1]], parts[2:]
	}
	if p == nil {
		notFound()
		return
	}
	if r.Method != http.MethodGet || len(rest) >= 3 && (rest[0] == "issues" || rest[0] == "commits") || len(rest) == 2 && rest[0] == "labels" {
		g.write(w, r, p, rest)
		return
	}
	switch {
	case len(rest) == 0:
		writeJSON(w, http.StatusOK, map[string]any{
			"id": p.id, "node_id": "R_kgDO" + strconv.Itoa(p.id), "name": p.path[strings.LastIndexByte(p.path, '/')+1:], "full_name": p.path,
			"private": true, "html_url": g.URL + "/" + p.path, "default_branch": p.defaultBranch,
			"clone_url": g.URL + "/" + p.path + ".git", "visibility": "private", "archived": false,
		})
	case len(rest) >= 3 && rest[0] == "git" && rest[1] == "ref":
		// A branch is kept by its name, and any other ref, such as a pull
		// request's refs/pull/42/merge, by its full name.
		ref, _ := url.PathUnescape(strings.Join(rest[2:], "/"))
		key, isBranch := strings.CutPrefix(ref, "heads/")
		if !isBranch {
			key = "refs/" + ref
		}
		sha, ok := p.branches[key]
		if !ok {
			notFound()
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ref": "refs/" + ref, "node_id": "REF_x", "url": g.URL + "/api/v3/repos/" + p.path + "/git/refs/" + ref,
			"object": map[string]any{"sha": sha, "type": "commit", "url": g.URL + "/api/v3/repos/" + p.path + "/git/commits/" + sha},
		})
	case len(rest) == 3 && rest[0] == "git" && rest[1] == "commits":
		if _, ok := p.commits[rest[2]]; !ok {
			notFound()
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"sha": rest[2], "node_id": "C_x", "message": "a commit\n", "parents": []any{},
			"author": map[string]any{"name": "Customer A", "email": "user@example.com", "date": "2026-11-22T09:00:00Z"},
			"tree":   map[string]any{"sha": g.treeID(p, rest[2], ""), "url": g.URL + "/api/v3/repos/" + p.path + "/git/trees/x"},
		})
	case len(rest) == 3 && rest[0] == "git" && rest[1] == "trees":
		t, ok := g.trees[rest[2]]
		if !ok || t.project != p {
			notFound()
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"sha": rest[2], "truncated": false, "tree": g.list(t, r.URL.Query().Get("recursive") != "")})
	case len(rest) == 2 && rest[0] == "pulls":
		for _, m := range g.merges[strconv.Itoa(p.id)] {
			if strconv.FormatInt(m.number, 10) == rest[1] {
				doc := map[string]any{"number": m.number, "state": "closed", "merged": true}
				if m.author.ID > 0 {
					doc["user"] = map[string]any{"id": m.author.ID, "login": m.author.Login}
				}
				if m.merger.ID > 0 {
					doc["merged_by"] = map[string]any{"id": m.merger.ID, "login": m.merger.Login}
				}
				writeJSON(w, http.StatusOK, doc)
				return
			}
		}
		head, ok := g.pulls[strconv.Itoa(p.id)+"/"+rest[1]]
		if !ok {
			notFound()
			return
		}
		n, _ := strconv.Atoi(rest[1])
		writeJSON(w, http.StatusOK, map[string]any{
			"number": n, "state": "open", "html_url": g.URL + "/" + p.path + "/pull/" + rest[1],
			"head": map[string]any{"ref": "add-subnet-d", "repo": map[string]any{"id": head, "full_name": "someone/web"}},
			"base": map[string]any{"ref": p.defaultBranch, "repo": map[string]any{"id": p.id, "full_name": p.path}},
		})
	case len(rest) == 2 && rest[0] == "compare":
		base, head, ok := strings.Cut(rest[1], "...")
		if _, okb := p.commits[base]; !ok || !okb {
			notFound()
			return
		}
		if _, okh := p.commits[head]; !okh {
			notFound()
			return
		}
		ancestors := map[string]bool{}
		for c := base; c != ""; c = p.parents[c] {
			ancestors[c] = true
		}
		for c := head; c != ""; c = p.parents[c] {
			if ancestors[c] {
				writeJSON(w, http.StatusOK, map[string]any{"status": "ahead", "merge_base_commit": map[string]any{"sha": c}, "commits": []any{}, "files": []any{}})
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "No common ancestor between " + base + " and " + head + "."})
	case len(rest) == 3 && rest[0] == "git" && rest[1] == "blobs":
		b, ok := g.blobs[rest[2]]
		if t, bad := g.tampered[rest[2]]; bad {
			b = t
		}
		if !ok {
			notFound()
			return
		}
		if r.Header.Get("Accept") != "application/vnd.github.raw+json" {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"message": "the stand-in serves blobs raw only"})
			return
		}
		w.Header().Set("Content-Type", "application/vnd.github.raw")
		_, _ = w.Write(b)
	default:
		notFound()
	}
}

// treeID is the id of the tree of dir in commit, which the stand-in
// makes up and remembers.
func (g *GitHub) treeID(p *project, commit, dir string) string {
	sum := sha1.Sum([]byte("tree " + commit + "\x00" + dir))
	id := hex.EncodeToString(sum[:])
	g.trees[id] = treeRef{project: p, commit: commit, path: dir}
	return id
}

// list is a tree's entries, named from its directory: one level, or every
// entry under it, a directory before the entries under it.
func (g *GitHub) list(t treeRef, recursive bool) []map[string]any {
	var out []map[string]any
	seen := map[string]bool{}
	for _, e := range t.project.commits[t.commit] {
		rel := e.path
		if t.path != "" {
			var ok bool
			if rel, ok = strings.CutPrefix(e.path, t.path+"/"); !ok {
				continue
			}
		}
		segs := strings.Split(rel, "/")
		for i := 1; i < len(segs); i++ {
			d := strings.Join(segs[:i], "/")
			if seen[d] || !recursive && i > 1 {
				continue
			}
			seen[d] = true
			out = append(out, map[string]any{"path": d, "mode": "040000", "type": "tree", "sha": g.treeID(t.project, t.commit, joinPath(t.path, d))})
		}
		if recursive || len(segs) == 1 {
			out = append(out, map[string]any{"path": rel, "mode": e.mode, "type": "blob", "sha": e.blob, "size": len(g.blobs[e.blob])})
		}
	}
	slices.SortStableFunc(out, func(a, b map[string]any) int { return strings.Compare(a["path"].(string), b["path"].(string)) })
	return out
}

func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// write answers the write side of GitHub's API, and the reads that go
// with it.
func (g *GitHub) write(w http.ResponseWriter, r *http.Request, p *project, rest []string) {
	key := strconv.Itoa(p.id)
	notFound := func() {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found", "documentation_url": "https://docs.github.com/rest"})
	}
	var body struct {
		Body        string `json:"body"`
		State       string `json:"state"`
		Context     string `json:"context"`
		Description string `json:"description"`
		TargetURL   string `json:"target_url"`
	}
	switch {
	case len(rest) == 3 && rest[0] == "issues" && rest[2] == "comments" && r.Method == http.MethodGet:
		var list []map[string]any
		for _, n := range g.notes[key+"/"+rest[1]] {
			list = append(list, githubComment(n))
		}
		writeJSON(w, http.StatusOK, orEmpty(page(list, r)))
	case len(rest) == 3 && rest[0] == "issues" && rest[2] == "comments" && r.Method == http.MethodPost:
		number, _ := strconv.ParseInt(rest[1], 10, 64)
		if !readBody(r, &body) || body.Body == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
			return
		}
		writeJSON(w, http.StatusCreated, githubComment(g.addNote(key, number, BotID, body.Body)))
	case len(rest) == 3 && rest[0] == "issues" && rest[1] == "comments" && r.Method == http.MethodPatch:
		id, _ := strconv.ParseInt(rest[2], 10, 64)
		for k, notes := range g.notes {
			if !strings.HasPrefix(k, key+"/") {
				continue
			}
			for _, n := range notes {
				if n.ID != id {
					continue
				}
				if n.Author != BotID {
					writeJSON(w, http.StatusForbidden, map[string]string{"message": "Must have admin rights to Repository."})
					return
				}
				if !readBody(r, &body) || body.Body == "" {
					writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
					return
				}
				n.Body = body.Body
				writeJSON(w, http.StatusOK, githubComment(n))
				return
			}
		}
		notFound()
	case len(rest) == 2 && rest[0] == "labels" && r.Method == http.MethodGet:
		name, _ := url.PathUnescape(rest[1])
		l, ok := g.label(key, name)
		if !ok {
			notFound()
			return
		}
		writeJSON(w, http.StatusOK, githubLabel(l))
	case len(rest) == 1 && rest[0] == "labels" && r.Method == http.MethodPost:
		if g.failLabelWrite(w) {
			return
		}
		var l Label
		if !readBody(r, &l) || l.Name == "" || strings.HasPrefix(l.Color, "#") {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
			return
		}
		if _, ok := g.label(key, l.Name); ok {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation Failed", "errors": []map[string]string{{"resource": "Label", "code": "already_exists", "field": "name"}}})
			return
		}
		g.addLabel(key, l)
		writeJSON(w, http.StatusCreated, githubLabel(l))
	case len(rest) == 3 && rest[0] == "issues" && rest[2] == "labels" && r.Method == http.MethodGet:
		var list []map[string]any
		for _, n := range g.requestLabels[key+"/"+rest[1]] {
			list = append(list, githubLabel(Label{Name: n}))
		}
		writeJSON(w, http.StatusOK, orEmpty(page(list, r)))
	case len(rest) == 3 && rest[0] == "issues" && rest[2] == "labels" && r.Method == http.MethodPost:
		if g.failLabelWrite(w) {
			return
		}
		var add struct {
			Labels []string `json:"labels"`
		}
		if !readBody(r, &add) || len(add.Labels) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
			return
		}
		// GitHub refuses a label the repository lacks.
		for _, n := range add.Labels {
			if _, ok := g.label(key, n); !ok {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
				return
			}
		}
		g.addRequestLabels(key+"/"+rest[1], add.Labels)
		g.issueLabels(w, key, rest[1])
	case len(rest) == 4 && rest[0] == "issues" && rest[2] == "labels" && r.Method == http.MethodDelete:
		if g.failLabelWrite(w) {
			return
		}
		name, _ := url.PathUnescape(rest[3])
		k := key + "/" + rest[1]
		if !slices.Contains(g.requestLabels[k], name) {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Label does not exist"})
			return
		}
		g.requestLabels[k] = slices.DeleteFunc(g.requestLabels[k], func(l string) bool { return l == name })
		g.issueLabels(w, key, rest[1])
	case len(rest) == 2 && rest[0] == "statuses" && r.Method == http.MethodPost:
		if _, ok := p.commits[rest[1]]; !ok {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "No commit found for SHA: " + rest[1]})
			return
		}
		if !readBody(r, &body) || body.State == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"message": "Validation Failed"})
			return
		}
		g.statuses = append(g.statuses, Status{SHA: rest[1], State: body.State, Context: body.Context, Description: body.Description, TargetURL: body.TargetURL})
		writeJSON(w, http.StatusCreated, map[string]any{"id": len(g.statuses), "state": body.State, "context": body.Context,
			"description": body.Description, "target_url": body.TargetURL})
	case len(rest) == 3 && rest[0] == "commits" && rest[2] == "pulls" && r.Method == http.MethodGet:
		list := []map[string]any{}
		for _, m := range g.merges[key] {
			if m.mergeCommit == rest[1] || m.head == rest[1] {
				item := map[string]any{"number": m.number, "state": "closed", "merged_at": "2026-12-03T09:00:00Z",
					"title": m.title, "merge_commit_sha": m.mergeCommit, "head": map[string]any{"sha": m.head}, "base": map[string]any{"ref": p.defaultBranch},
					"html_url": g.URL + "/" + p.path + "/pull/" + strconv.FormatInt(m.number, 10)}
				if m.author.ID > 0 {
					item["user"] = map[string]any{"id": m.author.ID, "login": m.author.Login}
				}
				if m.listMerger && m.merger.ID > 0 {
					item["merged_by"] = map[string]any{"id": m.merger.ID, "login": m.merger.Login}
				}
				list = append(list, item)
			}
		}
		writeJSON(w, http.StatusOK, list)
	default:
		notFound()
	}
}

// issueLabels answers with the labels of number, as GitHub answers a
// call that adds or removes them.
func (g *GitHub) issueLabels(w http.ResponseWriter, key, number string) {
	list := []map[string]any{}
	for _, n := range g.requestLabels[key+"/"+number] {
		list = append(list, githubLabel(Label{Name: n}))
	}
	writeJSON(w, http.StatusOK, list)
}

func githubLabel(l Label) map[string]any {
	return map[string]any{"id": 1, "node_id": "LA_x", "name": l.Name, "color": l.Color, "description": l.Description, "default": false}
}

func githubComment(n *Note) map[string]any {
	return map[string]any{"id": n.ID, "node_id": "IC_x", "body": n.Body, "user": map[string]any{"id": n.Author, "login": "user" + strconv.FormatInt(n.Author, 10)},
		"created_at": "2026-12-03T09:00:00Z"}
}
