package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/repo"
	"github.com/mr-karan/writ/internal/runner"
)

type defaultPlanGit struct {
	forge.Client
	head    string
	tree    []forge.File
	blobs   map[string][]byte
	treeErr error
	blobErr error
}

func (g defaultPlanGit) Head(context.Context, string, string) (string, error) {
	return g.head, nil
}

func (g defaultPlanGit) Tree(context.Context, string, string, string) ([]forge.File, error) {
	return g.tree, g.treeErr
}

func (g defaultPlanGit) Blob(_ context.Context, _, id string, _ int64) ([]byte, error) {
	if b, ok := g.blobs[id]; ok {
		return b, nil
	}
	if g.blobErr != nil {
		return nil, g.blobErr
	}
	return nil, forge.ErrNotFound
}

// overLockLimit is a tree with one lock file more than a snapshot takes.
func overLockLimit() []forge.File {
	tree := make([]forge.File, repo.DefaultLimits.Files+1)
	for i := range tree {
		tree[i] = forge.File{Path: fmt.Sprintf("s%d/.terraform.lock.hcl", i)}
	}
	return tree
}

func TestDefaultPlanChangesRebuildUnreadableHead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		oldGit defaultPlanGit
	}{
		{"missing commit", defaultPlanGit{treeErr: forge.ErrNotFound}},
		{"invalid snapshot", defaultPlanGit{tree: overLockLimit()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, now := t.Context(), time.Now()
			store, _ := controltest.Open(t, controltest.Default())
			s := &Server{ctx: ctx, store: store, now: time.Now, log: slog.New(slog.DiscardHandler)}
			r := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main",
				Head: "old", Origin: control.FromAPI, AddedAt: now}
			entry := control.Entry{Kind: "test", Decision: control.Allowed, At: now}
			if err := store.AddRepo(ctx, r, control.Commit{Repo: r.Name, SHA: "initial", ReadAt: now}, entry, nil); err != nil {
				t.Fatal(err)
			}
			git := defaultPlanGit{blobs: make(map[string][]byte)}
			for _, stack := range []string{"kept", "fallback", "changed"} {
				for _, file := range []struct{ name, text string }{
					{".terraform.lock.hcl", "# provider lock\n"},
					{"main.tf", "terraform {}\n"},
				} {
					id := forge.BlobID([]byte(file.text))
					git.tree = append(git.tree, forge.File{Path: stack + "/" + file.name, Blob: id})
					git.blobs[id] = []byte(file.text)
				}
			}
			head, err := repo.Read(ctx, git, r.ProjectID, "new", r.Path, nil, store, repo.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			commit, err := s.discover(head, r.Name)
			if err != nil {
				t.Fatal(err)
			}
			retry := tc.oldGit
			retry.blobErr = &forge.Error{Status: http.StatusServiceUnavailable, What: "read the new stack's main.tf"}
			if changes, err := s.defaultPlanChanges(ctx, r, retry, head, commit, new(pollSourceFailures)); changes != nil || !errors.Is(err, retry.blobErr) {
				t.Fatalf("temporary stack read error: changes %+v, error %v", changes, err)
			}

			digest := func(stack string) string {
				t.Helper()
				got, err := repo.TofuSources(ctx, git, r.ProjectID, head, stack, store, repo.DefaultLimits)
				if err != nil {
					t.Fatal(err)
				}
				return got.Digest
			}
			previous := &control.DefaultPlanChanges{Changed: []control.DefaultPlanTarget{
				{Stack: "kept", Commit: "initial", Digest: digest("kept"), Merge: control.PlanMerge{Number: 42}},
				{Stack: "changed", Commit: "initial", Digest: "old-digest"},
				{Stack: "removed", Commit: "initial", Digest: "removed-digest"},
			}}
			if err := store.RecordHeadWithPlans(ctx, control.Commit{Repo: r.Name, SHA: "initial", ReadAt: now}, now, nil, previous); err != nil {
				t.Fatal(err)
			}
			cfg, err := store.RecordConfig(ctx, "{}", "", "test", &authz.Policy{}, now)
			if err != nil {
				t.Fatal(err)
			}
			p := control.Plan{Ref: "fallback-plan", Env: "prod", Stack: "fallback", RequestedAt: now, ConfigID: cfg,
				Source: control.PlanSource{Repo: r.Name, Ref: "refs/heads/main", Commit: "initial", RefCheck: control.OnRef}, SourceDigest: digest("fallback")}
			if err := store.CreatePlan(ctx, p, control.TokenUse{}, entry); err != nil {
				t.Fatal(err)
			}

			if err := store.FinishPlan(ctx, p.Ref, control.PlanResult{ID: "fallback-id", Status: control.NoChanges, MadeAt: now}, entry); err != nil {
				t.Fatal(err)
			}
			oldGit := tc.oldGit
			oldGit.blobs = git.blobs
			changes, err := s.defaultPlanChanges(ctx, r, oldGit, head, commit, new(pollSourceFailures))
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(changes.Keep)
			if !changes.Replace || !slices.Equal(changes.Keep, []string{"fallback", "kept"}) ||
				len(changes.Changed) != 1 || changes.Changed[0].Stack != "changed" || changes.Changed[0].Digest == "old-digest" {
				t.Fatalf("replacement targets: %+v", changes)
			}
			if err := store.RecordHeadWithPlans(ctx, commit, now.Add(time.Minute), nil, changes); err != nil {
				t.Fatal(err)
			}
			if m, found, err := store.DefaultPlanMerge(ctx, r.Name, "kept", "initial", ""); err != nil || !found || m.Number != 42 {
				t.Fatalf("unchanged target's merge: %+v, found %t, error %v", m, found, err)
			}
			if _, found, err := store.DefaultPlanMerge(ctx, r.Name, "removed", "initial", ""); err != nil || found {
				t.Fatalf("removed target: found %t, error %v", found, err)
			}
		})
	}
}

