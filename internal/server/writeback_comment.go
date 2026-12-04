package server

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/notify"
)

// A merge request's comment is made from Writ's own words and from what
// Writ keeps of each plan: its stack, env, status, counts, and the first
// addresses of its masked plan. Every name from a plan goes in a code
// span, so no stack name or address can add markup, a link, or a
// mention, and the comment reads the same on GitLab and GitHub. Every
// state ends with what to do next.

// commentView is what a merge request's comment shows.
type commentView struct {
	// Merged are the plans of the default branch's commit that the merge
	// made, one for each stack@env.
	Merged []stackView
	// Stacks are the newest plan of each stack@env the merge request's
	// own commits planned.
	Stacks []stackView
	// Older counts the plans that a newer plan of their stack@env
	// replaced, which the comment leaves out.
	Older int
	// More counts the stack@envs past maxCommentStacks.
	More int
	// TTL is how long a plan lives, as the config's plan_ttl sets it.
	TTL time.Duration
}

// stackView is one plan as the comment shows it.
type stackView struct {
	Stack, Env string
	Status     control.PlanStatus
	ID         string
	URL        string
	Commit     string
	// Branch is the branch the plan was made from, "" for a pull
	// request's ref.
	Branch string
	// Resources are its counts and first changes, nil for a plan that
	// has none.
	Resources *notify.Resources
	Removals  PlanRemovals
	Moves     []PlanMove
	Policy    string
	Warnings  int
	DataLoss  bool
	Run       *runView
	// NewerURL links the plan that replaced a superseded plan, "" when
	// none did.
	NewerURL string
	// Compare, on a plan of the merge commit, says how its changes
	// differ from the newest plan of its stack@env in the merge request.
	Compare string
}

// runView is the run of a plan.
type runView struct {
	Status control.RunStatus
	By     string
	At     time.Time
	URL    string
}

// mrComment renders the plans of one reviewed commit, or the default branch
// plans linked to the merge request when commit is empty.
func (s *Server) mrComment(ctx context.Context, repo control.Repo, n int64, commit string) (string, error) {
	now := s.now()
	kind, limit := control.MergeRequestPlanned, maxCommentPlans
	if commit == "" {
		kind, limit = control.MergeRequestMerged, maxMergedPlans
	}
	plans, err := s.store.MergeRequestPlans(ctx, repo.Name, n, kind, commit, now, limit)
	if err != nil || len(plans) == 0 {
		return "", err
	}
	var ids []string
	for _, p := range plans {
		if p.ID != "" {
			ids = append(ids, p.ID)
		}
	}
	runs, err := s.store.PlanRuns(ctx, ids)
	if err != nil {
		return "", err
	}
	views, older, err := s.newestViews(ctx, plans, runs)
	if err != nil {
		return "", err
	}
	v := commentView{TTL: s.cfg.PlanTTL}
	if commit != "" {
		v.Stacks, v.Older = views, older
		if len(v.Stacks) > maxCommentStacks {
			v.More, v.Stacks = len(v.Stacks)-maxCommentStacks, v.Stacks[:maxCommentStacks]
		}
		return renderComment(v), nil
	}

	planned, err := s.store.MergeRequestPlans(ctx, repo.Name, n, control.MergeRequestPlanned, "", now, maxCommentPlans)
	if err != nil {
		return "", err
	}
	// The plan reviewed for a stack@env is the newest of the merge
	// request's own.
	reviewed := map[[2]string]control.Plan{}
	for _, p := range planned {
		if _, ok := reviewed[[2]string{p.Stack, p.Env}]; !ok {
			reviewed[[2]string{p.Stack, p.Env}] = p
		}
	}
	v.Merged = views[:min(len(views), maxCommentStacks)]
	for i, m := range v.Merged {
		for _, p := range plans {
			if p.Stack == m.Stack && p.Env == m.Env {
				r, ok := reviewed[[2]string{p.Stack, p.Env}]
				v.Merged[i].Compare = compareWords(r, p, ok)
				break
			}
		}
	}
	return renderComment(v), nil
}

