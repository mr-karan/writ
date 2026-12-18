package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/policy"
)

// Write-back posts plans and applies back to the forge with a
// write_token_file: one comment per reviewed commit, one for the merge,
// a commit status for each stack@env's apply, and, with
// merge_request_labels, labels on each merge request. Each
// forge's token has its own queue and goroutine, so a plan or an apply
// never waits on the forge, and a failure there never fails one. A failed call
// is retried with the notifier's backoff, logged, and recorded for the
// Settings page under writeBackName.

const (
	// writeQueueSize bounds the calls one token's queue holds.
	writeQueueSize = 256
	// postTimeout bounds one write, with the reads it takes.
	postTimeout = 30 * time.Second
	// maxCommentPlans bounds the plans one comment reads of a merge
	// request's own commits, and maxMergedPlans of its merge commit.
	maxCommentPlans = 100
	maxMergedPlans  = 20
	// maxCommentStacks bounds the stack@envs one comment shows.
	maxCommentStacks = 20
	// maxCommentAddress bounds the runes of an address the comment shows.
	maxCommentAddress = 120
	// maxCommentError is the most of a failed plan's error a comment
	// shows, in runes.
	maxCommentError = 300
)

// writeBackName is the name a forge's write-back deliveries are recorded
// under. A notifier's name has no slash, so none is the same.
func writeBackName(forgeName string) string { return "write-back/" + forgeName }

// writeBack is the queues of the config's write tokens.
type writeBack struct {
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	backoff []time.Duration
	// writers are by forge name and token file.
	writers map[string]*writer
}

// writer posts to one forge with one write token.
type writer struct {
	forge  string
	client forge.Writer
	queue  chan writeJob
	// cooldown is when the forge's last rate limit ends. Only the
	// writer's goroutine touches it.
	cooldown time.Time
	// queued are the comments and labels waiting in the queue. Each is
	// made from the control database when it is sent, so one in the
	// queue sends every change made before then.
	mu      sync.Mutex
	queued  map[commentKey]bool
	dropped atomic.Int64
}

type commentKey struct {
	repo   string
	number int64
	commit string
	labels bool
}

// writeJob is one write: a commit status, a merge request's comment or
// labels, or a check whether a default branch's commit is a merge
// request's merge.
type writeJob struct {
	repo control.Repo
	// sha is the commit for a status, a merge lookup, or a plan comment.
	// An empty sha on a comment means the merge request's post-merge note.
	status *forge.Status
	sha    string
	// comment is the number of the merge request whose comment to post,
	// or whose labels to set when labels is set.
	comment int64
	labels  bool
	// mergeRef is set on a check of commit sha: the plan request's ref
	// that the merge request's comment then lists.
	mergeRef string
}

func (j writeJob) event() string {
	switch {
	case j.status != nil:
		return "status"
	case j.labels:
		return "labels"
	case j.comment != 0:
		return "comment"
	}
	return "merge"
}

// initWriteBack starts a writer for each write token of the config, none
// when it has none.
func (s *Server) initWriteBack(opts Options) error {
	wb := &writeBack{backoff: opts.WriteBackBackoff, writers: map[string]*writer{}}
	if wb.backoff == nil {
		wb.backoff = notify.DefaultBackoff
	}
	add := func(f Forge, file string) error {
		key := f.Name + "\x00" + file
		if wb.writers[key] != nil {
			return nil
		}
		c, err := forgeKinds[f.Kind].writer(f, file)
		if err != nil {
			return fmt.Errorf("forge %s: %w", f.Name, err)
		}
		wb.writers[key] = &writer{forge: f.Name, client: c, queue: make(chan writeJob, writeQueueSize), queued: map[commentKey]bool{}}
		return nil
	}
	for _, f := range s.cfg.Forges {
		if f.WriteTokenFile != "" {
			if err := add(f, f.WriteTokenFile); err != nil {
				return err
			}
		}
	}
	for _, r := range s.cfg.Repos {
		if r.WriteTokenFile == "" {
			continue
		}
		f, err := findForge(s.cfg.Forges, r.Forge)
		if err != nil {
			return fmt.Errorf("repo %s: %w", r.Name, err)
		}
		if err := add(f, r.WriteTokenFile); err != nil {
			return err
		}
	}
	if len(wb.writers) == 0 {
		return nil
	}
	wb.ctx, wb.cancel = context.WithCancel(context.Background())
	// The writers read s.writeBack, so it is set before they start.
	s.writeBack = wb
	for _, w := range wb.writers {
		wb.wg.Go(func() { s.runWriter(w) })
	}
	return nil
}

// closeWriteBack stops the writers. What their queues hold is not sent.
func (s *Server) closeWriteBack() {
	if s.writeBack == nil {
		return
	}
	s.writeBack.cancel()
	s.writeBack.wg.Wait()
}

