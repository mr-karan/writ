// Package notify delivers asynchronous notifications for writ serve events
// to Slack incoming webhooks and generic JSON webhooks with optional
// HMAC-SHA256 signing. It imports only the standard library.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// FormatNotification is the JSON format of a webhook notification payload.
const FormatNotification = "writ.notification/v0"

// Kind is the delivery format of a notifier.
type Kind string

const (
	KindSlack   Kind = "slack"
	KindWebhook Kind = "webhook"
)

// ParseKind parses a notifier kind from config.
func ParseKind(s string) (Kind, error) {
	switch Kind(s) {
	case KindSlack, KindWebhook:
		return Kind(s), nil
	default:
		return "", fmt.Errorf("notifier kind %q is not slack or webhook", s)
	}
}

// EventKind names one kind of event a notifier can subscribe to.
type EventKind string

const (
	EventDrift          EventKind = "drift"
	EventPlanFailed     EventKind = "plan-failed"
	EventApplyFailed    EventKind = "apply-failed"
	EventApplied        EventKind = "applied"
	EventOutsideWrite   EventKind = "outside-write"
	EventApprovalNeeded EventKind = "approval-needed"
	EventRejected       EventKind = "rejected"
	EventReadyToApply   EventKind = "ready-to-apply"
	EventTest           EventKind = "test"
)

// Events lists the configurable notification event kinds.
var Events = []EventKind{
	EventDrift,
	EventPlanFailed,
	EventApplyFailed,
	EventApplied,
	EventOutsideWrite,
	EventApprovalNeeded,
	EventRejected,
	EventReadyToApply,
}

// ParseEvent parses a configurable event kind.
func ParseEvent(s string) (EventKind, error) {
	if slices.Contains(Events, EventKind(s)) {
		return EventKind(s), nil
	}
	names := make([]string, len(Events))
	for i, ev := range Events {
		names[i] = string(ev)
	}
	return "", fmt.Errorf("notification event %q is not one of %s", s, strings.Join(names, ", "))
}

// DriftMode controls whether drift notifications fire only on state changes
// or on every drifted check.
type DriftMode string

const (
	DriftOnChange   DriftMode = "on-change"
	DriftEveryCheck DriftMode = "every-check"
)

// DriftClean is the status of a drift event whose check found the drift
// gone.
const DriftClean = "clean"

// DriftFailed is the status of a drift event whose check made no plan.
const DriftFailed = "failed"

// ParseDriftMode parses drift_mode from config.
func ParseDriftMode(s string) (DriftMode, error) {
	switch DriftMode(s) {
	case DriftOnChange, DriftEveryCheck:
		return DriftMode(s), nil
	default:
		return "", fmt.Errorf("drift_mode %q is not on-change or every-check", s)
	}
}

// Bounds and defaults for outbound notification delivery.
const (
	DefaultQueueSize = 128
	DefaultTimeout   = 10 * time.Second
	MaxBodyBytes     = 16 * 1024
	maxResponseDrain = 4096
)

// DefaultBackoff spaces retries across a little over four minutes for
// transient 5xx and timeout failures.
var DefaultBackoff = []time.Duration{
	time.Second,
	4 * time.Second,
	16 * time.Second,
	time.Minute,
	3 * time.Minute,
}

// Actor describes who or what started the action behind a notification.
type Actor struct {
	Kind    string `json:"kind"`
	Display string `json:"display"`
	Person  string `json:"person,omitempty"`
}

// Counts holds numeric counts relevant to an event.
type Counts struct {
	Changes   int   `json:"changes,omitempty"`
	Added     int   `json:"added,omitempty"`
	Changed   int   `json:"changed,omitempty"`
	Destroyed int   `json:"destroyed,omitempty"`
	Imported  int   `json:"imported,omitempty"`
	Outside   int   `json:"outside,omitempty"`
	Code      int   `json:"code,omitempty"`
	Need      int   `json:"need,omitempty"`
	Serial    int64 `json:"serial,omitempty"`
}

