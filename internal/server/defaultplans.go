package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/oidc"
	"github.com/mr-karan/writ/internal/repo"
)

const (
	defaultPlanTick   = 10 * time.Second
	defaultPlanRetry  = 5 * time.Minute
	sourcePollRetries = 2
)

var defaultPlanPrincipal = &principal{
	info:       Principal{Kind: control.StartedByWrit, Person: control.DefaultPlanPerson, Display: "Writ"},
	sessionVia: "default branch planner",
}

// defaultPlanChanges compares the same stack and local-module sources
// that the apply gate uses to decide whether a saved plan is current.
func (s *Server) defaultPlanChanges(ctx context.Context, r control.Repo, client forge.Client, head *repo.Snapshot, commit control.Commit, sourceFailures *pollSourceFailures) (*control.DefaultPlanChanges, error) {
	before, old, err := s.readCommit(ctx, r, client, r.Head)
	changes := control.DefaultPlanChanges{}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_, invalid := errors.AsType[*repo.SnapshotError](err)
		if !errors.Is(err, forge.ErrNotFound) && !invalid {
			return nil, err
		}
		changes.Replace = true
		s.log.Warn("read the previous default branch head", "repo", r.Name, "commit", r.Head, "err", err)
	}
	oldDirs := map[string]bool{}
	for _, st := range stacksOf(old) {
		oldDirs[st.Dir] = true
	}
	ref := "refs/heads/" + r.DefaultBranch
	for _, st := range stacksOf(commit) {
		stack := r.Prefix + st.Dir
		if err := CheckStackName(stack); err != nil {
			continue
		}
		changes.Present = append(changes.Present, stack)
		after, readErr := repo.TofuSources(ctx, client, r.ProjectID, head, st.Dir, s.store, repo.DefaultLimits)
		// Keep what was read even after an error, so a poll that runs out of
		// time goes on from here the next time. That stores the files of a
		// stack Writ refuses too, within the limits on what it reads.
		if s.ctx.Err() == nil {
			s.keepBlobs(r.Name, head)
		}
		if changes.Replace && readErr == nil {
			digest, err := s.store.DefaultPlanDigest(ctx, r.Name, stack, ref)
			if err != nil {
				return nil, err
			}
			if digest == after.Digest {
				changes.Keep = append(changes.Keep, stack)
				continue
			}
		}
		if oldDirs[st.Dir] {
			delete(oldDirs, st.Dir)
			if readErr == nil && after.SameFiles(before, head) {
				continue
			}
		}
		if retrySourceRead(readErr) {
			if sourceFailures.retry(s.now()) {
				return nil, readErr
			}
			// After retrying this head, let readable stacks proceed.
			// The plan attempt reads sources again and reports its own error.
			s.log.Warn("plan a stack after a source read failed", "repo", r.Name, "stack", stack, "commit", commit.SHA, "err", readErr)
		}
		// An unreadable stack gets a normal plan attempt too. Its plan
		// page shows the error, and the next head can fix the sources.
		changes.Changed = append(changes.Changed, control.DefaultPlanTarget{Stack: stack, Commit: commit.SHA, Digest: after.Digest})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for dir := range oldDirs {
		changes.Removed = append(changes.Removed, r.Prefix+dir)
	}
	if len(changes.Changed) > 0 {
		merge := s.mergeOfCommit(ctx, r, client, commit.SHA)
		for i := range changes.Changed {
			changes.Changed[i].Merge = merge
		}
	}
	return &changes, nil
}

func retrySourceRead(err error) bool {
	_, read := errors.AsType[*repo.SourceReadError](err)
	return read && !errors.Is(err, forge.ErrNotFound)
}