// writerOf is the writer of a repository: the write token of its repo
// block, or else its forge's. Nil when it has none, or when its forge is
// not the one it was added at.
func (s *Server) writerOf(repo control.Repo) *writer {
	if s.writeBack == nil || repo.Kind == control.Dir {
		return nil
	}
	if _, err := s.clientOf(repo); err != nil {
		return nil
	}
	file := s.forges[repo.Forge].cfg.WriteTokenFile
	for _, spec := range s.cfg.Repos {
		if spec.Name == repo.Name && spec.WriteTokenFile != "" {
			file = spec.WriteTokenFile
		}
	}
	if file == "" {
		return nil
	}
	return s.writeBack.writers[repo.Forge+"\x00"+file]
}

// writes reports whether forge name has a write token.
func (s *Server) writes(name string) bool {
	if s.writeBack == nil {
		return false
	}
	for _, w := range s.writeBack.writers {
		if w.forge == name {
			return true
		}
	}
	return false
}

// enqueue queues j without waiting. A comment or labels already in the
// queue are not queued again. A full queue drops j, and the writer
// records the drop.
func (s *Server) enqueue(w *writer, j writeJob) {
	k := commentKey{repo: j.repo.Name, number: j.comment, commit: j.sha, labels: j.labels}
	if j.comment != 0 {
		w.mu.Lock()
		if w.queued[k] {
			w.mu.Unlock()
			return
		}
		w.queued[k] = true
		w.mu.Unlock()
	}
	select {
	case w.queue <- j:
	default:
		if j.comment != 0 {
			w.mu.Lock()
			delete(w.queued, k)
			w.mu.Unlock()
		}
		w.dropped.Add(1)
		s.log.Warn("write-back queue full, dropping a write", "forge", w.forge, "repo", j.repo.Name, "write", j.event())
	}
}

func (s *Server) runWriter(w *writer) {
	ctx := s.writeBack.ctx
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-w.queue:
			s.write(w, j)
			if n := w.dropped.Swap(0); n > 0 {
				s.recordWrite(w, "queue", fmt.Errorf("queue full: dropped %d writes", n), n)
			}
		}
	}
}

