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

// applyFromRefusal says why a live plan p may not apply under
// apply_from = "default-branch", "" when it may, with the ref it applies
// from: the default branch. A plan applies only when a request made it
// from its repository's default branch, and its commit is the head writ
// serve last read or has that head's sources of the plan's stack. When
// they differ, it reads the head from the forge once more, since a merge
// can be newer than the last poll.
func (s *Server) applyFromRefusal(ctx context.Context, p control.Plan) (why, ref string, err error) {
	if p.Source.Commit == "" || p.Source.Repo == "" {
		return fmt.Sprintf("plan %s is of files a client sent; this control plane applies only plans of a repository's default branch: merge the change, then apply the plan of the merged commit", p.ID), "", nil
	}
	rp, err := s.store.Repo(ctx, p.Source.Repo)
	if errors.Is(err, control.ErrNotFound) {
		return fmt.Sprintf("plan %s is of repository %s, which this control plane no longer reads, so it cannot tell whether the plan is of the default branch", p.ID, p.Source.Repo), "", nil
	}
	if err != nil {
		return "", "", err
	}
	ref = "refs/heads/" + rp.DefaultBranch
	commits, err := s.store.RefCommits(ctx, p.ID, rp.Name, ref)
	if err != nil {
		return "", "", err
	}
	if len(commits) == 0 {
		return fmt.Sprintf("plan %s is of %s; repository %s applies only plans of its default branch, %s: merge the change, then apply the plan of the merged commit",
			p.ID, refWords(p.Source.Ref), rp.Name, rp.DefaultBranch), "", nil
	}
	c, err := s.clientOf(rp)
	if err != nil {
		return "", "", &repoError{status: http.StatusConflict, class: diag.SavedPlan, msg: err.Error()}
	}
	same := func(head string) (bool, error) {
		if slices.Contains(commits, head) {
			return true, nil
		}
		sources, err := s.commitSources(ctx, rp, c, head, p.Stack)
		if err != nil {
			return false, forgeRefusal(err)
		}
		return sources.Digest == p.SourceDigest, nil
	}
	head := rp.Head
	if head != "" {
		if ok, err := same(head); ok || err != nil {
			return "", ref, err
		}
	}
	cctx, cancel := context.WithTimeout(ctx, forge.CallTimeout)
	live, err := c.Head(cctx, rp.ProjectID, rp.DefaultBranch)
	cancel()
	if err != nil {
		return "", "", forgeRefusal(err)
	}
	if live != head {
		if ok, err := same(live); ok || err != nil {
			return "", ref, err
		}
	}
	return fmt.Sprintf("plan %s is of %s at %s, and %s is now at %s, whose sources of %s differ: apply the plan of %s",
		p.ID, rp.DefaultBranch, forge.Short(commits[len(commits)-1]), rp.DefaultBranch, forge.Short(live), p.Stack, forge.Short(live)), "", nil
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
