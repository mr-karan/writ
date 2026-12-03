package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"text/tabwriter"

	"github.com/mr-karan/writ/internal/server"
)

type statusTarget struct {
	env, stack string
}

type stackStatus struct {
	target      statusTarget
	plans       server.LiveCounts
	defaultPlan *server.PlanInfo
	drift       string
}

// Status shows the stacks with state or live plans the caller can read.
func (a *App) Status(ctx context.Context) (err error) {
	defer escapeError(&err, false)
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	doc, err := a.readForDisplay(ctx, r, "/v1/overview", false)
	if doc == nil {
		return err
	}
	var overview server.OverviewDoc
	if json.Unmarshal(doc, &overview) != nil || overview.Format != server.FormatOverview || !overview.OK {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatOverview)
	}
	rows := make([]stackStatus, 0, len(overview.Stacks))
	approved := 0
	for _, st := range overview.Stacks {
		if a.opts.Env != "" && st.Env != a.opts.Env {
			continue
		}
		row := stackStatus{target: statusTarget{st.Env, st.Stack}, plans: st.Plans}
		if st.Drift != nil {
			switch {
			case st.Drift.Check != nil:
				row.drift = st.Drift.Check.Status
			case st.Drift.OutsideWrite != nil:
				row.drift = server.DriftDrifted
			default:
				row.drift = "unchecked"
			}
		}
		rows = append(rows, row)
		approved += st.Plans.Approved
	}
	more := overview.StacksMore
	var plans []server.PlanInfo
	for _, pending := range overview.Pending {
		if a.opts.Env == "" || pending.Plan.Env == a.opts.Env {
			plans = append(plans, pending.Plan)
		}
	}
	if approved > 0 {
		q := url.Values{"status": {server.PlanApproved}, "limit": {"200"}}
		if a.opts.Env != "" {
			q.Set("env", a.opts.Env)
		}
		page, err := r.planPage(ctx, q)
		if err != nil {
			return err
		}
		plans = append(plans, page.Plans...)
		more = more || page.Next != ""
	}
	if len(plans) > 0 {
		repos, err := r.repositories(ctx)
		if err != nil {
			return err
		}
		branches := make(map[string]string, len(repos))
		for _, repo := range repos {
			branches[repo.Name] = "refs/heads/" + repo.DefaultBranch
		}
		defaultPlans := make(map[statusTarget]*server.PlanInfo)
		for _, p := range plans {
			if p.ID == "" || p.NewerPlan != "" || p.Source.Ref == "" || branches[p.Source.Repo] != p.Source.Ref || len(p.Stacks) != 1 {
				continue
			}
			key := statusTarget{p.Env, p.Stacks[0].Stack}
			if older := defaultPlans[key]; older == nil || p.RequestedAt > older.RequestedAt {
				defaultPlans[key] = &p
			}
		}
		for i := range rows {
			rows[i].defaultPlan = defaultPlans[rows[i].target]
		}
	}
	return a.printStatus(rows, more)
}

func (a *App) printStatus(rows []stackStatus, more bool) error {
	out := a.humanOutput()
	var needsApply, drifted int
	for _, row := range rows {
		if row.defaultPlan != nil && row.defaultPlan.Status == server.PlanApproved {
			needsApply++
		}
		if row.drift == server.DriftDrifted {
			drifted++
		}
	}
	fmt.Fprintf(out, "%s, %d ready to apply, %d with drift.\n", plural(len(rows), "stack"), needsApply, drifted)
	if len(rows) == 0 {
		return nil
	}
	slices.SortStableFunc(rows, func(a, b stackStatus) int {
		priority := func(s stackStatus) int {
			switch {
			case s.drift == server.DriftDrifted:
				return 0
			case s.defaultPlan != nil:
				return 1
			case s.plans.Pending > 0:
				return 2
			default:
				return 3
			}
		}
		return cmp.Compare(priority(a), priority(b))
	})
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STACK\tENV\tPENDING\tDEFAULT BRANCH\tDRIFT")
	for _, row := range rows {
		branch := "-"
		if p := row.defaultPlan; p != nil {
			branch = "Needs approval " + p.ID
			if p.Status == server.PlanApproved {
				branch = "Needs apply " + p.ID
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", row.target.stack, row.target.env, row.plans.Pending, branch, dash(row.drift))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if more {
		fmt.Fprintln(out, "More stacks or plans are available. Try narrowing the environment with writ status --env ENV.")
	}
	return nil
}
