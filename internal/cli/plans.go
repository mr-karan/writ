package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"text/tabwriter"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/server"
)

// DefaultPlansLimit is how many plans `writ plans` lists without --limit.
const DefaultPlansLimit = 50

// PlansOptions are the filters of `writ plans --remote`. The environment
// is --env.
type PlansOptions struct {
	Stack, Status string
	Repo, Commit  string
	MergeRequest  int64
	// StartedBy is person or ci: what started the plans to list.
	StartedBy string
	Cursor    string
	Limit     int
	JSON      bool
}

// RemotePlans lists the plans the caller can read, newest first.
func (a *App) RemotePlans(ctx context.Context, o PlansOptions) (err error) {
	defer escapeError(&err, o.JSON)
	if o.Limit < 1 || o.Limit > 200 {
		return usagef("--limit must be 1 to 200, got %d", o.Limit)
	}
	switch o.StartedBy {
	case "", server.StartedByPerson, server.StartedByCI:
	case server.StartedByDrift:
		return usagef("--started-by must be person or ci: drift checks are not plans, and GET /v1/drift lists them")
	default:
		return usagef("--started-by must be person or ci, got %q", o.StartedBy)
	}
	if o.Status != "" && !slices.Contains(server.PlanStatuses, o.Status) {
		return usagef("--status must be one of %v, got %q", server.PlanStatuses, o.Status)
	}
	if o.Commit != "" && !forge.IsSHA(o.Commit) {
		return usageHintf("writ plans --commit $(git rev-parse HEAD)", "--commit must be a full commit SHA")
	}
	if o.MergeRequest < 0 {
		return usageHintf("writ plans --mr 42", "--mr must be a positive merge request number")
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	env := a.opts.Env
	if env == "" && r.dev && o.Commit == "" && o.MergeRequest == 0 && o.Repo == "" {
		env = server.DevEnv
	}
	q := url.Values{"limit": {strconv.Itoa(o.Limit)}}
	if env != "" {
		q.Set("env", env)
	}
	if o.MergeRequest > 0 {
		q.Set("merge_request", strconv.FormatInt(o.MergeRequest, 10))
	}
	if o.Stack != "" {
		if err := server.CheckStackName(o.Stack); err != nil {
			return usagef("--stack: %v", err)
		}
	}
	for k, v := range map[string]string{"stack": o.Stack, "status": o.Status, "started_by": o.StartedBy, "cursor": o.Cursor, "repo": o.Repo, "commit": o.Commit} {
		if v != "" {
			q.Set(k, v)
		}
	}
	doc, err := a.readForDisplay(ctx, r, "/v1/plans?"+q.Encode(), o.JSON)
	if doc == nil {
		return err
	}
	var page server.RemotePlans
	if err := json.Unmarshal(doc, &page); err != nil || page.Format != server.FormatRemotePlans {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatRemotePlans)
	}
	out := a.humanOutput()
	showSource := env == "" || o.Repo != "" || o.Commit != "" || o.MergeRequest != 0
	if showSource {
		fmt.Fprintf(out, "%s on this page.\n", plural(len(page.Plans), "plan"))
	}
	if len(page.Plans) == 0 && page.Next == "" {
		if !showSource {
			fmt.Fprintf(out, "No plan in %s that this token may read matches.\n", env)
		}
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if showSource {
		fmt.Fprintln(tw, "PLAN\tSTACK\tENV\tSTATUS\tREPOSITORY\tCOMMIT\tMR\tREQUESTED\tSTARTED BY\tBY")
	} else {
		fmt.Fprintln(tw, "PLAN\tREQUESTED\tSTACK\tSTATUS\tSTARTED BY\tBY")
	}
	for _, p := range page.Plans {
		stack := ""
		if len(p.Stacks) > 0 {
			stack = p.Stacks[0].Stack
		}
		id := cmp.Or(p.ID, p.Ref)
		by := escapeHuman(cmp.Or(p.Author.Display, p.Author.Person), false)
		if !showSource {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", id, p.RequestedAt, escapeHuman(stack, false), p.Status, p.StartedBy, by)
			continue
		}
		var origin struct {
			MergeRequest int64 `json:"merge_request"`
		}
		_ = json.Unmarshal(p.Origin, &origin)
		mr := "-"
		if origin.MergeRequest > 0 {
			mr = strconv.FormatInt(origin.MergeRequest, 10)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", id, escapeHuman(stack, false),
			p.Env, p.Status, dash(p.Source.Repo), dash(forge.Short(p.Source.Commit)), mr, p.RequestedAt, p.StartedBy, by)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if page.Next != "" {
		fmt.Fprintf(out, "More plans match: run the command again with --cursor %s\n", page.Next)
	}
	return nil
}

func (r *remote) planPage(ctx context.Context, q url.Values) (server.RemotePlans, error) {
	doc, err := r.get(ctx, "/v1/plans?"+q.Encode(), remoteTimeout)
	if err != nil {
		return server.RemotePlans{}, err
	}
	var page server.RemotePlans
	if json.Unmarshal(doc, &page) != nil || page.Format != server.FormatRemotePlans || !page.OK {
		return server.RemotePlans{}, fmt.Errorf("writ serve sent a body that is not %s", server.FormatRemotePlans)
	}
	return page, nil
}
