package server

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
)

// FormatMergeRequest is the document format of GET /v1/repos/{name}/merge-requests/{number}.
const FormatMergeRequest = "writ.merge-request/v0"

// MergeRequestDoc is GET /v1/repos/{name}/merge-requests/{number}: all
// readable plans of one merge request or pull request, with the current
// plan of each stack@env and the history by commit.
type MergeRequestDoc struct {
	Format       string               `json:"format"`
	OK           bool                 `json:"ok"`
	Repo         string               `json:"repo"`
	Project      string               `json:"project,omitempty"`
	Kind         string               `json:"kind"`
	Number       int64                `json:"number"`
	Title        string               `json:"title,omitempty"`
	URL          string               `json:"url,omitempty"`
	Merged       bool                 `json:"merged"`
	MergedBy     string               `json:"merged_by,omitempty"`
	NewestCommit string               `json:"newest_commit,omitempty"`
	Current      []MergeRequestStack  `json:"current"`
	Unchanged    []MergeRequestStack  `json:"unchanged"`
	Dropped      []MergeRequestStack  `json:"dropped"`
	Commits      []MergeRequestCommit `json:"commits"`
	Diagnostics  []Diagnostic         `json:"diagnostics"`
}

// MergeRequestStack is one stack@env's newest plan for a merge request or
// pull request, with its changes, policy outcome, run, and next action.
type MergeRequestStack struct {
	Stack       string              `json:"stack"`
	Env         string              `json:"env"`
	Ref         string              `json:"ref"`
	ID          string              `json:"id,omitempty"`
	Status      string              `json:"status"`
	Stale       bool                `json:"stale,omitempty"`
	Merged      bool                `json:"merged,omitempty"`
	Commit      string              `json:"commit,omitempty"`
	RequestedAt string              `json:"requested_at"`
	MadeAt      string              `json:"made_at,omitempty"`
	ExpiresAt   string              `json:"expires_at,omitempty"`
	Changes     int                 `json:"changes"`
	Counts      *MergeRequestCounts `json:"counts,omitempty"`
	Risks       []string            `json:"risks"`
	Policy      string              `json:"policy,omitempty"`
	Warnings    int                 `json:"warnings,omitempty"`
	SkippedGate bool                `json:"skipped_gate,omitempty"`
	Next        string              `json:"next"`
	Compare     string              `json:"compare,omitempty"`
	NewerPlan   string              `json:"newer_plan,omitempty"`
	Run         *MergeRequestRun    `json:"run,omitempty"`
}

// MergeRequestCounts breaks down a plan's resource changes by action.
type MergeRequestCounts struct {
	Create  int `json:"create"`
	Update  int `json:"update"`
	Replace int `json:"replace"`
	Delete  int `json:"delete"`
	Import  int `json:"import"`
	Forget  int `json:"forget,omitempty"`
}