func (s *Server) mergeOfCommit(ctx context.Context, r control.Repo, client forge.Client, commit string) control.PlanMerge {
	reader, ok := client.(interface {
		MergeOfCommit(context.Context, string, string) (forge.Merge, error)
	})
	if !ok {
		return control.PlanMerge{}
	}
	ctx, cancel := context.WithTimeout(ctx, forge.CallTimeout)
	defer cancel()
	m, err := reader.MergeOfCommit(ctx, r.ProjectID, commit)
	if err != nil && ctx.Err() == nil {
		s.log.Warn("read who merged a default branch commit", "repo", r.Name, "commit", commit, "err", err)
	}
	if m.Branch != r.DefaultBranch {
		return control.PlanMerge{}
	}
	return control.PlanMerge{
		Number:        m.Number,
		Title:         m.Title,
		URL:           m.URL,
		Display:       m.Display,
		UserID:        m.UserID,
		AuthorDisplay: m.AuthorDisplay,
		AuthorUserID:  m.AuthorUserID,
		ForgeURL:      r.ForgeURL,
	}
}

func (s *Server) mergeOfPlan(ctx context.Context, in planInput, stack, digest string) control.PlanMerge {
	m, found, err := s.store.DefaultPlanMerge(ctx, in.repo.Name, stack, in.source.Commit, digest)
	if err != nil {
		s.log.Warn("read a stack's last merge", "repo", in.repo.Name, "stack", stack, "err", err)
	}
	if found && m.Number > 0 && m.UserID != "" {
		return m
	}
	fromForge := s.mergeOfCommit(ctx, in.repo, in.client, in.source.Commit)
	if fromForge.Number > 0 {
		return fromForge
	}
	return m
}

// forgePeople maps a forge account to the identities trusted for that
// forge. The stored ID keeps working if the config renames an identity.
func (s *Server) forgePeople(forgeURL, userID string) []string {
	if userID == "" || forgeURL == "" {
		return nil
	}
	var people []string
	for _, issuer := range s.cfg.Issuers {
		at := issuer.URL
		if issuer.Kind == oidc.GitHubActions {
			at = githubForgeOf(at)
		}
		if issuer.Identity != "" && hostKey(at) == hostKey(forgeURL) {
			people = append(people, personID(issuer.Identity, userID))
		}
	}
	return people
}

// mergePeople maps the merger's forge account to the identities trusted
// for that forge.
func (s *Server) mergePeople(m control.PlanMerge) []string {
	return s.forgePeople(m.ForgeURL, m.UserID)
}

// planIsYours reports whether viewer started plan p, opened its merge
// request, or merged it. It compares stable person ids, never display
// names.
func (s *Server) planIsYours(p control.Plan, viewer string) bool {
	if viewer == "" {
		return false
	}
	if p.Author.Person == viewer {
		return true
	}
	return slices.Contains(s.forgePeople(p.Merge.ForgeURL, p.Merge.AuthorUserID), viewer) ||
		slices.Contains(s.forgePeople(p.Merge.ForgeURL, p.Merge.UserID), viewer)
}

func (s *Server) wakeDefaultPlans() {
	select {
	case s.defaultPlanWake <- struct{}{}:
	default:
	}
}

// wakePlanners has the default branch planner and the drift checks look
// again, once a plan or a drift check gave its slot back, when their last
// look left work waiting for one. Without such work a look only costs the
// forge a call. release does not call it: a look that fails to store a
// plan releases its slot too, and would wake itself at once, again and
// again, while the control database fails.
func (s *Server) wakePlanners() {
	if s.defaultPlansWait.Load() {
		s.wakeDefaultPlans()
	}
	if s.driftWaits.Load() {
		select {
		case s.driftWake <- struct{}{}:
		default:
		}
	}
}