// Event is one notification emitted by writ serve. It never holds secret
// values, plan bodies, or raw diagnostics.
type Event struct {
	Format    string    `json:"format"`
	ID        string    `json:"id"`
	Event     EventKind `json:"event"`
	At        time.Time `json:"at"`
	Server    string    `json:"server"`
	Stack     string    `json:"stack,omitempty"`
	Env       string    `json:"env,omitempty"`
	Status    string    `json:"status"`
	Summary   string    `json:"summary"`
	StartedBy Actor     `json:"started_by"`
	MergedBy  *Actor    `json:"merged_by,omitempty"`
	Plan      string    `json:"plan,omitempty"`
	Run       string    `json:"run,omitempty"`
	Counts    *Counts   `json:"counts,omitempty"`
	// ErrorClass is the class of a failed plan's or apply's first error,
	// such as provider or usage: a word of Writ's own, never free text.
	ErrorClass string `json:"error_class,omitempty"`
	// TofuSummary holds only a recognized OpenTofu diagnostic heading.
	TofuSummary string `json:"-"`
	// Risks are the risk words of a plan that needs approval, such as
	// create or replace.
	Risks []string `json:"risks,omitempty"`
	URL   string   `json:"url,omitempty"`
	// Resources is what the plan does to its resources, counted from its
	// masked plan, on approval-needed, rejected, ready-to-apply, and applied. nil on other
	// events, and on a plan whose masked plan Writ could not read.
	Resources    *Resources `json:"resources,omitempty"`
	Override     string     `json:"override,omitempty"`
	ApplyBlocked string     `json:"apply_blocked,omitempty"`
	// Reason is why the person rejected the plan, on rejected: their own
	// words, on one line and cut to MaxReasonRunes.
	Reason string `json:"reason,omitempty"`
	// Source is the commit the plan was made from. It is nil on a plan of
	// sources a client sent.
	Source *Source `json:"source,omitempty"`
	// DriftStateChanged reports whether a drift check changed state
	// or began a series of failures. It is omitted from the JSON wire
	// format and used only for per-target drift_mode filtering.
	DriftStateChanged bool `json:"-"`
	// CodeDriftCovered means a ready notification already explains the
	// code changes. Chat still reports changes outside OpenTofu.
	CodeDriftCovered bool `json:"-"`
}

// MaxChanges is how many resource changes Resources lists.
const MaxChanges = 5

// Resources counts a plan's resource changes by action, and lists the
// first MaxChanges of them in the plan's order. A change that imports an
// object counts toward Import, and toward its action when it also
// creates, updates, replaces, or deletes. Replace is not counted again in
// Create or Delete.
type Resources struct {
	Create  int `json:"create"`
	Update  int `json:"update"`
	Replace int `json:"replace"`
	Delete  int `json:"delete"`
	Forget  int `json:"forget"`
	Import  int `json:"import"`
	// Changes lists the first MaxChanges changes; More counts the rest.
	Changes []ResourceChange `json:"changes,omitempty"`
	More    int              `json:"more,omitempty"`
}

// ResourceChange is one resource change of a plan: its address, as the
// masked plan has it, and its action, one of create, update, replace,
// delete, forget, or import.
type ResourceChange struct {
	Address string `json:"address"`
	Action  string `json:"action"`
}

// Source is the commit a plan was made from.
type Source struct {
	// Repo is the repository's name in Writ, and Commit the full SHA.
	Repo   string `json:"repo,omitempty"`
	Commit string `json:"commit,omitempty"`
	// Forge is gitlab or github, "" for a local repository.
	Forge string `json:"forge,omitempty"`
	// MergeRequest is the number of the merge request or pull request
	// the plan's CI job ran for, 0 for none, and MergeRequestURL its page
	// when Writ knows the repository's web address.
	MergeRequest      int64  `json:"merge_request,omitempty"`
	MergeRequestURL   string `json:"merge_request_url,omitempty"`
	MergeRequestTitle string `json:"merge_request_title,omitempty"`
}

// Headline says in one sentence what a plan does to its resources, in the
// present tense, or what an apply did, in the past tense: "Adds 3,
// changes 1, replaces 1, destroys 2." An import is named as an import.
func (r Resources) Headline(past bool) string {
	verb := func(present, pastForm string) string {
		if past {
			return pastForm
		}
		return present
	}
	var parts []string
	for _, a := range []struct {
		n             int
		present, past string
	}{
		{r.Create, "adds", "added"},
		{r.Update, "changes", "changed"},
		{r.Replace, "replaces", "replaced"},
		{r.Delete, "destroys", "destroyed"},
		{r.Forget, "forgets", "forgot"},
	} {
		if a.n > 0 {
			parts = append(parts, verb(a.present, a.past)+" "+strconv.Itoa(a.n))
		}
	}
	if r.Import > 0 {
		parts = append([]string{verb("imports", "imported") + " " + plural(r.Import, "existing object")}, parts...)
	}
	if len(parts) == 0 {
		parts = append(parts, verb("adds, changes and destroys nothing", "added, changed and destroyed nothing"))
	}
	return capitalize(strings.Join(parts, ", ")) + "."
}

