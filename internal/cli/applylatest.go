package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

func (a *App) selectApplyPlan(ctx context.Context, o RemoteApplyOptions) (*remote, []byte, *server.PlanInfo, error) {
	if !o.Yes && !isTerminal(a.opts.Stdin) {
		return nil, nil, nil, usageHintf("writ apply --yes", "apply needs a terminal to confirm the selected plan")
	}
	r, err := a.remote(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	wt, err := a.stackWorkTree(ctx, r)
	if err != nil {
		return nil, nil, nil, usageHintf("writ --dir STACK_DIRECTORY apply", "find the stack: %v", err)
	}
	if o.Stack != "" && o.Stack != wt.name {
		return nil, nil, nil, usageHintf("writ --dir STACK_DIRECTORY apply", "--stack %s does not match %s in this directory", o.Stack, wt.name)
	}
	env, err := a.stackEnvironment(ctx, r, wt.name, "apply")
	if err != nil {
		return nil, nil, nil, err
	}
	doc, plan, err := a.defaultBranchPlan(ctx, r, *wt.repo, env, wt.name)
	if err == nil {
		r.explain("Plan", plan.ID, "latest applicable plan of "+wt.repo.DefaultBranch)
	}
	return r, doc, plan, err
}

func (a *App) defaultBranchPlan(ctx context.Context, r *remote, repo server.RepoInfo, env, stack string) ([]byte, *server.PlanInfo, error) {
	q := url.Values{"env": {env}, "stack": {stack}, "limit": {"200"}}
	ref := "refs/heads/" + repo.DefaultBranch
	replan := fmt.Sprintf("writ plan --default-branch --env %s --stack %s --repo %s", env, stack, repo.Name)
	for {
		page, err := r.planPage(ctx, q)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range page.Plans {
			if p.ID == "" || p.NewerPlan != "" || p.Source.Repo != repo.Name || p.Source.Ref != ref {
				continue
			}
			switch p.Status {
			case "approved", "pending", "no-changes":
			default:
				continue
			}
			doc, err := r.get(ctx, "/v1/plans/"+url.PathEscape(p.ID), remoteTimeout)
			if err != nil {
				return nil, nil, err
			}
			var plan server.RemotePlan
			if json.Unmarshal(doc, &plan) != nil || plan.Format != server.FormatRemotePlan || plan.Plan == nil || plan.Plan.ID != p.ID || len(plan.Plan.Stacks) != 1 || plan.Plan.Stacks[0].Stack != stack || plan.Plan.Env != env {
				return nil, nil, fmt.Errorf("writ serve did not return plan %s", p.ID)
			}
			p := plan.Plan
			switch {
			case p.ApplyVerdict != nil && p.ApplyVerdict.Reason == server.ApplyApprovalsMissing:
				a.try("writ show " + p.ID)
				return nil, nil, fmt.Errorf("plan %s cannot apply: %s", p.ID, p.ApplyVerdict.Text())
			case p.ApplyBlocked != "" && (p.ApplyVerdict == nil || p.ApplyVerdict.Reason != server.ApplyNoChanges):
				a.try(replan)
				return nil, nil, fmt.Errorf("plan %s cannot apply: %s", p.ID, p.ApplyBlocked)
			case p.Status == "pending":
				a.try("writ show " + p.ID)
				return nil, nil, fmt.Errorf("plan %s still needs approval", p.ID)
			case !plan.OK || p.Status != "approved" && p.Status != "no-changes":
				a.try(replan)
				return nil, nil, fmt.Errorf("plan %s is %s", p.ID, p.Status)
			}
			return doc, p, nil
		}
		if page.Next == "" {
			break
		}
		q.Set("cursor", page.Next)
	}
	a.try(replan)
	return nil, nil, fmt.Errorf("no saved plan can apply to %s@%s from %s's default branch %s", stack, env, repo.Name, repo.DefaultBranch)
}

func (a *App) confirmApply(o RemoteApplyOptions, p *server.PlanInfo, doc []byte) (bool, error) {
	if o.JSON && o.Yes {
		return true, nil
	}
	out := a.humanOutput()
	if o.JSON {
		out = humanOut(a.opts.Stderr)
	}
	var plan server.RemotePlan
	if err := json.Unmarshal(doc, &plan); err != nil {
		return false, err
	}
	fmt.Fprintf(out, "Plan %s for %s@%s is %s.\n", p.ID, p.Stacks[0].Stack, p.Env, p.Status)
	io.WriteString(out, plan.Text)
	if o.Yes {
		return true, nil
	}
	prompt := humanOut(a.opts.Stderr)
	fmt.Fprint(prompt, "Apply? [y/N] ")
	answer, err := bufio.NewReader(a.opts.Stdin).ReadString('\n')
	fmt.Fprintln(prompt)
	if err != nil && err != io.EOF {
		return false, fmt.Errorf("read apply confirmation: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	}
	if o.JSON {
		return false, a.printRemotePlan(true, doc, true)
	}
	fmt.Fprintln(out, "Apply cancelled.")
	return false, nil
}