// planDefaultBranches reconciles stored targets at startup, when a head
// moves, an apply ends, or a slot frees that a target waits for, and on a
// timer for expiry and retries.
func (s *Server) planDefaultBranches(ctx context.Context) {
	tick := time.NewTicker(defaultPlanTick)
	defer tick.Stop()
	skipped := map[string]string{}
	for ctx.Err() == nil {
		if err := s.defaultPlanLook(ctx, skipped); err != nil && ctx.Err() == nil {
			s.log.Error("schedule default branch plans", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.defaultPlanWake:
		case <-tick.C:
		}
	}
}

func (s *Server) defaultPlanLook(ctx context.Context, skipped map[string]string) error {
	repos, err := s.store.Repos(ctx)
	if err != nil {
		return err
	}
	type planRepo struct {
		repo   control.Repo
		client forge.Client
	}
	byName := map[string]planRepo{}
	var names []string
	for _, r := range repos {
		client, err := s.clientOf(r)
		if err != nil {
			if reason := err.Error(); skipped[r.Name] != reason {
				s.log.Warn("skip default branch planning", "repo", r.Name, "err", err)
				skipped[r.Name] = reason
			}
			continue
		}
		delete(skipped, r.Name)
		names = append(names, r.Name)
		byName[r.Name] = planRepo{repo: r, client: client}
	}
	envs := s.envNames()
	if s.cfg.Dev {
		envs = []string{DevEnv}
	}
	now := s.now()
	due, err := s.store.DefaultPlansDue(ctx, names, envs, now, now.Add(-defaultPlanRetry), s.cfg.Limits.PlansPerPrincipal)
	if err != nil {
		return err
	}
	p := defaultPlanPrincipal
	live := map[string]bool{}
	// A plan this look starts may end before the look does, so work waits
	// until the look has seen that none does.
	wait := len(due) == s.cfg.Limits.PlansPerPrincipal
	s.defaultPlansWait.Store(len(due) > 0)
	defer func() { s.defaultPlansWait.Store(wait) }()
	for _, w := range due {
		target := byName[w.Repo]
		r := target.repo
		dir, ok := stackDir(r, w.Stack)
		if !ok {
			continue
		}
		atHead, read := live[r.Name]
		if !read {
			atHead = s.headIsLive(ctx, r, target.client, skipped)
			live[r.Name] = atHead
		}
		if !atHead {
			continue
		}
		if ctx.Err() != nil || !s.claimSpare(p.key(), min(1, s.cfg.Limits.Plans-1)) {
			wait = true
			break
		}
		source := control.PlanSource{Repo: r.Name, Ref: w.Ref, Commit: w.Head, RefCheck: control.OnRef}
		plan := control.Plan{
			Ref: newID(), Env: w.Env, Stack: w.Stack, RequestedAt: now, ConfigID: s.configID, Source: source, SourceDigest: w.Digest, Merge: w.Merge,
			Author: control.Principal{Person: p.info.Person, Display: p.info.Display, Detail: p.detail()},
		}
		e := control.Entry{At: now, Request: plan.Ref, Kind: "plan-started", Status: http.StatusAccepted, Person: p.info.Person, Principal: p.info.Display,
			PrincipalKind: p.info.Kind, Via: p.via(), ConfigID: s.configID, Op: "plan", Env: w.Env, Stacks: []string{w.Stack}, Plan: plan.Ref, Decision: control.Allowed}
		if err := s.store.CreateDefaultPlan(ctx, plan, now.Add(-defaultPlanRetry), e); err != nil {
			s.release(p.key())
			if _, moved := errors.AsType[*control.MovedStateError](err); moved || errors.Is(err, control.ErrDefaultPlanNotDue) {
				continue
			}
			return fmt.Errorf("%s@%s: %w", w.Stack, w.Env, err)
		}
		s.startPlan(plan, planInput{repo: r, client: target.client, source: source, dir: dir, merge: w.Merge}, p)
	}
	return nil
}

// headIsLive reports whether the head Writ read of r's default branch is
// the branch's head at the forge now. A merge moves the branch before the
// poll reads it, and a plan of the old head would replace a person's plan
// of the new one. When the poll is behind, headIsLive asks it to read r,
// whose new head the planner then plans.
func (s *Server) headIsLive(ctx context.Context, r control.Repo, client forge.Client, skipped map[string]string) bool {
	key := "head " + r.Name
	cctx, cancel := context.WithTimeout(ctx, forge.CallTimeout)
	head, err := client.Head(cctx, r.ProjectID, r.DefaultBranch)
	cancel()
	if err != nil {
		if reason := err.Error(); skipped[key] != reason && ctx.Err() == nil {
			s.log.Warn("read the default branch head to plan it", "repo", r.Name, "err", err)
			skipped[key] = reason
		}
		return false
	}
	delete(skipped, key)
	if head == r.Head {
		return true
	}
	s.log.Info("wait for the poll to read the default branch head", "repo", r.Name, "read", r.Head, "head", head)
	s.queuePoll(r.Name)
	return false
}