// RiskWords are a plan's risk classes as a person reads them. An import
// adds the create risk class, so a plan that creates nothing and only
// imports shows import in its place. The approval rules still match create.
func RiskWords(risks []string, r *Resources) []string {
	if r == nil || r.Import == 0 || r.Create+r.Replace > 0 {
		return risks
	}
	out := make([]string, len(risks))
	for i, w := range risks {
		if w == "create" {
			w = "import"
		}
		out[i] = w
	}
	return out
}

// StackEnv is one stack@env.
type StackEnv struct{ Stack, Env string }

// Target is one resolved notification destination. Its URL and Secret stay
// in memory and are never logged or returned in errors.
type Target struct {
	Name      string
	Kind      Kind
	URL       string
	Secret    []byte
	Events    []EventKind
	DriftMode DriftMode
	// Mentions maps stable person IDs to Slack or Mattermost handles.
	Mentions         map[string]string
	ApprovalMentions []string
	// Match filters by environment and stack when non-nil.
	Match func(env, stack string) bool
}

// Result reports the final outcome of delivering one event to one target,
// or of Dropped events that found the target's queue full.
type Result struct {
	Target   string
	Event    EventKind
	OK       bool
	Err      string
	Attempts int
	Dropped  int64
	At       time.Time
}

// Options configures New.
type Options struct {
	Targets   []Target
	QueueSize int
	Timeout   time.Duration
	Backoff   []time.Duration
	Version   string
	Log       *slog.Logger
	Now       func() time.Time
	OnResult  func(Result)
	// Drifted lists the stack@envs whose latest successful check found drift
	// when the dispatcher starts. Each target that hears drift and
	// matches one counts as having been sent Drift found for it, so a
	// restart does not lose the Drift cleared that follows.
	Drifted []StackEnv
}

// CheckURL validates a webhook URL: https://, or http:// on a loopback
// address for tests, with a host and no embedded credentials or fragment.
// Errors never include the URL's path, query, or userinfo.
func CheckURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return errors.New("webhook url is empty")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return errors.New("webhook url is malformed")
	}
	if u.Host == "" {
		return errors.New("webhook url has no host")
	}
	if u.User != nil {
		return errors.New("webhook url must not contain userinfo")
	}
	if u.Fragment != "" {
		return errors.New("webhook url must not contain a fragment")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Host) {
			return nil
		}
		return errors.New("webhook url must use https (http is allowed only on loopback)")
	default:
		return fmt.Errorf("webhook url scheme %q is not https", u.Scheme)
	}
}

func isLoopbackHost(hostPort string) bool {
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Sign computes the X-Writ-Signature-256 header value for timestamp and body:
// "sha256=" followed by lowercase hex HMAC-SHA256 over "<timestamp>.<body>".
func Sign(secret []byte, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks header against the HMAC-SHA256 signature of timestamp and body
// in constant time.
func Verify(secret []byte, timestamp int64, body []byte, header string) bool {
	gotHex, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(gotHex)
	if err != nil || len(got) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// FormatWebhook encodes ev as writ.notification/v0 JSON.
func FormatWebhook(ev Event) ([]byte, error) {
	ev.Format = FormatNotification
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	} else {
		ev.At = ev.At.UTC()
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBodyBytes {
		return nil, fmt.Errorf("notification body exceeds %d bytes", MaxBodyBytes)
	}
	return b, nil
}

var errRedirectRefused = errors.New("redirect refused")

func newHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: min(5*time.Second, timeout)}).DialContext,
		TLSHandshakeTimeout:   min(5*time.Second, timeout),
		ResponseHeaderTimeout: timeout,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errRedirectRefused
		},
	}
}

