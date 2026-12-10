package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/server"
)

// gitOutput runs git in dir and returns its output, trimmed. With no git
// on PATH it returns forge.ErrNoGit.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	return gitTree{top: dir}.output(ctx, args...)
}

// gitTree is a Git work tree that git runs in.
type gitTree struct {
	// top is the work tree's path, spelled as the stack directory is.
	top string
}

// gitOutputMax bounds what one git command may print. ls-tree of a
// repository's path is the longest output.
const gitOutputMax = 64 << 20

// gitTimeoutTree bounds each git command on a work tree.
const gitTimeoutTree = 10 * time.Second

// output runs git in the work tree and returns its output, trimmed. With
// no git on PATH it returns forge.ErrNoGit.
func (g gitTree) output(ctx context.Context, args ...string) (string, error) {
	out, err := forge.GitCmd{Dir: g.top, Max: gitOutputMax, Timeout: gitTimeoutTree, Inherit: true}.Run(ctx, args...)
	if errors.Is(err, forge.ErrGitOutputTooLong) {
		return "", fmt.Errorf("git %s printed more than %d MiB", strings.Join(args, " "), gitOutputMax>>20)
	}
	return strings.TrimSpace(string(out)), err
}

// workTree is what writ plan --remote learns about the Git work tree that
// holds a stack: the repository of the control plane it is, the stack's
// name there, and either the commit to plan or why there is none.
type workTree struct {
	repo *server.RepoInfo
	// top is the work tree's directory; root is the repository's path in
	// it; name is the stack's name on the control plane.
	top, root, name string
	source          *server.SourceRequest
	// why says why no commit can be planned, when source is nil.
	why string
}

// openGitTree finds the Git work tree that holds the stack directory dir,
// or says why there is none.
func openGitTree(ctx context.Context, dir string) (gitTree, string) {
	top, err := gitOutput(ctx, dir, "rev-parse", "--show-toplevel")
	if errors.Is(err, forge.ErrNoGit) {
		return gitTree{}, err.Error()
	}
	if err != nil {
		return gitTree{}, notWorkTree(dir, err)
	}
	return gitTree{top: canonical(top)}, ""
}

// notWorkTree says why git rev-parse --show-toplevel failed in dir, with
// what git printed on stderr on one line: git also refuses a work tree it
// does not trust, such as one another user owns.
func notWorkTree(dir string, err error) string {
	ge, ok := errors.AsType[*forge.GitError](err)
	if !ok || ge.Stderr == "" {
		return dir + " is not in a Git work tree"
	}
	return dir + " is not in a Git work tree that git will read: " + strings.Join(strings.Fields(ge.Stderr), " ")
}

// is reports whether the work tree is the directory projectID names.
func (g gitTree) is(projectID string) bool { return canonical(projectID) == g.top }

// findWorkTree looks at the Git work tree that holds the OpenTofu stack
// directory dir. The plan is of a commit when the work tree is a
// repository of the control plane, has no edit under the repository's
// path, and, for a forge, its HEAD is on a remote branch, so the forge has
// it.
func (a *App) findWorkTree(ctx context.Context, r *remote, dir string) workTree {
	git, why := openGitTree(ctx, dir)
	if why != "" {
		return workTree{why: why}
	}
	wt := matchWorkTree(ctx, r, git, dir)
	if wt.repo == nil {
		return wt
	}
	head, err := git.output(ctx, "rev-parse", "HEAD")
	if err != nil {
		wt.why = "the work tree has no commit"
		return wt
	}
	if why = git.status(ctx, head, wt.repo.Path); why != "" {
		wt.why = why
		return wt
	}
	if wt.repo.Kind != "dir" {
		if on, _ := git.output(ctx, "branch", "-r", "--contains", head); on == "" {
			wt.why = "commit " + forge.Short(head) + " is on no remote branch; push it"
			return wt
		}
	}
	ref, _ := git.output(ctx, "symbolic-ref", "-q", "HEAD")
	wt.source = &server.SourceRequest{Repo: wt.repo.Name, Ref: ref, Commit: head}
	return wt
}