// write sends j, retrying a failure that may pass, and records how it
// ended.
func (s *Server) write(w *writer, j writeJob) {
	ctx := s.writeBack.ctx
	if j.comment != 0 {
		w.mu.Lock()
		delete(w.queued, commentKey{repo: j.repo.Name, number: j.comment, commit: j.sha, labels: j.labels})
		w.mu.Unlock()
	}
	var err error
	for attempt := 0; attempt <= len(s.writeBack.backoff); attempt++ {
		delay := time.Until(w.cooldown)
		if attempt > 0 {
			delay = max(s.writeBack.backoff[attempt-1], delay)
		}
		if delay > 0 {
			t := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
		if err = s.writeOnce(w, j); err == nil || !forge.Retryable(err) || ctx.Err() != nil {
			break
		}
		if rl, ok := errors.AsType[*forge.RateLimitError](err); ok {
			w.cooldown = rl.Until
		}
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		s.log.Warn("write-back failed", "forge", w.forge, "repo", j.repo.Name, "write", j.event(), "err", err)
	}
	s.recordWrite(w, j.event(), err, 1)
}

func (s *Server) writeOnce(w *writer, j writeJob) error {
	ctx, cancel := context.WithTimeout(s.writeBack.ctx, postTimeout)
	defer cancel()
	switch {
	case j.status != nil:
		return w.client.SetStatus(ctx, j.repo.ProjectID, j.sha, *j.status)
	case j.labels:
		return s.setLabels(ctx, w, j.repo, j.comment)
	case j.comment != 0:
		return s.postComment(ctx, w, j.repo, j.comment, j.sha)
	}
	n, err := w.client.MergedRequest(ctx, j.repo.ProjectID, j.sha)
	if err != nil || n == 0 {
		return err
	}
	if err := s.store.LinkMergeRequest(ctx, control.MergeRequestPlan{Repo: j.repo.Name, Number: n, Ref: j.mergeRef, Kind: control.MergeRequestMerged, At: s.now()}); err != nil {
		return err
	}
	return s.postComment(ctx, w, j.repo, n, "")
}

// postComment makes merge request n's comment from the control database
// and posts it.
func (s *Server) postComment(ctx context.Context, w *writer, repo control.Repo, n int64, commit string) error {
	body, err := s.mrComment(ctx, repo, n, commit)
	if err != nil || body == "" {
		return err
	}
	marker := "<!-- writ:merged -->"
	if commit != "" {
		marker = "<!-- writ:plans:" + commit + " -->"
	}
	footer := mrLinkLine(commentView{MRURL: s.mergeRequestLink(repo.Name, n), PullRequest: repo.Kind == control.GitHub})
	return w.client.Comment(ctx, repo.ProjectID, n, marker, fitComment(marker, body, footer, forge.MaxCommentBytes))
}

// recordWrite keeps how a write ended, for the Settings page. failed
// counts the writes that did not arrive.
func (s *Server) recordWrite(w *writer, event string, err error, failed int64) {
	r := control.NotificationResult{Name: writeBackName(w.forge), Event: event, OK: err == nil, At: s.now()}
	if err != nil {
		r.Failed, r.Err = failed, clip(err.Error(), 300)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.store.RecordNotification(ctx, r); err != nil {
		s.log.Error("record a write-back", "forge", w.forge, "err", err)
	}
}

// statusContext names the commit status of a stack@env's applies.
func statusContext(stack, env string) string { return "writ/apply: " + stack + "@" + env }

// postPlan posts a plan that ended to the comment of its merge request,
// and to its labels.
// A plan of the default branch's commit is checked at the forge for the
// merge request whose merge made the commit.
func (s *Server) postPlan(ref string) {
	if s.writeBack == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	plan, err := s.store.Plan(ctx, ref, s.now())
	if err != nil || plan.Source.Commit == "" {
		return
	}
	repo, err := s.store.Repo(ctx, plan.Source.Repo)
	if err != nil {
		return
	}
	w := s.writerOf(repo)
	if w == nil {
		return
	}
	n, kind := mergeRequestOf(plan.Origin), control.MergeRequestPlanned
	commit := plan.Source.Commit
	if plan.Merge.Number > 0 {
		n, kind, commit = plan.Merge.Number, control.MergeRequestMerged, ""
	}
	if n > 0 {
		if err := s.store.LinkMergeRequest(ctx, control.MergeRequestPlan{Repo: repo.Name, Number: n, Ref: ref, Kind: kind, At: s.now()}); err != nil {
			s.log.Error("link a plan to its merge request", "plan", ref, "err", err)
			return
		}
		s.enqueue(w, writeJob{repo: repo, comment: n, sha: commit})
		if kind == control.MergeRequestPlanned && s.labels(repo) {
			s.enqueue(w, writeJob{repo: repo, comment: n, labels: true})
		}
	} else if onDefaultBranch(plan.Source, repo.DefaultBranch) && !plan.Withheld() {
		s.enqueue(w, writeJob{repo: repo, sha: plan.Source.Commit, mergeRef: ref})
	}
}

// postRunStarted sets the apply's commit status, on the commit of the
// run's plan, to pending while it applies.
func (s *Server) postRunStarted(run control.Run, plan control.Plan) {
	if s.writeBack == nil || plan.Source.Commit == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	repo, err := s.store.Repo(ctx, plan.Source.Repo)
	if err != nil {
		return
	}
	if w := s.writerOf(repo); w != nil {
		s.enqueue(w, writeJob{repo: repo, sha: plan.Source.Commit, status: &forge.Status{State: forge.StatusPending, Context: statusContext(plan.Stack, plan.Env), Description: "Applying", TargetURL: s.runLink(run.ID)}})
	}
}

// postRun posts a run that ended: the apply's commit status, and the
// comment of each merge request that lists its plan.
func (s *Server) postRun(run control.Run, plan control.Plan, res control.RunResult) {
	if s.writeBack == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if plan.Source.Commit != "" {
		if repo, err := s.store.Repo(ctx, plan.Source.Repo); err == nil {
			if w := s.writerOf(repo); w != nil {
				st := forge.Status{State: forge.StatusSuccess, Context: statusContext(plan.Stack, plan.Env), Description: "Applied", TargetURL: s.runLink(run.ID)}
				if res.Status != control.RunApplied {
					st.State, st.Description = forge.StatusFailed, "Apply failed"
				}
				s.enqueue(w, writeJob{repo: repo, sha: plan.Source.Commit, status: &st})
			}
		}
	}
	s.refreshPlanComments(plan)
}

// refreshPlanComments updates the notes that refer to a plan whose status changed.
func (s *Server) refreshPlanComments(plan control.Plan) {
	if s.writeBack == nil || plan.ID == "" || plan.Source.Commit == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mrs, err := s.store.MergeRequestsOf(ctx, plan.ID)
	if err != nil {
		s.log.Error("read the merge requests of a plan", "plan", plan.ID, "err", err)
		return
	}
	for _, m := range mrs {
		repo, err := s.store.Repo(ctx, m.Repo)
		if err != nil {
			continue
		}
		if w := s.writerOf(repo); w != nil {
			commit := plan.Source.Commit
			if m.Kind == control.MergeRequestMerged {
				commit = ""
			}
			s.enqueue(w, writeJob{repo: repo, comment: m.Number, sha: commit})
		}
	}
}

// policyOutcome is a plan's policy result in words, "" when no policy
// judged it.
func policyOutcome(doc json.RawMessage) string {
	var d policy.Decision
	if len(doc) == 0 || json.Unmarshal(doc, &d) != nil || d.Format == "" {
		return ""
	}
	switch {
	case d.Outcome.Denies():
		return "denied"
	case d.Outcome == policy.Warn:
		return "passed with warnings"
	}
	return policyPassed
}

// policyPassed is policyOutcome of a plan no rule warns about or denies.
const policyPassed = "passed"

// tofuWarnings counts the warnings a plan's text lists.
func tofuWarnings(text string) int {
	n := 0
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "Warning: ") {
			n++
		}
	}
	return n
}
