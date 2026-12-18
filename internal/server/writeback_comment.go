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
	"unicode/utf8"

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
	// Unchanged are the stack@envs whose plan changes nothing and has
	// nothing else to say, which the comment lists on one line.
	Unchanged []stackView
	// AfterMerge is set for the comment on the merge commit's plans.
	AfterMerge bool
	// Older counts the plans that a newer plan of their stack@env
	// replaced, which the comment leaves out.
	Older int
	// More counts the stack@envs past maxCommentStacks.
	More int
	// MRURL links to the control UI page for all plans of this merge request
	// or pull request, "" when the UI is disabled.
	MRURL       string
	PullRequest bool
}

// stackView is one plan as the comment shows it.
type stackView struct {
	Stack, Env string
	Status     control.PlanStatus
	ID         string
	URL        string
	Commit     string
	Verdict    ApplyVerdict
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
	// SkippedGate is set when the plan's job skipped the merge gate.
	SkippedGate bool
	// Error and Warning are why a plan that failed, or that OpenTofu
	// refused, did, as planFailure says.
	Error, Warning string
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
	if commit == "" {
		plans = keepRunOutcomes(plans, runs)
	}
	views, older, err := s.newestViews(ctx, plans, runs)
	if err != nil {
		return "", err
	}
	v := commentView{AfterMerge: commit == "", MRURL: s.mergeRequestLink(repo.Name, n), PullRequest: repo.Kind == control.GitHub}
	if commit != "" {
		v.Stacks, v.Unchanged = splitUnchanged(views)
		v.Older = older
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
	for i, m := range views {
		for _, p := range plans {
			if p.Stack == m.Stack && p.Env == m.Env {
				r, ok := reviewed[[2]string{p.Stack, p.Env}]
				views[i].Compare = compareWords(r, p, ok)
				break
			}
		}
	}
	v.Merged, v.Unchanged = splitUnchanged(views)
	v.Merged = v.Merged[:min(len(v.Merged), maxCommentStacks)]
	return renderComment(v), nil
}

// splitUnchanged takes out of views the plans that change nothing and say
// nothing a reader should act on. A change to one shared module plans every
// stack that uses it, and those that come out the same would bury the rest.
func splitUnchanged(views []stackView) (rest, unchanged []stackView) {
	for _, v := range views {
		if v.Status == control.NoChanges && v.Run == nil && !v.SkippedGate &&
			(v.Policy == "" || v.Policy == policyPassed) && (v.Compare == "" || v.Compare == sameAsReviewed) {
			unchanged = append(unchanged, v)
		} else {
			rest = append(rest, v)
		}
	}
	return rest, unchanged
}

// keepRunOutcomes drops from plans, which are newest first, each plan the
// default branch planner made that has no run while an older plan of its
// stack@env has one. The planner plans the merged commit again when an
// apply ends, and that plan would otherwise hide how the apply went.
func keepRunOutcomes(plans []control.Plan, runs map[string]control.Run) []control.Plan {
	ran := map[[2]string]bool{}
	var keep []control.Plan
	for _, p := range slices.Backward(plans) {
		k := [2]string{p.Stack, p.Env}
		_, hasRun := runs[p.ID]
		hasRun = hasRun && p.ID != ""
		if !hasRun && ran[k] && p.Author.Person == control.DefaultPlanPerson {
			continue
		}
		ran[k] = ran[k] || hasRun
		keep = append(keep, p)
	}
	slices.Reverse(keep)
	return keep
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
			Policy: policyOutcome(p.Policy), Warnings: tofuWarnings(p.Text), DataLoss: slices.Contains(p.Risks, authz.RiskDataLoss), SkippedGate: skippedGate(p.Origin)}
		if p.Status == control.Failed || p.Status == control.RefusedPlan && v.Policy != "denied" {
			v.Error, v.Warning = planFailure(p)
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
		if v.Run == nil && v.Status != control.Planning {
			check, err := s.applyGate(ctx, p, nil, applyOptions{})
			if err != nil {
				return nil, 0, err
			}
			v.Verdict = check.ApplyVerdict
			if check.newer != "" {
				v.NewerURL = s.planLink(check.newer)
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

// sameAsReviewed is compareWords of a plan that matches the reviewed one.
const sameAsReviewed = "Same resource addresses and actions as the reviewed plan."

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
		return sameAsReviewed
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
	if v.AfterMerge {
		b.WriteString("**Merged.**\n\n")
	}
	if len(v.Merged) > 0 {
		for _, m := range v.Merged {
			line := fmt.Sprintf("- %s in %s: %s", code(m.Stack), code(m.Env), mergedWords(m))
			if m.Error != "" {
				line += " " + errorWords(m.Error)
			}
			if m.DataLoss {
				line += " Risk: `data-loss`."
			}
			if m.Compare != "" && m.Run == nil && (m.Status == control.Ready || m.Status == control.NoChanges) {
				line += " " + m.Compare
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}
	for _, st := range v.Stacks {
		fmt.Fprintf(&b, "#### %s in %s: %s\n\n", code(st.Stack), code(st.Env), statusWords(st))
		plan := "Plan"
		if st.URL != "" {
			plan = "[Plan](" + linkURL(st.URL) + ")"
		}
		if st.Commit != "" {
			plan += " of " + code(forge.Short(st.Commit))
		}
		var facts []string
		if r := st.Resources; r != nil {
			facts = append(facts, countWords(*r))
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
		if st.Error != "" {
			facts = append(facts, errorWords(st.Error))
		}
		if len(facts) > 0 {
			plan += ": " + strings.Join(facts, " ")
		} else {
			plan += "."
		}
		b.WriteString(plan + "\n\n")
		if st.Warning != "" {
			b.WriteString("Warning: " + commentSentence(st.Warning) + "\n\n")
		}
		if st.SkippedGate {
			b.WriteString("Planned with `--skip-merge-gate`: the plan may include changes merged to the default branch that are not applied yet.\n\n")
		}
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
	if len(v.Unchanged) > 0 {
		b.WriteString(unchangedWords(v.Unchanged) + "\n\n")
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
	if line := mrLinkLine(v); line != "" {
		b.WriteString(line + "\n\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func mrLinkLine(v commentView) string {
	if v.MRURL == "" {
		return ""
	}
	label := "All plans of this merge request"
	if v.PullRequest {
		label = "All plans of this pull request"
	}
	return markdownLink(label, v.MRURL)
}

// fitComment prepends marker to body within limit bytes, keeping footer
// intact when the comment must be cut.
func fitComment(marker, body, footer string, limit int) string {
	prefix := marker + "\n"
	if len(prefix)+len(body) <= limit {
		return prefix + body
	}
	trimmed := body
	if footer != "" {
		trimmed = strings.TrimRight(strings.TrimSuffix(trimmed, footer+"\n"), "\n")
	}
	suffix := "\n\n_Comment truncated._\n"
	if footer != "" {
		suffix = "\n\n_Comment truncated._\n\n" + footer + "\n"
	}
	budget := limit - len(prefix) - len(suffix)
	if budget <= 0 {
		if footer != "" && len(prefix)+len(footer)+1 <= limit {
			return prefix + footer + "\n"
		}
		return prefix
	}
	cut := cutUTF8(trimmed, budget)
	if nl := strings.LastIndexByte(cut, '\n'); nl > 0 {
		cut = cut[:nl]
	}
	return prefix + strings.TrimRight(cut, "\n") + suffix
}

func cutUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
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

// planFailure is why plan p, which failed or which OpenTofu refused, did,
// from its masked document: the first error after the first diagnostic,
// which says how the step, or Writ, failed, or that one when no error
// follows it; and the warning of a withheld preview.
func planFailure(p control.Plan) (errText, warning string) {
	var doc struct {
		Diagnostics []Diagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(p.Document, &doc) != nil {
		return "", ""
	}
	withheld := withheldSetting(p.Env, p.PreviewEnv, p.NoRefresh) + ", so "
	legacyWithheld := legacyWithheldSetting(p.Env, p.PreviewEnv, p.NoRefresh) + ", so "
	var errs []string
	for _, d := range doc.Diagnostics {
		switch {
		case d.Severity == "error":
			errs = append(errs, d.Message)
		case p.Withheld() && warning == "" && (strings.HasPrefix(d.Message, withheld) || strings.HasPrefix(d.Message, legacyWithheld)):
			warning = d.Message
		}
	}
	switch len(errs) {
	case 0:
	case 1:
		errText = errs[0]
	default:
		errText = errs[1]
	}
	return errText, warning
}

// errorWords is a plan's error as a comment shows it.
func errorWords(text string) string {
	return "Error " + code(clip(text, maxCommentError)) + "."
}

// markdownLink is text linked to u, or text alone when u is "".
func markdownLink(text, u string) string {
	if u == "" {
		return text
	}
	return "[" + text + "](" + linkURL(u) + ")"
}

func blockedWords(st stackView) string {
	text := commentSentence(st.Verdict.Text())
	if st.NewerURL != "" {
		return commentSentence(st.Verdict.Sentence) + ". " + markdownLink("Open the newer plan", st.NewerURL) + "."
	}
	return text
}

// Git refs and plan details can contain markup or mentions.
func commentSentence(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "@", "&#64;", "#", "&#35;", "[", "&#91;", "]", "&#93;", "`", "&#96;", "*", "&#42;", "_", "&#95;").Replace(strings.Join(strings.Fields(text), " "))
}

func statusWords(st stackView) string {
	switch {
	case st.Run != nil:
		return runWords(*st.Run)
	case st.Status == control.Planning:
		return "planning: this comment updates when the plan ends"
	case st.Status == control.Preview, st.Status == control.Ready && (st.Verdict.Allowed() || st.Verdict.Reason == ApplyNotDefaultBranch):
		return "Preview only. Merge on the Git host, then apply the default-branch plan."
	default:
		return blockedWords(st)
	}
}

func mergedWords(st stackView) string {
	switch {
	case st.Run != nil:
		return runWords(*st.Run)
	case st.Status == control.Planning:
		return "planning the merged commit: this comment updates when the plan ends"
	case !st.Verdict.Allowed():
		return blockedWords(st)
	case st.URL != "":
		return "Ready to apply. Open the " + markdownLink("merged plan", st.URL) + " and choose **Apply this plan**."
	default:
		return "Ready to apply. Run " + code("writ apply --remote "+st.ID) + "."
	}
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

// countWords counts a plan's changes. Most plans forget nothing, so only a
// plan that does says so, with what happens to the objects it forgets.
func countWords(r notify.Resources) string {
	text := fmt.Sprintf("%d to add, %d to change, %d to replace, %d to destroy, %d to import", r.Create, r.Update, r.Replace, r.Delete, r.Import)
	switch {
	case r.Forget == 1:
		text += ", 1 to forget (leaves the state, not destroyed)"
	case r.Forget > 1:
		text += fmt.Sprintf(", %d to forget (leave the state, not destroyed)", r.Forget)
	}
	return text + "."
}

// unchangedWords names the stack@envs whose plans change nothing, each
// linked to its plan.
func unchangedWords(stacks []stackView) string {
	noun := "stacks"
	if len(stacks) == 1 {
		noun = "stack"
	}
	var names []string
	for _, st := range stacks[:min(len(stacks), maxCommentStacks)] {
		name := code(st.Stack) + " in " + code(st.Env)
		if st.URL != "" {
			name += " (" + markdownLink("plan", st.URL) + ")"
		}
		names = append(names, name)
	}
	if more := len(stacks) - len(names); more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	return fmt.Sprintf("**No changes in %d %s:** %s.", len(stacks), noun, strings.Join(names, ", "))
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