// newestViews is the newest of plans, which are newest first, for each
// stack@env, in the order the plans were made, and how many it left out.
func (s *Server) newestViews(ctx context.Context, plans []control.Plan, runs map[string]control.Run) ([]stackView, int, error) {
	seen := map[[2]string]bool{}
	var out []stackView
	older := 0
	for _, p := range plans {
		k := [2]string{p.Stack, p.Env}
		if seen[k] {
			older++
			continue
		}
		seen[k] = true
		v := stackView{Stack: p.Stack, Env: p.Env, Status: p.Status, ID: p.ID, URL: s.planLink(cmpOr(p.ID, p.Ref)), Commit: p.Source.Commit,
			Branch: strings.TrimPrefix(p.Source.Ref, "refs/heads/"), Policy: policyOutcome(p.Policy), Warnings: tofuWarnings(p.Text), DataLoss: slices.Contains(p.Risks, authz.RiskDataLoss)}
		if v.Branch == p.Source.Ref {
			v.Branch = ""
		}
		if p.Tofu != nil {
			v.Resources = planResources(p.Document)
			if doc, ok := readPlanGuidance(p.Document); ok {
				v.Removals, v.Moves = TofuRemovals(doc), TofuMoves(doc)
			}
		}
		if r, ok := runs[p.ID]; ok && p.ID != "" {
			by := r.Actor.Display
			if by == "" {
				by = r.Actor.Person
			}
			v.Run = &runView{Status: r.Status, By: by, At: r.EndedAt, URL: s.runLink(r.ID)}
		}
		// A live plan with a newer plan of its stack@env is stale: Writ
		// refuses to apply it, so the comment says it was replaced.
		if p.Status == control.Superseded || p.Status.Live() {
			newer := p.SupersededBy
			if newer == p.ID {
				newer = ""
			}
			if newer == "" {
				ref, err := s.staleRef(ctx, p)
				if err != nil {
					return nil, 0, err
				}
				if newer, err = s.store.NewerPlan(ctx, p, ref); err != nil {
					return nil, 0, err
				}
			}
			if newer != "" {
				v.Status, v.NewerURL = control.Superseded, s.planLink(newer)
			}
		}
		out = append(out, v)
	}
	// Oldest first reads in the order the merge request planned them.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, older, nil
}

// planChanges counts a masked plan's changes by action, and by action and
// address, nil when doc is not one Writ can read.
func planChanges(doc json.RawMessage) (map[string]int, map[string]int) {
	var p mask.Plan
	if len(doc) == 0 || json.Unmarshal(doc, &p) != nil {
		return nil, nil
	}
	kinds, each := map[string]int{}, map[string]int{}
	for _, c := range p.ResourceChanges {
		kind, _, err := TofuChange(c)
		if err != nil {
			return nil, nil
		}
		if kind == "" {
			continue
		}
		kinds[kind]++
		each[kind+"\x00"+c.Address]++
	}
	return kinds, each
}

// changeKinds are the actions in the order a comparison lists them.
var changeKinds = []string{"create", "update", "replace", "delete", "forget", "import"}

// compareWords says whether merged, the plan of the merge commit, makes
// the same resource changes as reviewed, the merge request's newest plan
// of the same stack@env; ok is false when the merge request has none.
func compareWords(reviewed, merged control.Plan, ok bool) string {
	if !ok {
		return "No plan of this stack was reviewed in this merge request."
	}
	rk, re := planChanges(reviewed.Document)
	mk, me := planChanges(merged.Document)
	if rk == nil || mk == nil {
		return ""
	}
	if maps.Equal(re, me) {
		return "Same resource addresses and actions as the reviewed plan."
	}
	var diff []string
	for _, k := range changeKinds {
		if rk[k] != mk[k] {
			diff = append(diff, fmt.Sprintf("%s %d (was %d)", k, mk[k], rk[k]))
		}
	}
	if len(diff) == 0 {
		return "Differs: the same counts, on other addresses."
	}
	return "Differs: " + strings.Join(diff, ", ") + "."
}

