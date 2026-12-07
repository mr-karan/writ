package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/notify"
)

// A notification's summary is built from Writ's own words, names, counts,
// and diagnostic classes. For an OpenTofu error it can name a recognized
// diagnostic heading. It never quotes free-form diagnostic or policy text:
// it may hold a value the mask doesn't know, and the channel may reach
// people with no grant on the stack.

// initNotifications starts the dispatcher of the config's notifiers, none
// when it has none. It reads each url_file and secret_file once.
func (s *Server) initNotifications(opts Options) error {
	targets, err := LoadNotifiers(s.cfg)
	if err != nil || len(targets) == 0 {
		return err
	}
	drifted, err := s.driftedStacks()
	if err != nil {
		return err
	}
	s.notifier = notify.New(notify.Options{
		Drifted:   drifted,
		Targets:   targets,
		QueueSize: opts.NotifyQueueSize,
		Timeout:   opts.NotifyTimeout,
		Backoff:   opts.NotifyBackoff,
		Version:   s.version,
		Log:       s.log.With("component", "notify"),
		Now:       s.now,
		OnResult:  s.recordNotification,
	})
	return nil
}

// driftedStacks seeds the notifier so it can send Drift cleared after a
// restart, even if a check failed after drift was found.
func (s *Server) driftedStacks() ([]notify.StackEnv, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	all, err := s.store.DriftNotificationTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("read which stacks drifted: %w", err)
	}
	var out []notify.StackEnv
	for _, t := range all {
		out = append(out, notify.StackEnv{Stack: t.Stack, Env: t.Env})
	}
	return out, nil
}