// Dispatcher queues and delivers notifications asynchronously with one worker
// per configured target.
type Dispatcher struct {
	workers  []*worker
	client   *http.Client
	backoff  []time.Duration
	version  string
	log      *slog.Logger
	now      func() time.Time
	onResult func(Result)

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type worker struct {
	target   Target
	queue    chan Event
	cooldown time.Time
	// driftFound holds the stack@envs this target was sent Drift found
	// for since their last Drift cleared. Only the worker's goroutine
	// touches it after New.
	driftFound map[StackEnv]bool
	// dropped counts the events Emit found no room for, by kind. The
	// worker reports them, so Emit never waits on OnResult.
	mu      sync.Mutex
	dropped map[EventKind]int64
}

// drop counts one event of kind that found no room in the queue.
func (w *worker) drop(kind EventKind) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.dropped == nil {
		w.dropped = map[EventKind]int64{}
	}
	w.dropped[kind]++
}

// takeDropped returns the counts of dropped events by kind, and starts
// them again from zero.
func (w *worker) takeDropped() map[EventKind]int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	d := w.dropped
	w.dropped = nil
	return d
}

// New starts a Dispatcher for opts.Targets. Call Close to stop its workers.
func New(opts Options) *Dispatcher {
	if opts.QueueSize <= 0 {
		opts.QueueSize = DefaultQueueSize
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.Backoff == nil {
		opts.Backoff = DefaultBackoff
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &Dispatcher{
		client:   newHTTPClient(opts.Timeout),
		backoff:  slices.Clone(opts.Backoff),
		version:  opts.Version,
		log:      opts.Log,
		now:      opts.Now,
		onResult: opts.OnResult,
		ctx:      ctx,
		cancel:   cancel,
	}
	for _, t := range opts.Targets {
		if t.DriftMode == "" {
			t.DriftMode = DriftOnChange
		}
		w := &worker{target: t, queue: make(chan Event, opts.QueueSize), driftFound: map[StackEnv]bool{}}
		if slices.Contains(t.Events, EventDrift) {
			for _, se := range opts.Drifted {
				if t.Match == nil || t.Match(se.Env, se.Stack) {
					w.driftFound[se] = true
				}
			}
		}
		d.workers = append(d.workers, w)
		d.wg.Go(func() { d.runWorker(w) })
	}
	return d
}

// Close cancels pending deliveries and waits for all worker goroutines to exit.
func (d *Dispatcher) Close() {
	if d == nil {
		return
	}
	d.cancel()
	d.wg.Wait()
	d.client.CloseIdleConnections()
}

// Emit queues ev for every matching target without blocking. If a target's
// queue is full, the event is dropped for that target and logged, and the
// target's worker reports the drop through OnResult after its current
// delivery.
func (d *Dispatcher) Emit(ev Event) {
	if d == nil || len(d.workers) == 0 {
		return
	}
	if ev.At.IsZero() {
		ev.At = d.now().UTC()
	}
	for _, w := range d.workers {
		if !w.matches(ev) {
			continue
		}
		select {
		case w.queue <- ev:
		default:
			w.drop(ev.Event)
			d.log.Warn("notification queue full, dropping event", "notifier", w.target.Name, "event", ev.Event, "stack", ev.Stack, "env", ev.Env)
		}
	}
}

func (w *worker) matches(ev Event) bool {
	if !slices.Contains(w.target.Events, ev.Event) {
		return false
	}
	if ev.Event == EventDrift && w.target.DriftMode != DriftEveryCheck && !ev.DriftStateChanged {
		return false
	}
	if w.target.Match != nil && !w.target.Match(ev.Env, ev.Stack) {
		return false
	}
	return true
}

func (d *Dispatcher) runWorker(w *worker) {
	batches := map[chatBatchKey]*chatBatch{}
	pending := 0
	timer := time.NewTimer(chatDebounce)
	timer.Stop()
	defer timer.Stop()
	for {
		queue := w.queue
		if pending >= cap(queue) {
			queue = nil
		}
		var due chatBatchKey
		var deadline time.Time
		for key, b := range batches {
			if deadline.IsZero() || b.until.Before(deadline) {
				due, deadline = key, b.until
			}
		}
		var tick <-chan time.Time
		if !deadline.IsZero() {
			timer.Reset(time.Until(deadline))
			tick = timer.C
		}
		select {
		case <-d.ctx.Done():
			return
		case <-tick:
			batch := batches[due]
			delete(batches, due)
			pending -= len(batch.events)
			d.deliverBatch(w, batch)
		case ev := <-queue:
			timer.Stop()
			key, group := batchKey(ev)
			if w.target.Kind == KindSlack && group {
				b := batches[key]
				if b == nil {
					b = &chatBatch{events: map[StackEnv]Event{}}
					batches[key] = b
				}
				pending += b.add(ev)
			} else {
				d.deliverDrift(w, ev)
			}
			dropped := w.takeDropped()
			for _, kind := range slices.Sorted(maps.Keys(dropped)) {
				n := dropped[kind]
				d.report(Result{Target: w.target.Name, Event: kind, Err: fmt.Sprintf("queue full: dropped %d events", n), Dropped: n, At: d.now().UTC()})
			}
		}
	}
}

// deliverDrift delivers ev, keeping which stack@envs the target was sent
// Drift found for. A Drift cleared goes only to a target that was sent
// Drift found for the stack@env since its last Drift cleared.
func (d *Dispatcher) deliverDrift(w *worker, ev Event) {
	if ev.Event != EventDrift || ev.Status == DriftFailed {
		d.deliver(w, ev)
		return
	}
	key := StackEnv{Stack: ev.Stack, Env: ev.Env}
	if ev.Status == DriftClean {
		if !w.driftFound[key] {
			return
		}
		if d.deliver(w, ev) {
			delete(w.driftFound, key)
		}
		return
	}
	if d.deliver(w, ev) {
		w.driftFound[key] = true
	}
}

// deliver sends ev to w's target, retrying transient failures, and
// reports whether it arrived.
func (d *Dispatcher) deliver(w *worker, ev Event, others ...Event) bool {
	target := w.target
	var lastErr string
	attempts := 0
	for attempt := 0; attempt <= len(d.backoff); attempt++ {
		delay := time.Until(w.cooldown)
		if attempt > 0 {
			delay = max(d.backoff[attempt-1], delay)
		}
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-d.ctx.Done():
				timer.Stop()
				return false
			case <-timer.C:
			}
		}
		attempts++
		out := sendOnce(d.ctx, d.client, target, ev, d.now(), d.version, others...)
		retryable, errMsg := out.retryable, out.err
		if out.after > 0 {
			w.cooldown = time.Now().Add(out.after)
		}
		if errMsg == "" {
			d.log.Debug("notification delivered", "notifier", target.Name, "event", ev.Event, "stack", ev.Stack, "env", ev.Env, "attempts", attempts)
			d.report(Result{
				Target:   target.Name,
				Event:    ev.Event,
				OK:       true,
				Attempts: attempts,
				At:       d.now().UTC(),
			})
			return true
		}
		lastErr = errMsg
		if !retryable || d.ctx.Err() != nil {
			break
		}
	}
	if d.ctx.Err() != nil {
		return false
	}
	d.log.Warn("notification delivery failed", "notifier", target.Name, "event", ev.Event, "stack", ev.Stack, "env", ev.Env, "attempts", attempts, "err", lastErr)
	d.report(Result{
		Target:   target.Name,
		Event:    ev.Event,
		OK:       false,
		Err:      lastErr,
		Attempts: attempts,
		At:       d.now().UTC(),
	})
	return false
}