// renderComment writes a comment's visible Markdown.
func renderComment(v commentView) string {
	var b strings.Builder
	b.WriteString("### Writ plans\n\n")
	for _, st := range v.Merged {
		writeRemovals(&b, st, " after merge")
	}
	for _, st := range v.Stacks {
		writeRemovals(&b, st, "")
	}
	for _, st := range v.Merged {
		writeMoves(&b, st, " after merge")
	}
	for _, st := range v.Stacks {
		writeMoves(&b, st, "")
	}
	if len(v.Merged) > 0 {
		b.WriteString("**Merged.**\n\n")
		for _, m := range v.Merged {
			line := fmt.Sprintf("- %s in %s: %s", code(m.Stack), code(m.Env), mergedWords(m, v.TTL))
			if m.DataLoss {
				line += " Risk: `data-loss`."
			}
			if m.Compare != "" && m.Run == nil && (m.Status == control.Pending || m.Status == control.Approved || m.Status == control.NoChanges) {
				line += " " + m.Compare
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}
	for _, st := range v.Stacks {
		fmt.Fprintf(&b, "#### %s in %s: %s\n\n", code(st.Stack), code(st.Env), statusWords(st, v.TTL))
		plan := "Plan"
		if st.URL != "" {
			plan = "[Plan](" + linkURL(st.URL) + ")"
		}
		if st.Commit != "" {
			plan += " of " + code(forge.Short(st.Commit))
		}
		var facts []string
		if r := st.Resources; r != nil {
			facts = append(facts, fmt.Sprintf("%d to add, %d to change, %d to replace, %d to destroy, %d to import.", r.Create, r.Update, r.Replace, r.Delete, r.Import))
		}
		if st.DataLoss {
			facts = append(facts, "Risk: `data-loss`.")
		}
		if st.Policy != "" {
			facts = append(facts, "Policy "+st.Policy+".")
		}
		if st.Resources != nil {
			facts = append(facts, warningWords(st.Warnings))
		}
		if len(facts) > 0 {
			plan += ": " + strings.Join(facts, " ")
		} else {
			plan += "."
		}
		b.WriteString(plan + "\n\n")
		if r := st.Resources; r != nil && len(r.Changes) > 0 {
			extra := r.More - len(st.Removals.Changes)
			for _, c := range r.Changes {
				if len(st.Removals.Changes) > 0 && (c.Action == "delete" || c.Action == "replace") {
					extra++
					continue
				}
				fmt.Fprintf(&b, "- %s %s\n", c.Action, code(clip(c.Address, maxCommentAddress)))
			}
			if extra > 0 {
				fmt.Fprintf(&b, "- and %d more\n", extra)
			}
			b.WriteString("\n")
		}
	}
	var notes []string
	if v.Older == 1 {
		notes = append(notes, "1 stale plan is hidden: a newer plan of its stack replaced it.")
	} else if v.Older > 1 {
		notes = append(notes, fmt.Sprintf("%d stale plans are hidden: newer plans of their stacks replaced them.", v.Older))
	}
	if v.More > 0 {
		notes = append(notes, fmt.Sprintf("%d more stacks are on Writ.", v.More))
	}
	for _, n := range notes {
		b.WriteString("_" + n + "_\n\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func writeMoves(b *strings.Builder, st stackView, source string) {
	for _, move := range st.Moves {
		fmt.Fprintf(b, "**Looks like a rename in %s in %s%s.** Add this moved block and plan again.\n\n", code(st.Stack), code(st.Env), source)
		for line := range strings.SplitSeq(move.Block(), "\n") {
			fmt.Fprintf(b, "    %s\n", line)
		}
		b.WriteByte('\n')
	}
}

func writeRemovals(b *strings.Builder, st stackView, source string) {
	r := st.Removals
	if len(r.Changes) == 0 {
		return
	}
	fmt.Fprintf(b, "**%s in %s%s**\n\n", code(st.Stack), code(st.Env), source)
	if r.Destroyed > 0 {
		fmt.Fprintf(b, "**Destroys %d of %d resources.**\n\n", r.Destroyed, r.Existing)
	}
	for _, change := range r.Changes {
		fmt.Fprintf(b, "- %s %s", change.Kind, code(change.Address))
		for i, path := range change.ReplacePaths {
			if i == 0 {
				b.WriteString(" because of ")
			} else {
				b.WriteString(", ")
			}
			b.WriteString(code(path))
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
}

// markdownLink is text linked to u, or text alone when u is "".
func markdownLink(text, u string) string {
	if u == "" {
		return text
	}
	return "[" + text + "](" + linkURL(u) + ")"
}

// rerun is where to plan a stack again: on its branch, or in the merge
// request's pipeline for a pull request's ref.
func rerun(st stackView) string {
	if st.Branch == "" {
		return "re-run the writ-plan job of this merge request"
	}
	return "re-run the writ-plan job on " + code(st.Branch)
}

// endedWords is what a plan that can no longer be applied says, with what
// to do next, "" for a plan that still can.
func endedWords(st stackView, ttl time.Duration) string {
	switch st.Status {
	case control.Superseded:
		if st.NewerURL != "" {
			return "superseded: a newer plan replaced this one: " + markdownLink("plan", st.NewerURL)
		}
		return "superseded: the stack's state changed after this plan: " + rerun(st)
	case control.Expired:
		return "expired: plans expire after " + ttlWords(ttl) + ": " + rerun(st)
	case control.Failed, control.RefusedPlan:
		if st.Policy == "denied" {
			return "refused by policy: fix the code and push"
		}
		return string(st.Status) + ": fix the code and push"
	case control.Rejected:
		return "rejected: fix the code and push"
	}
	return ""
}

// statusWords is a merge request's plan's status, or its run's, with what
// to do next.
func statusWords(st stackView, ttl time.Duration) string {
	if st.Run != nil {
		return runWords(*st.Run)
	}
	if w := endedWords(st, ttl); w != "" {
		return w
	}
	switch st.Status {
	case control.Planning:
		return "planning: this comment updates when the plan ends"
	case control.Pending:
		if st.URL != "" {
			return "waiting for approval. Open the plan below and choose **Approve this plan**."
		}
		return "waiting for approval. Run " + code("writ approve --remote "+st.ID) + "."
	case control.Approved:
		return "approved. Merge when ready, then follow the post-merge Writ comment."
	case control.NoChanges:
		return "no changes: nothing to apply"
	}
	return string(st.Status)
}

// mergedWords is what a plan of the merge commit says, with what to do
// next.
func mergedWords(st stackView, ttl time.Duration) string {
	if st.Run != nil {
		return runWords(*st.Run)
	}
	plan := markdownLink("merged plan", st.URL)
	if st.URL != "" {
		switch {
		case st.Status == control.Expired:
			return "expired. Open the " + plan + " and choose **Plan again**."
		case st.Status == control.Superseded && st.NewerURL == "":
			return "superseded. Open the " + plan + " and choose **Plan again**."
		case st.Status == control.Pending:
			return "waiting for approval. Open the " + plan + " and choose **Approve this plan**. Once approved, choose **Apply this plan**."
		case st.Status == control.Approved:
			return "approved. Open the " + plan + " and choose **Apply this plan**. If the apply window is closed, reload the plan after it opens."
		}
	}
	if w := endedWords(st, ttl); w != "" {
		return w
	}
	switch st.Status {
	case control.Pending:
		return "waiting for approval. Run " + code("writ approve --remote "+st.ID) + "."
	case control.Approved:
		return "approved. Run " + code("writ apply --remote "+st.ID) + "."
	case control.NoChanges:
		return "nothing to apply: " + markdownLink("plan", st.URL) + "."
	case control.Planning:
		return "planning the merged commit: this comment updates when the plan ends"
	}
	return string(st.Status) + ": " + markdownLink("plan", st.URL)
}

// runWords is how a run went, with the person who started it, a link, and
// what to do next.
func runWords(r runView) string {
	by := ""
	if r.By != "" {
		by = " by " + code(r.By)
	}
	at := ""
	if !r.At.IsZero() {
		at = " at " + r.At.UTC().Format("2006-01-02 15:04 UTC")
	}
	switch r.Status {
	case control.RunApplied:
		return "applied" + by + at + " (" + markdownLink("run", r.URL) + ")"
	case control.RunFailed:
		if r.URL == "" {
			return "apply failed" + by + at + ". Fix the cause, then plan the default branch again."
		}
		return "apply failed" + by + at + ". Open the " + markdownLink("run", r.URL) + ". For a transient failure, choose **Retry** to create a new plan."
	}
	return "applying, started" + by + ": " + markdownLink("run", r.URL)
}

// ttlWords is a plan's lifetime as people say it: 24h, or 90m.
func ttlWords(d time.Duration) string {
	switch {
	case d >= time.Hour && d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d >= time.Minute && d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

func warningWords(n int) string {
	if n == 1 {
		return "1 OpenTofu warning."
	}
	return fmt.Sprintf("%d OpenTofu warnings.", n)
}

// code is s as a Markdown code span, whose content is never markup. A
// control character becomes a space, and the fence is longer than the
// longest run of backticks in s.
func code(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, s)
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") {
		s = " " + s + " "
	}
	return fence + s + fence
}

// linkURL is a link's destination with the characters that could end it
// escaped. Writ's own links are the only ones a comment has.
func linkURL(u string) string {
	return strings.NewReplacer("(", "%28", ")", "%29", " ", "%20", "<", "%3C", ">", "%3E").Replace(u)
}
