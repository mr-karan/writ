package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/forge"
)

// applyDefaultBranch checks that a request made the plan from its
// repository's default branch and that the branch's current head has
// the stack sources the plan read.
func (s *Server) applyDefaultBranch(ctx context.Context, p control.Plan) (applyCheck, error) {
	const merge = "Merge the change, then apply the default-branch plan."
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
	planCommand := fmt.Sprintf("writ plan --remote --default-branch --repo %s --stack %s --env %s", rp.Name, p.Stack, p.Env)
	if p.Source.Ref != ref || p.Source.RefCheck != control.OnRef {
		why := fmt.Sprintf("This plan is of %s and repository %s applies only plans of its default branch, %s",
			refWords(p.Source.Ref), rp.Name, rp.DefaultBranch)
		if p.Source.Ref != "" {
			return refuse(why, merge), nil
		}
		check := refuse(why, "Run "+planCommand+".")
		if link := s.planLink(p.ID); link != "" {
			check.Fix, check.FixPlan = "Open "+link+" and choose Plan again.", p.ID
		}
		return check, nil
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
	sources, err := s.commitSources(ctx, rp, c, live, p.Stack)
	if err != nil {
		return applyCheck{}, forgeRefusal(err)
	}
	if sources.Digest == p.SourceDigest {
		return applyCheck{}, nil
	}
	why := fmt.Sprintf("This plan is of %s at %s, and %s is now at %s, with different sources for %s",
		rp.DefaultBranch, forge.Short(p.Source.Commit), rp.DefaultBranch, forge.Short(live), p.Stack)
	id, status, err := s.store.DefaultPlanAt(ctx, p, live, sources.Digest, s.now())
	if err != nil {
		return applyCheck{}, err
	}
	key := cmp.Or(id, p.ID)
	link := s.planLink(key)
	fix := "Run " + planCommand + "."
	uiFix := "Open " + link + " and choose Plan again."
	switch {
	case status == control.Planning:
		fix = "Writ is planning the new head. Run " + planCommand + " to get the plan ID."
		uiFix = "Writ is planning the new head. Follow the plan at " + link + "."
	case status == control.NoChanges:
		fix = "The new plan changes no resource."
		uiFix = fix + " Open " + link + "."
	case id != "":
		fix = "Run writ apply --remote " + id + "."
		uiFix = "Open " + link + " and choose Apply this plan."
	}
	check := blockApply(ApplySourceChanged, diag.State, http.StatusConflict, why, fix)
	if link != "" {
		check.Fix, check.FixPlan = uiFix, key
	}
	return check, nil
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
