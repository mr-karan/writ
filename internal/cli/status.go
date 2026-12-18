package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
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
	pending := make(map[statusTarget]*server.PlanInfo, len(overview.Pending))
	for i, p := range overview.Pending {
		if len(p.Stacks) == 1 {
			pending[statusTarget{p.Env, p.Stacks[0].Stack}] = &overview.Pending[i]
		}
	}
	rows := make([]stackStatus, 0, len(overview.Stacks))
	for _, st := range overview.Stacks {
		if a.opts.Env != "" && st.Env != a.opts.Env {
			continue
		}
		row := stackStatus{target: statusTarget{st.Env, st.Stack}, plans: st.Plans, defaultPlan: pending[statusTarget{st.Env, st.Stack}]}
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
	}
	return a.printStatus(rows, overview.StacksMore)
}

func (a *App) printStatus(rows []stackStatus, more bool) error {
	out := a.humanOutput()
	var needsApply, drifted int
	for _, row := range rows {
		if row.defaultPlan != nil || row.drift == server.DriftUnapplied {
			needsApply++
		}
		if row.drift == server.DriftDrifted {
			drifted++
		}
	}
	fmt.Fprintf(out, "%s, %d waiting to apply, %d with drift.\n", plural(len(rows), "stack"), needsApply, drifted)
	if len(rows) == 0 {
		return nil
	}
	slices.SortStableFunc(rows, func(a, b stackStatus) int {
		priority := func(s stackStatus) int {
			switch {
			case s.drift == server.DriftDrifted:
				return 0
			case s.defaultPlan != nil || s.drift == server.DriftUnapplied:
				return 1
			case s.plans.Ready > 0:
				return 2
			default:
				return 3
			}
		}
		return cmp.Compare(priority(a), priority(b))
	})
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STACK\tENV\tSAVED\tDEFAULT BRANCH\tDRIFT")
	for _, row := range rows {
		branch := "-"
		if p := row.defaultPlan; p != nil {
			branch = p.Status + " " + cmp.Or(p.ID, p.Ref)
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", row.target.stack, row.target.env, row.plans.Ready, branch, dash(row.drift))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if more {
		fmt.Fprintln(out, "More stacks are available. Try narrowing the environment with writ status --env ENV.")
	}
	return nil
}