func (d *Dispatcher) report(r Result) {
	if d.onResult != nil {
		d.onResult(r)
	}
}

// SendTest sends one synchronous test notification to target with no retries.
func SendTest(ctx context.Context, target Target, ev Event, timeout time.Duration) error {
	client := newHTTPClient(timeout)
	defer client.CloseIdleConnections()
	if out := sendOnce(ctx, client, target, ev, time.Now().UTC(), ""); out.err != "" {
		return errors.New(out.err)
	}
	return nil
}

// sent is how one attempt at a delivery ended. err is writ's own short
// text, "" when it arrived. after is how long the receiver asked to be
// left before the next attempt, bounded by maxRetryAfter.
type sent struct {
	retryable bool
	err       string
	after     time.Duration
}

// maxRetryAfter bounds the wait a 429's Retry-After asks for, since a
// target's worker sends nothing else while it waits.
const maxRetryAfter = 5 * time.Minute

func failed(retryable bool, msg string) sent { return sent{retryable: retryable, err: msg} }

func sendOnce(ctx context.Context, client *http.Client, target Target, ev Event, now time.Time, version string, others ...Event) sent {
	if err := CheckURL(target.URL); err != nil {
		return failed(false, err.Error())
	}
	var body []byte
	var err error
	switch target.Kind {
	case KindSlack:
		body, err = formatSlack(ev, target, others...)
	case KindWebhook:
		body, err = FormatWebhook(ev)
	default:
		return failed(false, "unknown notifier kind")
	}
	if err != nil {
		return failed(false, err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.URL, bytes.NewReader(body))
	if err != nil {
		return failed(false, "invalid request")
	}
	req.Header.Set("Content-Type", "application/json")
	ua := "writ"
	if version != "" {
		ua = "writ/" + version
	}
	req.Header.Set("User-Agent", ua)
	if target.Kind == KindWebhook {
		ts := now.UTC().Unix()
		req.Header.Set("X-Writ-Event", string(ev.Event))
		if ev.ID != "" {
			req.Header.Set("X-Writ-Delivery", ev.ID)
		}
		req.Header.Set("X-Writ-Timestamp", strconv.FormatInt(ts, 10))
		if len(target.Secret) > 0 {
			req.Header.Set("X-Writ-Signature-256", Sign(target.Secret, ts, body))
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return failed(classifyClientErr(err))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseDrain))
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return sent{}
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return failed(false, "redirect refused")
	case resp.StatusCode == http.StatusTooManyRequests:
		return sent{retryable: true, err: "http status 429", after: retryAfter(resp.Header.Get("Retry-After"), now)}
	case resp.StatusCode >= 500:
		return failed(true, fmt.Sprintf("http status %d", resp.StatusCode))
	default:
		return failed(false, fmt.Sprintf("http status %d", resp.StatusCode))
	}
}