func TestDefaultPlanChangesRetriesPreviousHead(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	now := time.Now()
	store, loc := controltest.Open(t, controltest.Default())
	s := &Server{ctx: ctx, store: store, now: time.Now, log: slog.New(slog.DiscardHandler)}
	r := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main",
		Head: "old", Origin: control.FromAPI, AddedAt: now}
	unavailable := &forge.Error{Status: http.StatusServiceUnavailable, What: "read the previous head"}
	if changes, err := s.defaultPlanChanges(ctx, r, defaultPlanGit{treeErr: unavailable}, nil, control.Commit{}, new(pollSourceFailures)); changes != nil || !errors.Is(err, unavailable) {
		t.Fatalf("temporary Git host error: changes %+v, error %v", changes, err)
	}

	if err := store.AddRepo(ctx, r, control.Commit{Repo: r.Name, SHA: r.Head, ReadAt: now},
		control.Entry{Kind: "test", Decision: control.Allowed, At: now}, nil); err != nil {
		t.Fatal(err)
	}
	raw := controltest.Raw(t, loc)
	if _, err := raw.ExecContext(ctx, "UPDATE repo_commits SET tree = '[' WHERE repo = ? AND sha = ?", r.Name, r.Head); err != nil {
		t.Fatal(err)
	}
	if changes, err := s.defaultPlanChanges(ctx, r, defaultPlanGit{}, nil, control.Commit{}, new(pollSourceFailures)); changes != nil ||
		err == nil || !strings.Contains(err.Error(), "read a commit's tree from the control database") {
		t.Fatalf("database read error: changes %+v, error %v", changes, err)
	}
}

