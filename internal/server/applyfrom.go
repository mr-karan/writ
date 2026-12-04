package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/forge"
)

// defaultBranchOnly reports whether plan p's repository applies only
// plans of its default branch: apply_from = "default-branch".
func (s *Server) defaultBranchOnly(p control.Plan) bool {
	return s.cfg.ApplyFromOf(p.Source.Repo) == ApplyFromDefaultBranch
}

// staleRef is the ref whose newer plans alone make plan p stale: under
// apply_from = "default-branch", a plan's own ref or the default branch
// if a request made p from it. "" lets a newer plan of any source make p
// stale.
func (s *Server) staleRef(ctx context.Context, p control.Plan) (string, error) {
	refs, err := s.staleRefs(ctx, []control.Plan{p})
	return refs[p.Ref], err
}

// staleRefs is staleRef of each plan of plans, by the plan's ref, read
// once for each repository. A plan whose ref is "" is left out.
func (s *Server) staleRefs(ctx context.Context, plans []control.Plan) (map[string]string, error) {
	out := map[string]string{}
	byRepo := map[string][]control.Plan{}
	for _, p := range plans {
		if s.defaultBranchOnly(p) && p.ID != "" && p.Source.Commit != "" {
			byRepo[p.Source.Repo] = append(byRepo[p.Source.Repo], p)
		}
	}
	for name, plans := range byRepo {
		rp, err := s.store.Repo(ctx, name)
		if errors.Is(err, control.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(plans))
		for i, p := range plans {
			ids[i] = p.ID
		}
		ref := "refs/heads/" + rp.DefaultBranch
		made, err := s.store.PlansOfRef(ctx, ids, rp.Name, ref)
		if err != nil {
			return nil, err
		}
		for _, p := range plans {
			if made[p.ID] {
				out[p.Ref] = ref
			} else if p.Source.Ref != "" {
				out[p.Ref] = p.Source.Ref
			}
		}
	}
	return out, nil
}

// applyDefaultBranch checks that a request made the plan from its
// repository's default branch and that the branch's current head has
// the stack sources the plan read.
func (s *Server) applyDefaultBranch(ctx context.Context, p control.Plan) (applyCheck, error) {
	const merge = "Merge the change and apply the plan of the merged commit."
	refuse := func(sentence, fix string) applyCheck {
		return blockApply(ApplyNotDefaultBranch, diag.State, http.StatusConflict, sentence, fix)
	}
	if p.Source.Commit == "" {
		return refuse("This plan is of files a client sent", merge), nil
	}
	if p.Source.Repo == "" {
		return refuse("This plan has no repository", "Plan from the repository's default branch."), nil
	}
	rp, err := s.store.Repo(ctx, p.Source.Repo)
	if errors.Is(err, control.ErrNotFound) {
		return refuse("This plan's repository is no longer configured", "Ask an administrator to check the repository."), nil
	}
	if err != nil {
		return applyCheck{}, err
	}
	ref := "refs/heads/" + rp.DefaultBranch
	commits, err := s.store.RefCommits(ctx, p.ID, rp.Name, ref)
	if err != nil {
		return applyCheck{}, err
	}
	if len(commits) == 0 {
		why := fmt.Sprintf("This plan is of %s and repository %s applies only plans of its default branch, %s",
			refWords(p.Source.Ref), rp.Name, rp.DefaultBranch)
		fix := merge
		if p.Source.Ref == "" {
			fix = "Plan the default branch with writ plan --remote --default-branch."
		}
		return refuse(why, fix), nil
	}
	c, err := s.clientOf(rp)
	if err != nil {
		return applyCheck{}, &repoError{status: http.StatusConflict, class: diag.SavedPlan, msg: err.Error()}
	}
	cctx, cancel := context.WithTimeout(ctx, forge.CallTimeout)
	live, err := c.Head(cctx, rp.ProjectID, rp.DefaultBranch)
	cancel()
	if err != nil {
		return applyCheck{}, forgeRefusal(err)
	}
	if slices.Contains(commits, live) {
		return applyCheck{}, nil
	}
	sources, err := s.commitSources(ctx, rp, c, live, p.Stack)
	if err != nil {
		return applyCheck{}, forgeRefusal(err)
	}
	if sources.Digest == p.SourceDigest {
		return applyCheck{}, nil
	}
	why := fmt.Sprintf("This plan is of %s at %s, and %s is now at %s, with different sources for %s",
		rp.DefaultBranch, forge.Short(commits[len(commits)-1]), rp.DefaultBranch, forge.Short(live), p.Stack)
	return blockApply(ApplySourceChanged, diag.State, http.StatusConflict, why, "Apply the plan of "+forge.Short(live)+"."), nil
}

// refWords names a plan's ref for a person: branch feat/y, or the ref.
func refWords(ref string) string {
	if b, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
		return "branch " + b
	}
	if ref == "" {
		return "a commit with no branch"
	}
	return ref
}

// applySource checks that the branch still has the stack sources the plan read.
func (s *Server) applySource(ctx context.Context, p control.Plan) (applyCheck, error) {
	branch, ok := strings.CutPrefix(p.Source.Ref, "refs/heads/")
	if !ok {
		return blockApply(ApplySourceUnavailable, diag.SavedPlan, http.StatusConflict,
			"This plan was made from "+p.Source.Ref+", which Writ cannot verify as a branch", "After a merge, apply with --merged."), nil
	}
	rp, err := s.store.Repo(ctx, p.Source.Repo)
	if err != nil {
		return applyCheck{}, &repoError{status: http.StatusConflict, class: diag.SavedPlan, msg: fmt.Sprintf("repository %s: %v", p.Source.Repo, err)}
	}
	c, err := s.clientOf(rp)
	if err != nil {
		return applyCheck{}, &repoError{status: http.StatusConflict, class: diag.SavedPlan, msg: err.Error()}
	}
	cctx, cancel := context.WithTimeout(ctx, forge.CallTimeout)
	head, err := c.Head(cctx, rp.ProjectID, branch)
	cancel()
	if errors.Is(err, forge.ErrNotFound) {
		why := fmt.Sprintf("The branch %s of repository %s is gone", branch, rp.Name)
		return sourceChangedVerdict(why, "Plan from a branch that still exists."), nil
	}
	if err != nil {
		return applyCheck{}, forgeRefusal(err)
	}
	if head == p.Source.Commit {
		return applyCheck{}, nil
	}
	sources, err := s.commitSources(ctx, rp, c, head, p.Stack)
	if err != nil {
		return applyCheck{}, forgeRefusal(err)
	}
	if sources.Digest == p.SourceDigest {
		return applyCheck{}, nil
	}
	why := fmt.Sprintf("%s moved to %s, whose sources of %s differ from the plan made at %s", p.Source.Ref, forge.Short(head), p.Stack, forge.Short(p.Source.Commit))
	return sourceChangedVerdict(why, "Plan the new commit."), nil
}

func sourceChangedVerdict(why, fix string) applyCheck {
	c := blockApply(ApplySourceChanged, diag.SavedPlan, http.StatusConflict, why, fix)
	c.supersede = why
	return c
}