// matchWorkTree finds the repository that contains dir by its Git remote
// and the directory within that repository. It does not inspect HEAD.
func matchWorkTree(ctx context.Context, r *remote, git gitTree, dir string) workTree {
	top := git.top
	repos, err := r.repositories(ctx)
	if err != nil {
		return workTree{why: "writ serve did not list its repositories"}
	}
	var remotes []string
	if out, err := git.output(ctx, "config", "--get-regexp", `^remote\..*\.url$`); err == nil {
		for line := range strings.SplitSeq(out, "\n") {
			if _, u, ok := strings.Cut(line, " "); ok {
				remotes = append(remotes, u)
			}
		}
	}
	var wt workTree
	for i := range repos {
		rp := &repos[i]
		root := filepath.Join(top, filepath.FromSlash(rp.Path))
		rel, err := filepath.Rel(root, dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		if rp.Kind == "dir" && git.is(rp.ProjectID) || rp.Kind != "dir" && remoteIs(remotes, rp) {
			if wt.repo == nil || len(root) > len(wt.root) {
				wt = workTree{repo: rp, top: top, root: root, name: rp.Prefix + filepath.ToSlash(rel)}
			}
		}
	}
	if wt.repo == nil {
		return workTree{why: "the work tree " + top + " is not a repository of this control plane; add it with writ repo add"}
	}
	return wt
}

func (a *App) stackWorkTree(ctx context.Context, r *remote) (workTree, error) {
	if !a.tofuStack() {
		return workTree{}, usageHintf("writ --dir STACK_DIRECTORY plan", "%s holds no .tf or .tofu file", a.path("."))
	}
	dir, err := filepath.Abs(a.opts.Dir)
	if err != nil {
		return workTree{}, err
	}
	git, why := openGitTree(ctx, dir)
	if why != "" {
		return workTree{}, usagef("%s", why)
	}
	wt := matchWorkTree(ctx, r, git, dir)
	if wt.repo == nil {
		return wt, usagef("%s", wt.why)
	}
	wt.explain(r)
	return wt, nil
}

func (wt workTree) explain(r *remote) {
	from := "matched the Git remote"
	if wt.repo.Kind == "dir" {
		from = "matched the local Git checkout"
	}
	r.explain("Repo", wt.repo.Name, from)
	dir := filepath.ToSlash(filepath.Join(wt.repo.Path, strings.TrimPrefix(wt.name, wt.repo.Prefix)))
	r.explain("Stack", wt.name, "from directory "+dir)
}

func (r *remote) repositories(ctx context.Context) ([]server.RepoInfo, error) {
	doc, err := r.get(ctx, "/v1/repos", remoteTimeout)
	if err != nil {
		return nil, err
	}
	var repos server.ReposDoc
	if err := json.Unmarshal(doc, &repos); err != nil || repos.Format != server.FormatRepos || !repos.OK {
		return nil, fmt.Errorf("writ serve sent a body that is not %s", server.FormatRepos)
	}
	return repos.Repos, nil
}

// status says how the work tree differs from commit head under the
// repository's path p, or "" when it does not.
func (g gitTree) status(ctx context.Context, head, p string) string {
	status, err := g.output(ctx, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", dirOrDot(p))
	if err != nil {
		return err.Error()
	}
	if status == "" {
		return ""
	}
	// Each record is XY, a space, and the path; git trims the first
	// record's leading space with the output's.
	var files []string
	for rec := range strings.SplitSeq(status, "\x00") {
		if _, name, ok := strings.Cut(strings.TrimLeft(rec, " "), " "); ok {
			files = append(files, strings.TrimSpace(name))
		}
	}
	return differsWords(head, files)
}

func differsWords(head string, files []string) string {
	return fmt.Sprintf("the work tree differs from commit %s in %s (%s)", forge.Short(head), plural(len(files), "file"), firstThree(files))
}

func firstThree(files []string) string {
	shown := strings.Join(files[:min(len(files), 3)], ", ")
	if len(files) > 3 {
		shown += ", ..."
	}
	return shown
}

func dirOrDot(p string) string {
	if p == "" {
		return "."
	}
	return p
}

// remoteIs reports whether one of a work tree's remote URLs is the
// repository's project at its forge: https://HOST/PROJECT(.git), or
// git@HOST:PROJECT(.git), or ssh://git@HOST/PROJECT(.git).
func remoteIs(remotes []string, rp *server.RepoInfo) bool {
	host := strings.ToLower(hostOf(rp.ForgeURL))
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h
	}
	for _, raw := range remotes {
		var h, p string
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			h, p = u.Hostname(), strings.TrimPrefix(u.Path, "/")
		} else if at, rest, ok := strings.Cut(raw, "@"); ok && !strings.Contains(at, "/") {
			h, p, _ = strings.Cut(rest, ":")
		}
		p = strings.TrimSuffix(strings.TrimSuffix(p, "/"), ".git")
		if strings.ToLower(h) == host && strings.EqualFold(p, rp.Project) {
			return true
		}
	}
	return false
}

// canonical is dir made absolute with its symbolic links resolved, or as
// near as can be when they do not resolve.
func canonical(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}