func TestPollResumesDrift(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		retirementFirst bool
		// revert keeps the stack at both heads, as when it was removed
		// and restored between two polls, so its target never changes.
		revert bool
	}{{"retirement wins", true, false}, {"poll wins", false, false}, {"removed and restored between polls", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, now := t.Context(), time.Now()
			store, loc := controltest.Open(t, controltest.Default())
			r := control.Repo{Name: "infra", Forge: "git", Kind: control.GitLab, ProjectID: "42",
				DefaultBranch: "main", Head: "old", Origin: control.FromAPI, AddedAt: now}
			git := &defaultPlanGit{head: "old", blobs: map[string][]byte{}}
			addStack := func(stack string) {
				for path, text := range map[string]string{"main.tf": "terraform {}\n", ".terraform.lock.hcl": "# lock\n"} {
					id := forge.BlobID([]byte(text))
					git.tree = append(git.tree, forge.File{Path: stack + "/" + path, Blob: id})
					git.blobs[id] = []byte(text)
				}
			}
			addStack("other")
			if tc.revert {
				addStack("app")
			}
			// Run the real poll without starting the default branch planner.
			s := &Server{ctx: ctx, cfg: &Config{}, store: store, now: func() time.Time { return now }, log: slog.New(slog.DiscardHandler),
				exec: &runner.Local{}, forges: map[string]forgeClient{"git": {cfg: Forge{Kind: r.Kind}, client: git}}}
			before, err := repo.Read(ctx, git, r.ProjectID, r.Head, "", nil, store, repo.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			old, err := s.discover(before, r.Name)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.AddRepo(ctx, r, old, control.Entry{Kind: "test", Decision: control.Allowed, At: now}, nil); err != nil {
				t.Fatal(err)
			}
			raw := controltest.Raw(t, loc)
			for _, env := range []string{"prod", "test"} {
				if _, err := raw.ExecContext(ctx, `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed)
					VALUES (?, 'app', 1, 1, 'L', 'sha', '', ?, ?)`, env, now.UnixMilli(), []byte("sealed")); err != nil {
					t.Fatal(err)
				}
				if ok, err := store.ReplaceIndex(ctx, control.IndexWrite{Env: env, Stack: "app", Backend: control.BackendHTTP, Version: 1, At: now}); err != nil || !ok {
					t.Fatalf("empty index: %v %v", ok, err)
				}
				if err := store.BeginDrift(ctx, env+"-check", env, "app", now.Add(time.Second)); err != nil {
					t.Fatal(err)
				}
				if tc.retirementFirst {
					if action, _, err := store.UntrackMissing(ctx, env+"-check", env, "app", now.Add(2*time.Second)); err != nil || action != control.DriftRetired {
						t.Fatalf("retirement before poll: %q %v", action, err)
					}
				}
			}

			if tc.revert {
				id := forge.BlobID([]byte("# changed\n"))
				git.tree = append(git.tree, forge.File{Path: "other/extra.tf", Blob: id})
				git.blobs[id] = []byte("# changed\n")
			} else {
				addStack("app")
			}
			git.head = "new"
			now = now.Add(time.Minute)
			s.pollRepo(ctx, r, make(map[string]pollSourceFailures))
			if got, err := store.Repo(ctx, r.Name); err != nil || got.Head != git.head {
				t.Fatalf("stored head: %q %q %v", got.Head, got.Error, err)
			}
			if !tc.retirementFirst {
				for _, env := range []string{"prod", "test"} {
					if action, _, err := store.UntrackMissing(ctx, env+"-check", env, "app", now.Add(time.Second)); err != nil || action != control.DriftHeadChanged {
						t.Fatalf("missing result after poll: %q %v", action, err)
					}
				}
			}
			want := []control.StackEnv{{Env: "prod", Stack: "app"}, {Env: "test", Stack: "app"}}
			if got, err := store.DriftDue(ctx, now, time.Hour, nil, 10); err != nil || !slices.Equal(got, want) {
				t.Fatalf("drift after the poll: %v %v, want %v", got, err, want)
			}
		})
	}
}