// recordNotification keeps how a delivery ended. It runs on the
// notifier's own goroutine, never on a plan's or an apply's.
func (s *Server) recordNotification(r notify.Result) {
	failed := r.Dropped
	if !r.OK && failed == 0 {
		failed = 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.store.RecordNotification(ctx, control.NotificationResult{Name: r.Target, Event: string(r.Event), OK: r.OK, Failed: failed, Err: r.Err, At: r.At})
	if err != nil {
		s.log.Error("record a notification's delivery", "notifier", r.Target, "event", r.Event, "err", err)
	}
}

// emit queues ev for the notifiers whose events, envs, and stacks match.
// It never waits.
func (s *Server) emit(ev notify.Event) {
	if s.notifier == nil {
		return
	}
	ev.ID, ev.Server = newID(), s.cfg.URL
	if ev.At.IsZero() {
		ev.At = s.now()
	}
	ev.StartedBy.Display = clip(ev.StartedBy.Display, 200)
	ev.StartedBy.Person = clip(ev.StartedBy.Person, 200)
	s.notifier.Emit(ev)
}

// Who started a notification's action, for StartedBy.Kind.
const (
	startedBySystem  = "writ"
	startedByOutside = "outside"
)

var (
	driftActor   = notify.Actor{Kind: StartedByDrift, Display: "drift check"}
	outsideActor = notify.Actor{Kind: startedByOutside, Display: "a write outside Writ"}
)

// actorOf is who a plan or an apply ran for: a person or a CI job.
func actorOf(p *principal) notify.Actor {
	if p == driftPrincipal {
		return driftActor
	}
	return notify.Actor{Kind: control.StartedByOf(p.info.Kind), Display: p.info.Display, Person: p.info.Person}
}

// link is the control UI's page at path, "" when writ serve has no UI to
// link to.
func (s *Server) link(path string) string {
	if !s.cfg.UI || s.cfg.URL == "" {
		return ""
	}
	return s.cfg.URL + path
}

func (s *Server) planLink(key string) string { return s.link("/ui/plans/" + url.PathEscape(key)) }
func (s *Server) runLink(id string) string   { return s.link("/ui/runs/" + url.PathEscape(id)) }
func (s *Server) driftLink(env, stack string) string {
	return s.link("/ui/stack?" + url.Values{"env": {env}, "stack": {stack}, "view": {"drift"}}.Encode())
}

// notifyPlan emits plan-failed for a plan that failed or was refused, and
// approval-needed for one that waits on approvals.
func (s *Server) notifyPlan(ref, env, stack string, res control.PlanResult, p *principal, onDefault bool) {
	if s.notifier == nil {
		return
	}
	key := cmpOr(res.ID, ref)
	ev := notify.Event{At: res.MadeAt, Stack: stack, Env: env, Status: string(res.Status), StartedBy: actorOf(p), Plan: key, URL: s.planLink(key)}
	switch {
	case res.Status == control.Failed || res.Status == control.RefusedPlan:
		if !onDefault {
			return
		}
		if p == defaultPlanPrincipal {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if repeated, err := s.store.RepeatedDefaultPlanFailure(ctx, ref); err != nil {
				s.log.Warn("check a default branch plan's earlier failures", "plan", ref, "err", err)
			} else if repeated {
				return
			}
		}
		ev.Event = notify.EventPlanFailed
		ev.ErrorClass, ev.TofuSummary = notificationError(res.Document)
		ev.Summary = "plan " + string(res.Status) + classWords(ev.ErrorClass)
		s.notificationMerger(&ev, res.Merge)
		if res.Status == control.RefusedPlan {
			check := planStatusVerdict(control.Plan{Status: res.Status, Policy: res.Policy})
			if check.Reason == ApplyPolicyDenied || check.Reason == ApplyPolicyError {
				ev.ApplyBlocked = check.Text()
			}
		}
	case res.Status == control.Pending && res.Need > 0:
		ev.Event = notify.EventApprovalNeeded
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if plan, err := s.store.Plan(ctx, key, s.now()); err != nil {
			s.log.Warn("read a plan for its notification", "plan", key, "err", err)
		} else {
			if plan.Status != control.Pending {
				return
			}
			s.planContext(ctx, &ev, plan)
			approvals, err := s.store.Approvals(ctx, []string{plan.ID})
			if err != nil {
				s.log.Warn("read approvals for a plan notification", "plan", key, "err", err)
			} else if check, err := s.applyGate(ctx, plan, nil, approvals[plan.ID], applyOptions{}); err != nil {
				s.log.Warn("check a plan for its notification", "plan", key, "err", err)
			} else {
				ev.ApplyBlocked = check.Text()
			}
		}
		ev.Summary = fmt.Sprintf("plan needs %s: %s", approvalWords(res.Need), changeWords(res.Changes))
		if len(res.Risks) > 0 {
			ev.Summary += ", risks " + strings.Join(notify.RiskWords(res.Risks, ev.Resources), ", ")
			ev.Risks = res.Risks
		}
		ev.Counts = &notify.Counts{Changes: res.Changes, Need: res.Need}
	default:
		return
	}
	s.emit(ev)
}

func (s *Server) wantReadyNotification(env, stack string) bool {
	return s.wantsNotification(env, stack, notify.EventReadyToApply)
}

func (s *Server) wantsNotification(env, stack string, events ...notify.EventKind) bool {
	return s.notifier != nil && slices.ContainsFunc(s.cfg.Notifiers, func(n Notifier) bool {
		return n.matches(env, stack) && slices.ContainsFunc(events, func(kind notify.EventKind) bool {
			return slices.Contains(n.Events, kind)
		})
	})
}

func (s *Server) notifyReadyPlan(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := s.store.Plan(ctx, id, s.now())
	if err != nil {
		s.log.Warn("read a ready plan for its notification", "plan", id, "err", err)
		return
	}
	approvals, err := s.store.Approvals(ctx, []string{p.ID})
	if err != nil {
		s.log.Warn("read approvals for a ready notification", "plan", id, "err", err)
		return
	}
	check, err := s.applyGate(ctx, p, nil, approvals[p.ID], applyOptions{})
	if err != nil {
		s.log.Warn("check a plan for a ready notification", "plan", id, "err", err)
		return
	}
	if !check.Allowed() {
		return
	}
	now := s.now()
	claimed, err := s.store.ClaimReadyNotification(ctx, id, check.staleRef, now)
	if err != nil {
		s.log.Warn("record a ready notification", "plan", id, "err", err)
		return
	}
	if !claimed {
		return
	}
	var author Principal
	_ = json.Unmarshal(p.Author.Detail, &author)
	ev := notify.Event{Event: notify.EventReadyToApply, At: now, Stack: p.Stack, Env: p.Env, Status: string(p.Status), Plan: p.ID, URL: s.planLink(p.ID),
		StartedBy: notify.Actor{Kind: control.StartedByOf(author.Kind), Display: p.Author.Display, Person: p.Author.Person},
		Counts:    &notify.Counts{Changes: p.Changes}, Summary: "default branch plan ready to apply: " + changeWords(p.Changes)}
	s.notificationMerger(&ev, p.Merge)
	s.planContext(ctx, &ev, p)
	s.emit(ev)
}

// notifyRejected emits rejected for a plan p rejected, with the person's
// reason on one line and cut short. The summary leaves the reason out.
func (s *Server) notifyRejected(p control.Plan, pr *principal, reason string) {
	ev := notify.Event{Event: notify.EventRejected, Stack: p.Stack, Env: p.Env, Status: string(p.Status), StartedBy: actorOf(pr), Plan: p.ID, URL: s.planLink(p.ID),
		Summary: "plan rejected: " + changeWords(p.Changes), Counts: &notify.Counts{Changes: p.Changes}, Reason: notify.ReasonText(reason)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.planContext(ctx, &ev, p)
	s.emit(ev)
}

// notifyRun emits applied or apply-failed for a run that ended. An apply
// that added, changed, destroyed, imported, and forgot nothing, such as
// one that only wrote outputs, emits nothing unless it used an override.
func (s *Server) notifyRun(run control.Run, plan control.Plan, res control.RunResult, p *principal) {
	ev := notify.Event{At: res.EndedAt, Stack: plan.Stack, Env: plan.Env, Status: string(res.Status), StartedBy: actorOf(p), Plan: plan.ID, Run: run.ID, URL: s.runLink(run.ID), Override: run.Override}
	switch res.Status {
	case control.RunApplied:
		ev.Event, ev.Summary = notify.EventApplied, "applied"
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.planContext(ctx, &ev, plan)
		var doc TofuApply
		if json.Unmarshal(res.Document, &doc) == nil && doc.Summary != nil {
			sum := doc.Summary
			if run.Override == "" && *sum == (TofuApplySummary{}) && (ev.Resources == nil || ev.Resources.Forget == 0) {
				return
			}
			ev.Summary = fmt.Sprintf("applied: %d added, %d changed, %d destroyed", sum.Add, sum.Change, sum.Remove)
			if sum.Import > 0 {
				ev.Summary += fmt.Sprintf(", %d imported", sum.Import)
			}
			ev.Counts = &notify.Counts{Added: sum.Add, Changed: sum.Change, Destroyed: sum.Remove, Imported: sum.Import}
		}
	case control.RunFailed:
		ev.Event = notify.EventApplyFailed
		ev.ErrorClass, ev.TofuSummary = notificationError(res.Document)
		ev.Summary = "apply failed" + classWords(ev.ErrorClass)
		s.notificationMerger(&ev, plan.Merge)
	default:
		return
	}
	s.emit(ev)
}

func (s *Server) notificationMerger(ev *notify.Event, merge control.PlanMerge) {
	if merge.Display == "" && merge.UserID == "" {
		return
	}
	ev.MergedBy = &notify.Actor{Kind: "person", Display: clip(cmpOr(merge.Display, merge.UserID), 200)}
	if people := s.mergePeople(merge); len(people) > 0 {
		ev.MergedBy.Person = people[0]
	}
}

// notifyDrift emits drift findings, recoveries, and the first failure in
// a series. prev is the previous completed status for failures and the
// previous successful status for findings and recoveries.
func (s *Server) notifyDrift(c control.DriftCheck, prev control.DriftStatus) {
	if !s.wantsNotification(c.Env, c.Stack, notify.EventDrift) {
		return
	}
	ev := notify.Event{Event: notify.EventDrift, At: c.MadeAt, Stack: c.Stack, Env: c.Env, Status: string(c.Status), StartedBy: driftActor,
		Plan: c.PlanID, URL: s.driftLink(c.Env, c.Stack), DriftStateChanged: prev != c.Status}
	switch c.Status {
	case control.DriftDrifted:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if c.Code > 0 {
			covered, err := s.store.DriftCoveredByReady(ctx, c)
			if err != nil {
				s.log.Warn("check whether a ready notification covers code drift", "check", c.Ref, "err", err)
			} else if covered && c.Outside == 0 {
				return
			}
			ev.CodeDriftCovered = covered
		}
		if prev == control.DriftDrifted {
			covered, err := s.store.PreviousDriftCovered(ctx, c)
			if err != nil {
				s.log.Warn("check whether a ready notification covered previous code drift", "check", c.Ref, "err", err)
			}
			ev.DriftStateChanged = covered
		}
		ev.Summary = fmt.Sprintf("drifted: %s outside Writ, %s in code", changeWords(c.Outside), changeWords(c.Code))
		ev.Counts = &notify.Counts{Outside: c.Outside, Code: c.Code}
	case control.DriftClean:
		if prev != control.DriftDrifted {
			// Clean after clean, or a first check that finds nothing, is
			// not news under either drift_mode.
			return
		}
		ev.Summary = "drift cleared: the state matches the code"
	case control.DriftFailed:
		if prev == control.DriftFailed {
			return
		}
		ev.Summary = DriftFailureMessage(c.Error)
		ev.URL = s.link("/ui/drift/" + c.Ref)
	default:
		return
	}
	s.emit(ev)
}

// planContext fills ev with what plan does to its resources and the
// commit it was made from. Each comes only from what Writ keeps of the
// plan: its masked plan, its source, and its origin.
func (s *Server) planContext(ctx context.Context, ev *notify.Event, plan control.Plan) {
	if plan.Tofu != nil {
		ev.Resources = planResources(plan.Document)
	}
	if plan.Source.Commit == "" {
		return
	}
	src := &notify.Source{Repo: plan.Source.Repo, Commit: plan.Source.Commit, MergeRequest: mergeRequestOf(plan.Origin)}
	ev.Source = src
	if ev.Event == notify.EventReadyToApply || ev.Event == notify.EventApprovalNeeded && plan.Merge.Number > 0 {
		src.MergeRequest = plan.Merge.Number
		src.MergeRequestTitle = clip(plan.Merge.Title, 200)
		src.MergeRequestURL = plan.Merge.URL
	}
	rp, err := s.store.Repo(ctx, plan.Source.Repo)
	if err != nil {
		if !errors.Is(err, control.ErrNotFound) {
			s.log.Warn("read a plan's repository for its notification", "plan", plan.ID, "repo", plan.Source.Repo, "err", err)
		}
		return
	}
	if rp.Kind == control.GitLab || rp.Kind == control.GitHub {
		src.Forge = string(rp.Kind)
	}
	if src.MergeRequest == 0 || src.MergeRequestURL != "" || rp.WebURL == "" {
		return
	}
	n := strconv.FormatInt(src.MergeRequest, 10)
	switch rp.Kind {
	case control.GitLab:
		src.MergeRequestURL = strings.TrimSuffix(rp.WebURL, "/") + "/-/merge_requests/" + n
	case control.GitHub:
		src.MergeRequestURL = strings.TrimSuffix(rp.WebURL, "/") + "/pull/" + n
	}
}

// maxNotifyAddress bounds the runes of an address a notification lists.
const maxNotifyAddress = 200

// planResources counts the resource changes of a masked plan by action
// and lists the first notify.MaxChanges, nil when doc is not one Writ can
// read.
func planResources(doc json.RawMessage) *notify.Resources {
	var p mask.Plan
	if len(doc) == 0 || json.Unmarshal(doc, &p) != nil {
		return nil
	}
	r := &notify.Resources{}
	for _, c := range p.ResourceChanges {
		kind, _, err := TofuChange(c)
		if err != nil {
			return nil
		}
		if kind == "" {
			continue
		}
		switch kind {
		case "create":
			r.Create++
		case "update":
			r.Update++
		case "replace":
			r.Replace++
		case "delete":
			r.Delete++
		case "forget":
			r.Forget++
		}
		if c.Change.Importing != nil {
			r.Import++
		}
		if len(r.Changes) < notify.MaxChanges {
			r.Changes = append(r.Changes, notify.ResourceChange{Address: clip(c.Address, maxNotifyAddress), Action: kind})
		} else {
			r.More++
		}
	}
	return r
}

// mergeRequestOf is the merge request or pull request a plan's CI job ran
// for, from the plan's origin: a GitLab merge request pipeline's hint, or
// a GitHub pull_request run's ref. 0 for none.
func mergeRequestOf(origin json.RawMessage) int64 {
	var o struct {
		Kind         string `json:"kind"`
		MergeRequest int64  `json:"merge_request"`
		Ref          string `json:"ref"`
	}
	if json.Unmarshal(origin, &o) != nil {
		return 0
	}
	switch o.Kind {
	case "gitlab-merge-request":
		return max(o.MergeRequest, 0)
	case "github-run":
		if m := pullRefRE.FindStringSubmatch(o.Ref); m != nil {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

// notifyOutsideWrite emits outside-write for a serial of a stack's state on
// S3 that no apply of writ serve wrote. The store judges each serial once.
func (s *Server) notifyOutsideWrite(env, stack string, serial int64) {
	s.emit(notify.Event{Event: notify.EventOutsideWrite, Stack: stack, Env: env, Status: "outside-write",
		Summary: fmt.Sprintf("state serial %d was written outside Writ", serial), StartedBy: outsideActor,
		Counts: &notify.Counts{Serial: serial}, URL: s.driftLink(env, stack)})
}

// classRE is the shape of a diagnostic class: a word of Writ's own, never
// free text.
var classRE = regexp.MustCompile(`^[a-z][a-z-]{0,23}$`)

// classWords names an error class in a summary, as " (provider)", or ""
// when there is none.
func classWords(class string) string {
	if class == "" {
		return ""
	}
	return " (" + class + ")"
}

func notificationError(doc []byte) (class, heading string) {
	var d struct {
		Diagnostics []Diagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(doc, &d) != nil {
		return "", ""
	}
	for i, dg := range d.Diagnostics {
		if dg.Severity == "error" && classRE.MatchString(dg.Class) {
			if dg.Class == string(diag.TofuError) && i+1 < len(d.Diagnostics) {
				next := d.Diagnostics[i+1]
				if next.Class == dg.Class {
					heading = tofuHeading(next.Message)
				}
			}
			return dg.Class, heading
		}
	}
	return "", ""
}

// Only static headings can go to a channel. A masked OpenTofu message
// can still include values from an unadopted state or the plan's inputs.
func tofuHeading(message string) string {
	if _, heading, ok := strings.Cut(message, ": "); ok {
		message = heading
	}
	switch message {
	case "Cycle", "Duplicate resource configuration", "Error acquiring the state lock", "Error in function call",
		"Failed to query available provider packages", "Inconsistent dependency lock file",
		"Invalid count argument", "Invalid expression", "Invalid for_each argument", "Invalid function argument",
		"Invalid reference", "Invalid value for input variable", "Missing required argument",
		"Reference to undeclared input variable", "Reference to undeclared resource", "Unsupported argument", "Unsupported attribute":
		return message
	default:
		return ""
	}
}

// changeWords counts changes in words: 1 change, 2 changes.
func changeWords(n int) string {
	if n == 1 {
		return "1 change"
	}
	return fmt.Sprintf("%d changes", n)
}

// clip cuts s to at most n runes.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