// MergeRequestRun is the apply run of a merge request's plan.
type MergeRequestRun struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	By        string `json:"by,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	Override  bool   `json:"override,omitempty"`
}

// MergeRequestCommit groups all readable plans of one commit of a merge
// request or pull request.
type MergeRequestCommit struct {
	Commit string             `json:"commit"`
	At     string             `json:"at"`
	Merged bool               `json:"merged,omitempty"`
	Plans  []MergeRequestPlan `json:"plans"`
}

// MergeRequestPlan is one historical plan entry under a commit.
type MergeRequestPlan struct {
	Ref         string           `json:"ref"`
	ID          string           `json:"id,omitempty"`
	Stack       string           `json:"stack"`
	Env         string           `json:"env"`
	Status      string           `json:"status"`
	Stale       bool             `json:"stale,omitempty"`
	Merged      bool             `json:"merged,omitempty"`
	Changes     int              `json:"changes"`
	Risks       []string         `json:"risks"`
	Policy      string           `json:"policy,omitempty"`
	RequestedAt string           `json:"requested_at"`
	MadeAt      string           `json:"made_at,omitempty"`
	Run         *MergeRequestRun `json:"run,omitempty"`
}

// mergeRequestLink is the control UI URL for merge request or pull request
// number of repo, "" when the UI is disabled or the URL is unset.
func (s *Server) mergeRequestLink(repo string, number int64) string {
	if repo == "" || number < 1 {
		return ""
	}
	return s.link("/ui/repos/" + url.PathEscape(repo) + "/merge-requests/" + strconv.FormatInt(number, 10))
}

// mergeRequestWebURL builds the Git host page URL from the repository's
// stored WebURL and forge kind, without contacting the Git host.
func mergeRequestWebURL(rp control.Repo, number int64) string {
	if rp.WebURL == "" || number < 1 {
		return ""
	}
	base := strings.TrimSuffix(rp.WebURL, "/")
	n := strconv.FormatInt(number, 10)
	switch rp.Kind {
	case control.GitLab:
		return base + "/-/merge_requests/" + n
	case control.GitHub:
		return base + "/pull/" + n
	}
	return ""
}

// parseMRNumber parses a positive base-10 merge request number without signs
// or leading zeros.
func parseMRNumber(raw string) (int64, bool) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != raw {
		return 0, false
	}
	return n, true
}

// getMergeRequest is GET /v1/repos/{name}/merge-requests/{number}.
// An unknown repository, an unknown request number, and a request with no
// readable plan all return the same 404 answer so the route reveals nothing.
func (s *Server) getMergeRequest(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	req.entry.Op = string(authz.Read)
	name := r.PathValue("name")
	rawNum := r.PathValue("number")
	n, ok := parseMRNumber(rawNum)
	if !ok {
		s.refuse(w, r, FormatMergeRequest, diag.Usage, http.StatusNotFound, "%q is not a merge request number", trunc(rawNum))
		return
	}
	notFound := func() {
		s.refuse(w, r, FormatMergeRequest, diag.Usage, http.StatusNotFound, "no plans for merge request %d of %s", n, trunc(name))
	}
	if !nameRE.MatchString(name) {
		notFound()
		return
	}
	readable, ok := s.listScope(w, r, FormatMergeRequest, "", "")
	if !ok {
		return
	}
	if len(readable.Envs) == 0 {
		notFound()
		return
	}
	ctx := r.Context()
	rp, err := s.store.Repo(ctx, name)
	if errors.Is(err, control.ErrNotFound) {
		notFound()
		return
	}
	if err != nil {
		s.dbFailed(w, r, FormatMergeRequest, err)
		return
	}
	now := s.now()
	rawRows, err := s.store.MergeRequestAllPlans(ctx, rp, n, readable, now)
	if err != nil {
		s.dbFailed(w, r, FormatMergeRequest, err)
		return
	}
	teams := req.principal.teams
	var rows []control.MergeRequestPlanRow
	for _, row := range rawRows {
		if s.cfg.Policy.Decide(teams, authz.Read, []string{row.Plan.Stack}, row.Plan.Env, nil).Allowed {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		notFound()
		return
	}
	var planIDs []string
	seenID := map[string]bool{}
	for _, row := range rows {
		if id := row.Plan.ID; id != "" && !seenID[id] {
			seenID[id] = true
			planIDs = append(planIDs, id)
		}
	}
	runs, err := s.store.PlanRuns(ctx, planIDs)
	if err != nil {
		s.dbFailed(w, r, FormatMergeRequest, err)
		return
	}

	var planned, merged []control.Plan
	for _, row := range rows {
		if row.Planned {
			planned = append(planned, row.Plan)
		}
		if row.Merged {
			merged = append(merged, row.Plan)
		}
	}
	afterMerge := len(merged) > 0
	var newestCommit string
	for _, p := range planned {
		if p.Source.Commit != "" {
			newestCommit = p.Source.Commit
			break
		}
	}

	// Select the current plan of each stack@env using the same rules as mrComment.
	type stackPick struct {
		plan   control.Plan
		merged bool
	}
	picked := map[[2]string]stackPick{}
	var activeOrder [][2]string
	addActive := func(p control.Plan, isMerged bool) {
		k := [2]string{p.Stack, p.Env}
		if _, exists := picked[k]; exists {
			return
		}
		picked[k] = stackPick{plan: p, merged: isMerged}
		activeOrder = append(activeOrder, k)
	}

	var keptMerged []control.Plan
	if afterMerge {
		keptMerged = keepRunOutcomes(merged, runs)
		for _, p := range keptMerged {
			addActive(p, true)
		}
	}
	for _, p := range planned {
		if newestCommit != "" && p.Source.Commit != newestCommit {
			continue
		}
		addActive(p, false)
	}

	// Stacks planned on earlier commits that the newest commit did not plan
	// (and that have no merged plan) are kept separate so they never look current.
	var droppedPlans []control.Plan
	seenDropped := map[[2]string]bool{}
	for _, p := range planned {
		k := [2]string{p.Stack, p.Env}
		if _, isActive := picked[k]; isActive || seenDropped[k] {
			continue
		}
		seenDropped[k] = true
		droppedPlans = append(droppedPlans, p)
	}

	// Reviewed plan per stack@env (newest across all MR commits) for compareWords after merge.
	reviewed := map[[2]string]control.Plan{}
	if afterMerge {
		for _, p := range planned {
			k := [2]string{p.Stack, p.Env}
			if _, exists := reviewed[k]; !exists {
				reviewed[k] = p
			}
		}
	}

	// Collect all refs that need documents, text, or apply-conflict checks in one batch query.
	var detailRefs []string
	seenRef := map[string]bool{}
	addRef := func(ref string) {
		if ref != "" && !seenRef[ref] {
			seenRef[ref] = true
			detailRefs = append(detailRefs, ref)
		}
	}
	for _, k := range activeOrder {
		sp := picked[k]
		addRef(sp.plan.Ref)
		if sp.merged {
			if rev, ok := reviewed[k]; ok {
				addRef(rev.Ref)
			}
		}
	}
	for _, p := range droppedPlans {
		addRef(p.Ref)
	}
	// Also include live ready plans in history so their stale flag is accurate.
	for _, row := range rows {
		if row.Plan.Status.Live() && row.Plan.SupersededBy == "" {
			addRef(row.Plan.Ref)
		}
	}
	details, err := s.store.MergeRequestPlanDetails(ctx, detailRefs)
	if err != nil {
		s.dbFailed(w, r, FormatMergeRequest, err)
		return
	}

	activeViews := make([]stackView, 0, len(activeOrder))
	byStackKey := map[[2]string]MergeRequestStack{}
	for _, k := range activeOrder {
		sp := picked[k]
		p := sp.plan
		d := details[p.Ref]
		p.Document, p.Text = d.Document, d.Text
		compare := ""
		if sp.merged {
			rev, hasRev := reviewed[k]
			if hasRev {
				rd := details[rev.Ref]
				rev.Document = rd.Document
			}
			compare = compareWords(rev, p, hasRev)
		}
		sv, ms := s.mrStackOf(rp, p, d, runs, sp.merged, compare)
		activeViews = append(activeViews, sv)
		byStackKey[k] = ms
	}

	restViews, unchangedViews := splitUnchanged(activeViews)
	current := make([]MergeRequestStack, 0, len(restViews))
	for _, sv := range restViews {
		current = append(current, byStackKey[[2]string{sv.Stack, sv.Env}])
	}
	slices.SortFunc(current, func(a, b MergeRequestStack) int {
		if c := cmp.Compare(mrStackPriority(a), mrStackPriority(b)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Stack, b.Stack); c != 0 {
			return c
		}
		return cmp.Compare(a.Env, b.Env)
	})

	unchanged := make([]MergeRequestStack, 0, len(unchangedViews))
	for _, sv := range unchangedViews {
		unchanged = append(unchanged, byStackKey[[2]string{sv.Stack, sv.Env}])
	}
	slices.SortFunc(unchanged, func(a, b MergeRequestStack) int {
		if c := cmp.Compare(a.Stack, b.Stack); c != 0 {
			return c
		}
		return cmp.Compare(a.Env, b.Env)
	})

	dropped := make([]MergeRequestStack, 0, len(droppedPlans))
	for _, p := range droppedPlans {
		d := details[p.Ref]
		p.Document, p.Text = d.Document, d.Text
		_, ms := s.mrStackOf(rp, p, d, runs, false, "")
		dropped = append(dropped, ms)
	}
	slices.SortFunc(dropped, func(a, b MergeRequestStack) int {
		if c := cmp.Compare(a.Stack, b.Stack); c != 0 {
			return c
		}
		return cmp.Compare(a.Env, b.Env)
	})

	// Build commit history newest first.
	type commitKey struct {
		commit string
		merged bool
	}
	commitIdx := map[commitKey]int{}
	var commits []MergeRequestCommit
	addHistory := func(p control.Plan, isMerged bool) {
		ck := commitKey{commit: p.Source.Commit, merged: isMerged}
		idx, exists := commitIdx[ck]
		if !exists {
			idx = len(commits)
			commitIdx[ck] = idx
			at := p.RequestedAt
			if !p.MadeAt.IsZero() {
				at = p.MadeAt
			}
			commits = append(commits, MergeRequestCommit{
				Commit: p.Source.Commit,
				At:     stamp(at),
				Merged: isMerged,
				Plans:  []MergeRequestPlan{},
			})
		}
		d := details[p.Ref]
		stale := p.Status.Live() && ((p.SupersededBy != "" && p.SupersededBy != p.ID) || (p.Tofu != nil && d.Newer != ""))
		hp := MergeRequestPlan{
			Ref:         p.Ref,
			ID:          p.ID,
			Stack:       p.Stack,
			Env:         p.Env,
			Status:      string(p.Status),
			Stale:       stale,
			Merged:      isMerged,
			Changes:     p.Changes,
			Risks:       orEmpty(p.Risks),
			Policy:      policyOutcome(p.Policy),
			RequestedAt: stamp(p.RequestedAt),
			MadeAt:      stamp(p.MadeAt),
			Run:         mrRunOf(p, runs),
		}
		commits[idx].Plans = append(commits[idx].Plans, hp)
	}
	for _, row := range rows {
		if row.Merged {
			addHistory(row.Plan, true)
		}
		if row.Planned {
			addHistory(row.Plan, false)
		}
	}
	for i := range commits {
		slices.SortStableFunc(commits[i].Plans, func(a, b MergeRequestPlan) int {
			if c := cmp.Compare(a.Stack, b.Stack); c != 0 {
				return c
			}
			return cmp.Compare(a.Env, b.Env)
		})
	}

	var title, extURL, mergedBy string
	for _, p := range merged {
		if p.Merge.Number == n {
			if title == "" && p.Merge.Title != "" {
				title = p.Merge.Title
			}
			if extURL == "" && p.Merge.URL != "" {
				extURL = p.Merge.URL
			}
			if mergedBy == "" && p.Merge.Display != "" {
				mergedBy = p.Merge.Display
			}
		}
	}
	if extURL == "" {
		extURL = mergeRequestWebURL(rp, n)
	}

	req.entry.Decision = control.Allowed
	doc := MergeRequestDoc{
		Format:       FormatMergeRequest,
		OK:           true,
		Repo:         rp.Name,
		Project:      rp.Project,
		Kind:         string(rp.Kind),
		Number:       n,
		Title:        title,
		URL:          extURL,
		Merged:       afterMerge,
		MergedBy:     mergedBy,
		NewestCommit: newestCommit,
		Current:      current,
		Unchanged:    unchanged,
		Dropped:      dropped,
		Commits:      commits,
		Diagnostics:  []Diagnostic{},
	}
	s.reply(w, http.StatusOK, doc)
}

func mrRunOf(p control.Plan, runs map[string]control.Run) *MergeRequestRun {
	if p.ID == "" {
		return nil
	}
	r, ok := runs[p.ID]
	if !ok {
		return nil
	}
	by := r.Actor.Display
	if by == "" {
		by = r.Actor.Person
	}
	return &MergeRequestRun{
		ID:        r.ID,
		Status:    string(r.Status),
		By:        by,
		StartedAt: stamp(r.StartedAt),
		EndedAt:   stamp(r.EndedAt),
		Override:  r.Override != "",
	}
}

// mrStackOf builds the shared stackView (for splitUnchanged) and the API
// MergeRequestStack for one plan using batch-fetched details, matching
// applyGate(ctx, p, nil, applyOptions{}) without per-plan queries.
func (s *Server) mrStackOf(rp control.Repo, p control.Plan, d control.PlanDetail, runs map[string]control.Run, isMerged bool, compare string) (stackView, MergeRequestStack) {
	sv := stackView{
		Stack:       p.Stack,
		Env:         p.Env,
		Status:      p.Status,
		ID:          p.ID,
		Commit:      p.Source.Commit,
		Policy:      policyOutcome(p.Policy),
		Warnings:    tofuWarnings(p.Text),
		DataLoss:    slices.Contains(p.Risks, authz.RiskDataLoss),
		SkippedGate: skippedGate(p.Origin),
		Compare:     compare,
	}
	var counts *MergeRequestCounts
	if p.Tofu != nil {
		if r := planResources(p.Document); r != nil {
			sv.Resources = r
			counts = &MergeRequestCounts{
				Create:  r.Create,
				Update:  r.Update,
				Replace: r.Replace,
				Delete:  r.Delete,
				Import:  r.Import,
				Forget:  r.Forget,
			}
		}
	}
	mrRun := mrRunOf(p, runs)
	if mrRun != nil {
		r := runs[p.ID]
		sv.Run = &runView{Status: r.Status, By: mrRun.By, At: r.EndedAt}
	}
	var newerID string
	var stale bool
	if sv.Run == nil && p.Status != control.Planning {
		check := s.batchApplyVerdict(rp, p, d)
		sv.Verdict = check.ApplyVerdict
		newerID = check.newer
		if p.Status.Live() && check.Reason == ApplyStale {
			stale = true
		}
	}
	next := mrNextText(sv, isMerged, newerID)
	ms := MergeRequestStack{
		Stack:       p.Stack,
		Env:         p.Env,
		Ref:         p.Ref,
		ID:          p.ID,
		Status:      string(p.Status),
		Stale:       stale,
		Merged:      isMerged,
		Commit:      p.Source.Commit,
		RequestedAt: stamp(p.RequestedAt),
		MadeAt:      stamp(p.MadeAt),
		ExpiresAt:   stamp(p.ExpiresAt),
		Changes:     p.Changes,
		Counts:      counts,
		Risks:       orEmpty(p.Risks),
		Policy:      sv.Policy,
		Warnings:    sv.Warnings,
		SkippedGate: sv.SkippedGate,
		Next:        next,
		Compare:     compare,
		NewerPlan:   newerID,
		Run:         mrRun,
	}
	return sv, ms
}

// batchApplyVerdict computes the same applyCheck as applyGate(ctx, p, nil,
// applyOptions{}) using pre-fetched repo and PlanDetail data.
func (s *Server) batchApplyVerdict(rp control.Repo, p control.Plan, d control.PlanDetail) applyCheck {
	if _, ok := s.envOf(p.Env); !ok {
		return blockApply(ApplyNoEnvironment, diag.Usage, http.StatusConflict,
			"This plan's environment is no longer configured", "Ask an administrator to check the environment.")
	}
	if d.MovedTo != "" {
		return movedStateVerdict(&control.MovedStateError{Env: p.Env, From: p.Stack, To: d.MovedTo})
	}
	if p.Status == control.NoChanges {
		return planStatusVerdict(p)
	}
	if p.Status == control.Preview {
		if !onDefaultBranch(p.Source, rp.DefaultBranch) || p.Withheld() {
			return blockApply(ApplyNotDefaultBranch, diag.State, http.StatusConflict,
				"This plan is a preview of "+refWords(p.Source.Ref),
				"Merge the change, then apply the default-branch plan.")
		}
		return planStatusVerdict(p)
	}
	if !p.Status.Live() {
		c := planStatusVerdict(p)
		if c.Reason == ApplySuperseded && c.newer == "" && p.Tofu != nil {
			c.newer = d.Newer
		}
		return c
	}
	if p.ID == "" {
		return planStatusVerdict(p)
	}
	if p.SupersededBy != "" && p.SupersededBy != p.ID {
		return conflictVerdict(p, control.ApplyConflict{Newer: p.SupersededBy})
	}
	if p.Tofu != nil && d.Newer != "" {
		return conflictVerdict(p, control.ApplyConflict{Newer: d.Newer})
	}
	if d.OverlapRun != "" {
		return conflictVerdict(p, control.ApplyConflict{Run: d.OverlapRun, State: "run " + d.OverlapRun + " applied to " + p.Stack + "@" + p.Env + " after the plan was requested"})
	}
	if p.Tofu != nil && d.StateVersion != p.Tofu.StateVersion {
		return stateMovedVerdict(p, "the state of "+p.Stack+"@"+p.Env+" moved after the plan was made")
	}
	if !onDefaultBranch(p.Source, rp.DefaultBranch) || p.Withheld() {
		return blockApply(ApplyNotDefaultBranch, diag.State, http.StatusConflict,
			"This plan is a preview of "+refWords(p.Source.Ref),
			"Merge the change, then apply the default-branch plan.")
	}
	if !d.HasSaved {
		return blockApply(ApplyNoSavedPlan, diag.SavedPlan, http.StatusConflict,
			"This plan has no saved plan", "Plan the commit again.")
	}
	return applyCheck{}
}

// mrNextText returns the plain-text next action matching statusWords and
// mergedWords in writeback_comment.go.
func mrNextText(st stackView, isMerged bool, newerID string) string {
	switch {
	case st.Run != nil:
		switch st.Run.Status {
		case control.RunApplied:
			return "Applied."
		case control.RunFailed:
			return "Apply failed. Open the run. For a transient failure, choose Retry to create a new plan."
		default:
			return "Applying."
		}
	case st.Status == control.Planning:
		if isMerged {
			return "Planning the merged commit. This page reloads when the plan ends."
		}
		return "Planning. This page reloads when the plan ends."
	case isMerged:
		if !st.Verdict.Allowed() {
			if newerID != "" {
				return st.Verdict.Sentence + "."
			}
			return st.Verdict.Text()
		}
		return "Ready to apply. Open the plan and choose Apply this plan."
	case st.Status == control.Preview, st.Status == control.Ready && (st.Verdict.Allowed() || st.Verdict.Reason == ApplyNotDefaultBranch):
		return "Preview only. Merge on the Git host, then apply the default-branch plan."
	case st.Status == control.NoChanges:
		return "No changes."
	default:
		if newerID != "" {
			return st.Verdict.Sentence + "."
		}
		return st.Verdict.Text()
	}
}

// mrStackPriority orders current stacks so what needs action comes first.
func mrStackPriority(s MergeRequestStack) int {
	if s.Run != nil {
		switch s.Run.Status {
		case string(control.RunFailed):
			return 1
		case string(control.RunApplying):
			return 4
		case string(control.RunApplied):
			return 7
		}
	}
	switch {
	case s.Status == string(control.Failed) || s.Status == string(control.RefusedPlan) || s.Policy == "denied":
		return 1
	case s.Merged && s.Status == string(control.Ready) && !s.Stale:
		return 2
	case s.Stale || s.Status == string(control.Expired) || s.Status == string(control.Superseded):
		return 3
	case s.Status == string(control.Planning):
		return 4
	case s.Status == string(control.Preview) || s.Status == string(control.Ready):
		if slices.Contains(s.Risks, authz.RiskDataLoss) || (s.Counts != nil && s.Counts.Delete+s.Counts.Replace > 0) {
			return 5
		}
		return 6
	case s.Status == string(control.Applied):
		return 7
	default:
		return 8
	}
}