func TestPollAdvancesPastUnreadableStacks(t *testing.T) {
	t.Parallel()
	ctx, now := t.Context(), time.Now()
	store, _ := controltest.Open(t, controltest.Default())
	r := control.Repo{Name: "infra", Forge: "git", Kind: control.GitLab, ProjectID: "42",
		DefaultBranch: "trunk", Origin: control.FromAPI, AddedAt: now}
	git := defaultPlanGit{
		head: "next", blobs: map[string][]byte{},
		blobErr: &forge.Error{Status: http.StatusServiceUnavailable, What: "read a stack's sources"},
	}
	tree := func(at, unreadable string) []forge.File {
		var files []forge.File
		for _, stack := range []string{"healthy", "read-before", "read-after"} {
			for _, file := range []struct{ name, text string }{
				{".terraform.lock.hcl", "# provider lock\n"},
				{"main.tf", "terraform {} # " + at + "-" + stack + "\n"},
			} {
				id := forge.BlobID([]byte(file.text))
				files = append(files, forge.File{Path: stack + "/" + file.name, Blob: id})
				if stack != unreadable || file.name != "main.tf" {
					git.blobs[id] = []byte(file.text)
				}
			}
		}
		return files
	}
	git.tree = tree("next", "read-after")
	s := &Server{ctx: ctx, cfg: &Config{}, store: store, now: func() time.Time { return now }, log: slog.New(slog.DiscardHandler),
		exec: &runner.Local{}, forges: map[string]forgeClient{"git": {cfg: Forge{Kind: r.Kind}, client: &git}}}
	before, err := repo.Read(ctx, git, r.ProjectID, "old", "", tree("old", "read-before"), store, repo.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.discover(before, r.Name)
	if err != nil {
		t.Fatal(err)
	}
	s.keepBlobs(r.Name, before)
	if err := store.AddRepo(ctx, r, old, control.Entry{Kind: "test", Decision: control.Allowed, At: now}, nil); err != nil {
		t.Fatal(err)
	}
	sourceFailures := make(map[string]pollSourceFailures)
	poll := func(want string) {
		t.Helper()
		s.pollOnce(ctx, sourceFailures)
		got, err := store.Repo(ctx, r.Name)
		if err != nil || got.Head != want {
			t.Fatalf("polled %s, stored head = %s, want %s. Poll error: %s. Store error: %v", git.head, got.Head, want, got.Error, err)
		}
	}
	poll("old")
	now = now.Add(defaultPlanRetry)
	poll("old")
	git.head = "new"
	poll("old")
	poll("old")
	now = now.Add(time.Second)
	poll("old")
	now = now.Add(defaultPlanRetry - 2*time.Second)
	poll("old")
	now = now.Add(time.Second)
	poll("new")

	for _, stack := range []string{"healthy", "read-before", "read-after"} {
		if _, found, err := store.DefaultPlanMerge(ctx, r.Name, stack, git.head, ""); err != nil || !found {
			t.Fatalf("%s has no target at %s: %v", stack, git.head, err)
		}
		digest, err := store.DefaultPlanDigest(ctx, r.Name, stack, "refs/heads/trunk")
		if err != nil || (digest == "") != (stack == "read-after") {
			t.Fatalf("%s target digest = %q, %v", stack, digest, err)
		}
	}
}

// commitsGit serves each commit's files and counts the blobs it is asked for.
type commitsGit struct {
	defaultPlanGit
	commits map[string][]forge.File
	reads   int
	// cancel ends the poll's context at the read numbered stopAt.
	cancel context.CancelFunc
	stopAt int
}

func (g *commitsGit) commit(sha string, files map[string]string) {
	g.commits[sha] = []forge.File{}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		id := forge.BlobID([]byte(files[path]))
		g.commits[sha] = append(g.commits[sha], forge.File{Path: path, Blob: id})
		g.blobs[id] = []byte(files[path])
	}
}