// retryAfter is the wait a Retry-After header asks for, in seconds or as
// an HTTP date, at most maxRetryAfter, and 0 when it asks for none or
// can't be read.
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n <= 0 {
			return 0
		}
		d = time.Duration(min(n, int64(maxRetryAfter/time.Second))) * time.Second
	} else if at, err := http.ParseTime(v); err == nil {
		d = at.Sub(now)
	}
	return min(max(d, 0), maxRetryAfter)
}

// classifyClientErr turns an http.Client error into a short, sanitized error
// message that never includes the target URL, query parameters, or secrets.
func classifyClientErr(err error) (retryable bool, msg string) {
	if errors.Is(err, errRedirectRefused) {
		return false, "redirect refused"
	}
	if errors.Is(err, context.Canceled) {
		return false, "request canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true, "request timed out"
	}
	// A certificate or a name that does not resolve is wrong until an
	// operator fixes it, so it is not tried again, and the text says
	// which.
	var unknownCA x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	var alert tls.AlertError
	switch {
	case errors.As(err, &unknownCA):
		return false, "tls: certificate signed by an unknown authority"
	case errors.As(err, &hostname):
		return false, "tls: certificate is not valid for the host"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return false, "tls: certificate expired or not yet valid"
	case errors.As(err, &invalid), errors.As(err, &verify):
		return false, "tls: certificate not valid"
	case errors.As(err, &alert):
		return false, "tls: handshake failed"
	case errors.Is(err, http.ErrSchemeMismatch):
		return false, "tls: the receiver answered HTTPS with plaintext HTTP"
	case errors.As(err, new(tls.RecordHeaderError)):
		return false, "tls: the receiver did not answer with TLS"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		switch {
		case dns.IsNotFound:
			return false, "dns: no such host"
		case dns.IsTimeout:
			return true, "dns: lookup timed out"
		case dns.IsTemporary:
			return true, "dns: lookup failed"
		}
		return false, "dns: lookup failed"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true, "request timed out"
	}
	return true, "connection failed"
}

// oneLine replaces every control character, and the line and paragraph
// separators, with a space, so a field can't start a line of its own in
// a message.
// MaxReasonRunes is the most of a rejection's reason an event carries.
const MaxReasonRunes = 300

// ReasonText is reason on one line, cut to MaxReasonRunes with an ellipsis.
func ReasonText(reason string) string {
	r := []rune(strings.TrimSpace(oneLine(reason)))
	if len(r) > MaxReasonRunes {
		return string(r[:MaxReasonRunes-1]) + "…"
	}
	return string(r)
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}
