package server

import (
	"context"
	"errors"
	"log/slog"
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
)

type defaultPlanGit struct {
	forge.Client
	tree    []forge.File
	blobs   map[string][]byte
	treeErr error
	blobErr error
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

func TestDefaultPlanChangesRebuildUnreadableHead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		oldGit defaultPlanGit
	}{
		{"missing commit", defaultPlanGit{treeErr: forge.ErrNotFound}},
		{"invalid snapshot", defaultPlanGit{tree: []forge.File{{Path: "old.writ"}}}},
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
			if changes, err := s.defaultPlanChanges(ctx, r, retry, head, commit); changes != nil || !errors.Is(err, retry.blobErr) {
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
			changes, err := s.defaultPlanChanges(ctx, r, oldGit, head, commit)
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
	ctx := t.Context()
	now := time.Now()
	store, loc := controltest.Open(t, controltest.Default())
	s := &Server{ctx: ctx, store: store, now: time.Now, log: slog.New(slog.DiscardHandler)}
	r := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main",
		Head: "old", Origin: control.FromAPI, AddedAt: now}
	unavailable := &forge.Error{Status: http.StatusServiceUnavailable, What: "read the previous head"}
	if changes, err := s.defaultPlanChanges(ctx, r, defaultPlanGit{treeErr: unavailable}, nil, control.Commit{}); changes != nil || !errors.Is(err, unavailable) {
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
	if changes, err := s.defaultPlanChanges(ctx, r, defaultPlanGit{}, nil, control.Commit{}); changes != nil ||
		err == nil || !strings.Contains(err.Error(), "read a commit's tree from the control database") {
		t.Fatalf("database read error: changes %+v, error %v", changes, err)
	}
}