func (g *commitsGit) Tree(_ context.Context, _, sha, _ string) ([]forge.File, error) {
	if tree, ok := g.commits[sha]; ok {
		return tree, nil
	}
	return nil, forge.ErrNotFound
}

func (g *commitsGit) Blob(ctx context.Context, project, id string, max int64) ([]byte, error) {
	if g.reads++; g.reads == g.stopAt {
		g.cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return g.defaultPlanGit.Blob(ctx, project, id, max)
}

// changedStacks compares commit sha with r.Head as the poll does.
func changedStacks(ctx context.Context, t *testing.T, s *Server, r control.Repo, git *commitsGit, sha string) ([]string, error) {
	t.Helper()
	head, commit, err := s.readCommit(ctx, r, git, sha)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := s.defaultPlanChanges(ctx, r, git, head, commit, new(pollSourceFailures))
	if err != nil {
		return nil, err
	}
	stacks := []string{}
	for _, c := range changes.Changed {
		stacks = append(stacks, c.Stack)
	}
	slices.Sort(stacks)
	return stacks, nil
}

func newCommitsGit(t *testing.T, old map[string]string) (*Server, control.Repo, *commitsGit) {
	t.Helper()
	store, _ := controltest.Open(t, controltest.Default())
	s := &Server{ctx: t.Context(), store: store, now: time.Now, log: slog.New(slog.DiscardHandler)}
	r := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main",
		Head: "old", Origin: control.FromAPI, AddedAt: time.Now()}
	git := &commitsGit{defaultPlanGit: defaultPlanGit{blobs: map[string][]byte{}}, commits: map[string][]forge.File{}}
	git.commit(r.Head, old)
	entry := control.Entry{Kind: "test", Decision: control.Allowed, At: r.AddedAt}
	if err := store.AddRepo(t.Context(), r, control.Commit{Repo: r.Name, SHA: "initial", ReadAt: r.AddedAt}, entry, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.readCommit(t.Context(), r, git, r.Head); err != nil {
		t.Fatal(err)
	}
	return s, r, git
}

// TestDefaultPlanChangesFollowSources changes one thing in a repository of
// four stacks: app calls modules/cert, which calls modules/cert/key; web has
// a module of its own; root calls a module at the repository's root, so it
// takes every file; and json can't be read, so every head plans it.
func TestDefaultPlanChangesFollowSources(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"README.md":                     "read me\n",
		"app/main.tf":                   "module \"cert\" {\n  source = \"../modules/cert\"\n}\n",
		"app/.terraform.lock.hcl":       "# app\n",
		"app/prod.tfvars":               "name = \"app\"\n",
		"app/files/motd.tftpl":          "hello\n",
		"modules/cert/main.tf":          "module \"key\" {\n  source = \"./key\"\n}\n",
		"modules/cert/data/ca.pem":      "ca\n",
		"modules/cert/key/main.tf":      "# key\n",
		"modules/copy/main.tf":          "module \"key\" {\n  source = \"./key\"\n}\n",
		"modules/copy/key/main.tf":      "# key\n",
		"modules/unused/main.tf":        "# unused\n",
		"web/main.tofu":                 "module \"own\" {\n  source = \"./own\"\n}\n",
		"web/.terraform.lock.hcl":       "# web\n",
		"web/own/main.tf":               "# own\n",
		"json/main.tf":                  "# json\n",
		"json/extra.tf.json":            "{}\n",
		"json/.terraform.lock.hcl":      "# json\n",
		"root/deep/main.tf":             "module \"all\" {\n  source = \"../..\"\n}\n",
		"root/deep/.terraform.lock.hcl": "# root\n",
	}
	for _, tc := range []struct {
		name string
		// set gives files new text, and remove deletes one.
		set    map[string]string
		remove string
		want   []string
	}{
		{name: "nothing", want: []string{"json"}},
		{name: "a file no stack but root takes", set: map[string]string{"README.md": "new\n"}, want: []string{"json", "root/deep"}},
		{name: "a module no stack but root calls", set: map[string]string{"modules/unused/main.tf": "# new\n"}, want: []string{"json", "root/deep"}},
		{name: "code", set: map[string]string{"web/main.tofu": "# new\n"}, want: []string{"json", "root/deep", "web"}},
		{name: "a lock file", set: map[string]string{"app/.terraform.lock.hcl": "# new\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a variable file", set: map[string]string{"app/prod.tfvars": "name = \"new\"\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a template", set: map[string]string{"app/files/motd.tftpl": "new\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a module outside the stack", set: map[string]string{"modules/cert/main.tf": "module \"key\" {\n  source = \"./key\" # new\n}\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a module a module calls", set: map[string]string{"modules/cert/key/main.tf": "# new\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a file added below a module", set: map[string]string{"modules/cert/data/new.pem": "new\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a file removed below a module", remove: "modules/cert/data/ca.pem", want: []string{"app", "json", "root/deep"}},
		{name: "a call of another module", set: map[string]string{"app/main.tf": "module \"cert\" {\n  source = \"../modules/copy\"\n}\n"}, want: []string{"app", "json", "root/deep"}},
		{name: "a new stack", set: map[string]string{"new/main.tf": "# new\n", "new/.terraform.lock.hcl": "# new\n"}, want: []string{"json", "new", "root/deep"}},
		{name: "a stack made readable", remove: "json/extra.tf.json", want: []string{"json", "root/deep"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, r, git := newCommitsGit(t, files)
			next := maps.Clone(files)
			maps.Copy(next, tc.set)
			delete(next, tc.remove)
			git.commit("new", next)
			if got, err := changedStacks(t.Context(), t, s, r, git, "new"); err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("changed stacks %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

// TestDefaultPlanChangesKeepFiles stops the comparison of 30 stacks every
// ten reads, as the poll's time limit does, and starts it again until it
// completes. It must read each file from the Git host only once, and read
// only new files for the commits after that.
func TestDefaultPlanChangesKeepFiles(t *testing.T) {
	t.Parallel()
	files := map[string]string{"README.md": "read me\n", "modules/net/main.tf": "# net\n"}
	for i := range 30 {
		dir := fmt.Sprintf("s%02d", i)
		files[dir+"/main.tf"] = "module \"net\" {\n  source = \"../modules/net\"\n}\n# " + dir + "\n"
		files[dir+"/prod.tfvars"] = "name = \"" + dir + "\"\n"
		files[dir+"/.terraform.lock.hcl"] = "# lock\n"
	}
	s, r, git := newCommitsGit(t, files)
	files["README.md"] = "new\n"
	git.commit("readme", files)

	git.reads = 0
	stops := 0
	for {
		ctx, cancel := context.WithCancel(t.Context())
		git.cancel, git.stopAt = cancel, git.reads+10
		got, err := changedStacks(ctx, t, s, r, git, "readme")
		cancel()
		if err == nil {
			if len(got) != 0 {
				t.Fatalf("changed stacks after a README change: %v", got)
			}
			break
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if stops++; stops > 10 {
			t.Fatalf("no end after %d stops and %d reads", stops, git.reads)
		}
	}
	// 30 main.tf, 30 prod.tfvars, and the module, and one lost read a stop.
	if want := 61 + stops; stops == 0 || git.reads != want {
		t.Fatalf("%d reads in %d stops, want %d", git.reads, stops, want)
	}

	git.stopAt, git.reads, r.Head = 0, 0, "readme"
	files["s07/main.tf"] = "# new\n"
	git.commit("one", files)
	if got, err := changedStacks(t.Context(), t, s, r, git, "one"); err != nil || !slices.Equal(got, []string{"s07"}) || git.reads != 1 {
		t.Fatalf("one changed file: stacks %v, %v, %d reads, want s07 and 1 read", got, err, git.reads)
	}
}
