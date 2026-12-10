package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// Remote commands talk to a control plane. The server is the first of
// --server (dev for the dev control plane), WRIT_SERVER, the one control
// plane the user holds a session of writ login for, and the dev control
// plane. The token is the
// first of WRIT_ID_TOKEN, the ID token a GitHub Actions job asks for, the
// session for that server, and the dev token when the server is the dev
// control plane. No command starts a control
// plane: a process that a command leaves running has no owner.

// RemoteOptions are the flags every --remote command shares.
type RemoteOptions struct {
	// Stack names the stack on the server.
	Stack string
}

// remoteFailed prints a refused request's document, as JSON or as its
// diagnostics, and returns ErrFailed. A body that is no refusal, such as a
// proxy's error page or an answer of a newer writ serve that this writ
// does not know, is printed by neither: the error says what came, and
// writ writes the failure document.
func (a *App) remoteFailed(asJSON bool, doc []byte) error {
	if !json.Valid(doc) {
		return errors.New("writ serve, or a proxy before it, refused the request with a body that is not JSON")
	}
	diags, ok := refusalDiags(doc)
	if !ok {
		return a.unusable("an answer that is not a refusal and not one this command expects" + formatWords(doc))
	}
	if asJSON {
		a.opts.Stdout.Write(doc)
		return ErrFailed
	}
	for _, d := range diags {
		fmt.Fprintf(a.humanOutput(), "%s: %s: %s\n", d.Severity, d.Class, escapeHuman(d.Message, false))
	}
	return ErrFailed
}

// readForDisplay leaves a document for the caller's human formatter. A nil
// document means the read failed or the output was already written.
func (a *App) readForDisplay(ctx context.Context, r *remote, path string, asJSON bool) ([]byte, error) {
	doc, err := r.get(ctx, path, remoteTimeout)
	if re, ok := errors.AsType[*remoteError](err); ok {
		return nil, a.remoteFailed(asJSON, re.doc)
	}
	if err != nil {
		return nil, err
	}
	if asJSON {
		_, err := a.opts.Stdout.Write(doc)
		return nil, err
	}
	return doc, nil
}

func formatWords(doc []byte) string {
	var head struct {
		Format string `json:"format"`
		OK     *bool  `json:"ok"`
	}
	if json.Unmarshal(doc, &head) != nil || head.Format == "" {
		return ""
	}
	w := " (" + escapeHuman(head.Format[:min(len(head.Format), 64)], false)
	if head.OK != nil {
		w += fmt.Sprintf(", ok %t", *head.OK)
	}
	return w + ")"
}

func (a *App) tofuStack() bool {
	ents, err := os.ReadDir(a.opts.Dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(ents, func(e fs.DirEntry) bool {
		ext := filepath.Ext(e.Name())
		return ext == ".tf" || ext == ".tofu"
	})
}

// RemotePlanOptions are the flags of `writ plan --remote`.
type RemotePlanOptions struct {
	RemoteOptions
	JSON bool
	// HintMergeRequest is the merge request the plan belongs to, which the
	// server keeps only for a merge request pipeline.
	HintMergeRequest int
	// Repo and Commit name the commit to plan, and no file is read: a CI
	// job with no checkout sends them. A CI job's token names its own
	// repository, so Repo may be empty there.
	Repo, Commit string
	// DefaultBranch plans the newest commit of the default branch of Repo,
	// or of the repository that holds the stack when Repo is empty. writ
	// serve reads that commit from the forge itself, so the client sends
	// none, and the plan is of the branch: a control plane that applies
	// only its default branch's plans applies it. No file is read.
	DefaultBranch bool
	// InferEnv uses the server's state to choose the environment when
	// neither a flag nor WRIT_ENV names one.
	InferEnv bool
	// SlotWait is how long to keep asking while writ serve refuses the
	// plan with 429 because its plan slots are busy; 0 asks as a command
	// always does, a few times over about 30 seconds.
	SlotWait time.Duration
	// SkipMergeGate plans a merge request's commit that the merge gate
	// would hold, as when the merge request has the label
	// writ-merge-anyway.
	SkipMergeGate bool
}

// RemotePlan sends a plan to writ serve, waits for it, and prints it. The
// plan names a commit, which the control plane fetches: --commit, or the
// commit of a clean work tree of a repository the control plane reads.
func (a *App) RemotePlan(ctx context.Context, o RemotePlanOptions) (err error) {
	defer escapeError(&err, o.JSON)
	r, doc, err := a.sendRemotePlan(ctx, o)
	if err != nil {
		return err
	}
	return a.printRemotePlan(ctx, r, o.JSON, doc)
}

// sendRemotePlan sends a plan to writ serve and waits for it to end. A
// refused request prints its document and returns ErrFailed.
func (a *App) sendRemotePlan(ctx context.Context, o RemotePlanOptions) (*remote, []byte, error) {
	if o.Commit != "" && !forge.IsSHA(o.Commit) {
		return nil, nil, usagef("--commit %q is not a commit's full id", o.Commit)
	}
	if o.DefaultBranch && o.Commit != "" {
		return nil, nil, usagef("--default-branch plans the default branch's newest commit, which writ serve reads itself, so it takes no --commit")
	}
	if o.SlotWait < 0 || o.SlotWait > maxSlotWait {
		return nil, nil, usagef("--slot-wait %s must be between 0 and %s", o.SlotWait, maxSlotWait)
	}
	// The slot wait starts before the first token is fetched, which it
	// bounds too.
	var deadline time.Time
	rctx := ctx
	if o.SlotWait > 0 {
		deadline = time.Now().Add(o.SlotWait)
		var cancel context.CancelFunc
		rctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	r, err := a.remote(rctx)
	if err != nil {
		return nil, nil, err
	}
	req := server.PlanRequest{Format: server.FormatPlanRequest, Env: a.opts.Env, Hints: server.Hints{MergeRequest: o.HintMergeRequest}, SkipMergeGate: o.SkipMergeGate}
	var source string
	switch {
	case o.DefaultBranch:
		if o.Stack == "" {
			wt, err := a.stackWorkTree(rctx, r)
			if err != nil {
				return nil, nil, usageHintf("writ plan --default-branch --stack STACK", "cannot infer the stack: %v, so name the stack with --stack", err)
			}
			if o.Repo != "" && o.Repo != wt.repo.Name {
				return nil, nil, usageHintf("writ plan --default-branch --repo REPO --stack STACK", "--repo %s does not match %s in this directory", o.Repo, wt.repo.Name)
			}
			o.Repo, o.Stack = wt.repo.Name, wt.name
		} else {
			r.explain("Stack", o.Stack, "--stack")
			if o.Repo != "" {
				r.explain("Repo", o.Repo, "--repo")
			}
		}
		req.Stacks, req.Source = []string{o.Stack}, &server.SourceRequest{Repo: o.Repo, DefaultBranch: true}
		of := "its repository"
		if o.Repo != "" {
			of = "repository " + o.Repo
		}
		source = "the newest commit of the default branch of " + of
	case o.Commit != "" || o.Repo != "":
		ci := (r.tokenFrom == tokenCI || r.tokenFrom == tokenActions) && !strings.HasPrefix(r.token, server.SessionPrefix)
		if !ci {
			return nil, nil, usageHintf("writ plan --remote --default-branch --repo REPO --stack STACK", "--commit is for CI jobs")
		}
		if o.Stack == "" {
			return nil, nil, usagef("--commit and --repo name a commit to plan, and no file is read, so name the stack with --stack")
		}
		req.Stacks, req.Source = []string{o.Stack}, &server.SourceRequest{Repo: o.Repo, Commit: o.Commit}
		r.explain("Stack", o.Stack, "--stack")
		if o.Repo != "" {
			r.explain("Repo", o.Repo, "--repo")
		}
		source = cmp.Or(forge.Short(o.Commit), "the job's commit")
	default:
		if !a.tofuStack() {
			return nil, nil, usageHintf("writ --dir STACK_DIRECTORY plan", "%s holds no .tf or .tofu file: writ serve plans OpenTofu stacks only", a.path("."))
		}
		dir, err := filepath.Abs(a.opts.Dir)
		if err != nil {
			return nil, nil, err
		}
		wt := a.findWorkTree(rctx, r, filepath.Clean(dir))
		if o.SlotWait > 0 && rctx.Err() != nil {
			return nil, nil, fmt.Errorf("the slot wait of %s ended while writ looked for the work tree's repository on writ serve", o.SlotWait)
		}
		if wt.source != nil && o.Stack != "" && o.Stack != wt.name {
			wt.source, wt.why = nil, "--stack "+o.Stack+" is not the stack's name "+wt.name+" in repository "+wt.repo.Name
		}
		if wt.source == nil {
			return nil, nil, usagef("%s is an OpenTofu stack, which writ serve plans only by commit, and this plan cannot be of a commit: %s", a.path("."), wt.why)
		}
		req.Stacks, req.Source = []string{wt.name}, wt.source
		wt.explain(r)
		source = fmt.Sprintf("repository %s at %s%s", wt.repo.Name, forge.Short(wt.source.Commit), refWords(wt.source.Ref))
	}
	stack := req.Stacks[0]
	switch {
	case req.Env != "" || o.InferEnv:
		if req.Env, err = a.stackEnvironment(rctx, r, stack, "plan"); err != nil {
			return nil, nil, err
		}
	case r.dev:
		r.explain("Env", server.DevEnv, "dev default")
	default:
		return nil, nil, usageHintf("writ plan --env ENV", "writ serve needs --env to plan this stack")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, nil, err
	}
	if !o.JSON {
		fmt.Fprintf(humanOut(a.opts.Stderr), "commit plan of %s@%s: %s, sent to %s\n", stack, cmp.Or(req.Env, server.DevEnv), source, r.base)
	}
	status, resp, err := a.postPlan(ctx, r, body, o.SlotWait, deadline)
	if err == nil && status == http.StatusConflict {
		status, resp, err = a.waitMergeGate(ctx, r, body, resp)
	}
	if err != nil {
		return nil, nil, err
	}
	if status == http.StatusOK {
		return r, resp, nil
	}
	if status != http.StatusAccepted {
		return nil, nil, a.remoteFailed(o.JSON, resp)
	}
	var created server.RemotePlan
	if err := json.Unmarshal(resp, &created); err != nil || created.Plan == nil {
		return nil, nil, fmt.Errorf("writ serve answered 202 with a body that is not %s", server.FormatRemotePlan)
	}
	doc, err := a.waitPlan(ctx, r, created.Plan.Ref)
	if err != nil {
		return nil, nil, err
	}
	return r, doc, nil
}

var runIDRE = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func refWords(ref string) string {
	if ref == "" {
		return ""
	}
	return " (" + strings.TrimPrefix(ref, "refs/heads/") + ")"
}

// waitPlan follows the plan until it leaves planning. A refusal's
// document is the answer.
func (a *App) waitPlan(ctx context.Context, r *remote, ref string) ([]byte, error) {
	path := "/v1/plans/" + url.PathEscape(ref) + "?wait=" + remotePollWait.String()
	return a.follow(ctx, r, func() string { return path }, "plan", ref, "planning", func(status int, doc []byte) (bool, error) {
		if err := notJSON(status, doc, "plan", ref); err != nil {
			return false, err
		}
		if status >= 300 {
			return true, nil
		}
		var p server.RemotePlan
		if err := json.Unmarshal(doc, &p); err != nil || p.Plan == nil {
			return false, fmt.Errorf("writ serve sent a plan that is not %s", server.FormatRemotePlan)
		}
		return p.Plan.Status != "planning", nil
	})
}

// printRemotePlan prints a writ.remote-plan/v0 document: as is with --json,
// else a line that names the plan and the plan's text, with its changes
// as printPlanText shows them.
func (a *App) printRemotePlan(ctx context.Context, r *remote, asJSON bool, doc []byte) error {
	var p server.RemotePlan
	if err := json.Unmarshal(doc, &p); err != nil {
		return fmt.Errorf("writ serve sent a plan that is not %s", server.FormatRemotePlan)
	}
	if g := p.MergeGate; p.OK && p.Plan == nil && g != nil && g.Outcome == server.GateUnchanged {
		if asJSON {
			_, err := a.opts.Stdout.Write(doc)
			return err
		}
		fmt.Fprintf(a.humanOutput(), "This merge request leaves %s@%s as it is at %s, the head of the default branch, so Writ made no plan.\n", g.Stack, g.Env, forge.Short(g.Head))
		return nil
	}
	if _, refused := refusalDiags(doc); !refused && (p.Format != server.FormatRemotePlan || p.Plan == nil) {
		return a.unusable("a body that is not " + server.FormatRemotePlan + " with a plan" + formatWords(doc))
	}
	if asJSON {
		if _, err := a.opts.Stdout.Write(doc); err != nil {
			return err
		}
	} else {
		out := a.humanOutput()
		if p.Plan != nil {
			printPlanLine(out, p.Plan)
		}
		for _, d := range p.Diagnostics {
			fmt.Fprintf(out, "%s: %s: %s\n", d.Severity, d.Class, escapeHuman(d.Message, false))
		}
		printPlanText(out, p)
	}
	if !p.OK || p.Plan == nil || p.Plan.Status == server.PlanRefused || p.Plan.Status == server.PlanFailed {
		if !asJSON && p.Plan != nil && len(p.Plan.Stacks) == 1 {
			plan := p.Plan
			command := fmt.Sprintf("writ plan --remote --env %s --stack %s", plan.Env, plan.Stacks[0].Stack)
			if r != nil && r.onDefaultBranch(ctx, plan.Source) {
				command += " --default-branch --repo " + plan.Source.Repo
			}
			a.try(command)
		}
		return ErrFailed
	}
	return nil
}

// diffStyles color the lines of server.TofuDiff by their kind.
var diffStyles = map[string]style{
	"create": green, "delete": red, "replace": red, "update": yellow,
	"forget": yellow, "read": cyan, "head": bold, "note": dim,
}

// printPlanText prints a plan's text. An OpenTofu plan's list of changes
// gives way to OpenTofu's own text of the plan, as writ serve masked it,
// in color on a terminal. A plan that keeps no such text prints
// server.TofuDiff of its masked document in its place, under a line that
// says so.
func printPlanText(o out, p server.RemotePlan) {
	doc := tofuDocument(p.Document)
	if doc == nil {
		io.WriteString(o, p.Text)
		return
	}
	for _, l := range server.PlanAsText(p.Text, p.TofuText, p.TofuTextNote, doc) {
		o.line(diffStyles[l.Kind].of(l.Text))
	}
}

// tofuDocument reads a plan's document as the masked document of an
// OpenTofu plan, which has a format_version, nil for any other document.
// Numbers stay as written.
func tofuDocument(raw json.RawMessage) *mask.Plan {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var p mask.Plan
	if dec.Decode(&p) != nil || p.FormatVersion == "" {
		return nil
	}
	return &p
}

func (r *remote) onDefaultBranch(ctx context.Context, source server.PlanSourceInfo) bool {
	branch, ok := strings.CutPrefix(source.Ref, "refs/heads/")
	if !ok || branch == "" || source.Repo == "" || source.Commit == "" {
		return false
	}
	body, err := r.get(ctx, "/v1/repos/"+url.PathEscape(source.Repo), remoteTimeout)
	if err != nil {
		return false
	}
	var doc server.RepoDoc
	return json.Unmarshal(body, &doc) == nil && doc.OK && doc.Format == server.FormatRepo &&
		doc.Repo.Name == source.Repo && doc.Repo.DefaultBranch == branch
}

func printPlanLine(w io.Writer, p *server.PlanInfo) {
	stacks := make([]string, len(p.Stacks))
	for i, s := range p.Stacks {
		stacks[i] = s.Stack
	}
	who := escapeHuman(p.Author.Display, false)
	from := "of files sent, never applied by a team's control plane"
	if p.Source.Kind == server.SourceCommit {
		from = "of " + p.Source.Repo + " at " + forge.Short(p.Source.Commit)
	}
	switch p.Status {
	case server.PlanReady:
		fmt.Fprintf(w, "Plan %s for %s (%s) is %s.\nMade by %s, %s. Expires %s.\n", p.ID, p.Env, strings.Join(stacks, ", "), p.Status, who, from, p.ExpiresAt)
		if v := p.ApplyVerdict; v != nil {
			switch {
			case v.Allowed():
				fmt.Fprintf(w, "To apply, run writ apply --remote %s\n", p.ID)
			case v.Reason == server.ApplyNotDefaultBranch && v.Fix != "":
				fmt.Fprintln(w, escapeHuman(v.Fix, false))
			}
		}
	case server.PlanPreview:
		fmt.Fprintf(w, "Plan %s for %s (%s) is a preview.\nMade by %s, %s.\n", p.ID, p.Env, strings.Join(stacks, ", "), who, from)
		// A preview's verdict for a CI job or a person without apply says
		// why they cannot apply, which no one can do for a preview.
		if v := p.ApplyVerdict; v != nil && v.Reason == server.ApplyNotDefaultBranch && v.Fix != "" {
			fmt.Fprintln(w, escapeHuman(v.Fix, false))
		} else {
			fmt.Fprintln(w, "Merge the change, then apply the default-branch plan.")
		}
	case "planning":
		fmt.Fprintf(w, "Plan %s for %s (%s), by %s, is still planning.\n", p.Ref, p.Env, strings.Join(stacks, ", "), who)
	case "no-changes":
		fmt.Fprintf(w, "Plan %s for %s (%s), by %s, changes no resource: there is nothing to apply.\n", p.ID, p.Env, strings.Join(stacks, ", "), who)
	default:
		name := p.ID
		if name == "" {
			name = p.Ref
		}
		fmt.Fprintf(w, "Plan %s for %s (%s), by %s, is %s.\n", name, p.Env, strings.Join(stacks, ", "), who, p.Status)
		if p.SupersededWhy != "" {
			fmt.Fprintf(w, "Superseded: %s.\n", escapeHuman(p.SupersededWhy, false))
		}
		if p.Run != "" {
			fmt.Fprintf(w, "Run %s applied it: writ show --remote %s\n", p.Run, p.Run)
		}
	}
}

// ShowOptions are the flags of `writ show --remote ID`: a plan's id or
// ref, or a run's id.
type ShowOptions struct {
	JSON bool
	ID   string
}

// Show prints a plan writ serve keeps, by its id or its ref, or a run.
func (a *App) Show(ctx context.Context, o ShowOptions) (err error) {
	defer escapeError(&err, o.JSON)
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	doc, err := r.get(ctx, "/v1/plans/"+url.PathEscape(o.ID), remoteTimeout)
	// A plan's ref and a run's id look alike: an id that names no plan
	// may name a run.
	if re, ok := errors.AsType[*remoteError](err); ok && re.status == http.StatusNotFound && runIDRE.MatchString(o.ID) {
		doc, err = r.get(ctx, "/v1/runs/"+url.PathEscape(o.ID), remoteTimeout)
		if err == nil {
			return a.printRemoteRun(o.JSON, doc)
		}
	}
	if re, ok := errors.AsType[*remoteError](err); ok {
		if re.status == http.StatusBadRequest || re.status == http.StatusNotFound {
			a.try("writ plans")
		}
		return a.remoteFailed(o.JSON, re.doc)
	}
	if err != nil {
		return err
	}
	return a.printRemotePlan(ctx, r, o.JSON, doc)
}

// RemoteRuns is `writ runs --remote`: the runs writ serve started in
// --env, newest first, of the stack --stack names, or of every stack.
func (a *App) RemoteRuns(ctx context.Context, o RemoteOptions, limit int, asJSON bool) (err error) {
	defer escapeError(&err, asJSON)
	if limit < 1 || limit > 200 {
		return usagef("--limit with --remote must be 1 to 200, got %d", limit)
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	env := a.opts.Env
	if env == "" {
		if !r.dev {
			return usagef("--remote needs --env: writ serve lists the runs of one environment")
		}
		env = server.DevEnv
	}
	q := url.Values{"env": {env}, "limit": {strconv.Itoa(limit)}}
	if o.Stack != "" {
		if err := server.CheckStackName(o.Stack); err != nil {
			return usagef("--stack: %v", err)
		}
		q.Set("stack", o.Stack)
	}
	doc, err := a.readForDisplay(ctx, r, "/v1/applies?"+q.Encode(), asJSON)
	if doc == nil {
		return err
	}
	var runs server.RemoteRuns
	if err := json.Unmarshal(doc, &runs); err != nil || runs.Format != server.FormatRemoteRuns {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatRemoteRuns)
	}
	out := a.humanOutput()
	if len(runs.Runs) == 0 {
		fmt.Fprintf(out, "writ serve has started no run in %s.\n", env)
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tSTARTED\tSTACK\tSTATUS\tBY\tPLAN")
	for _, run := range runs.Runs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", run.ID, run.StartedAt, escapeHuman(run.Stack, true), run.Status, escapeHuman(cmp.Or(run.Actor.Display, run.Actor.Person), true), dash(run.Plan))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if runs.More {
		fmt.Fprintf(out, "Older runs are left out; raise --limit, up to 200.\n")
	}
	return nil
}

// Whoami is `writ whoami`: the control plane and how it was found, who
// the token speaks for and where it came from, its teams, and the grants
// that apply to them.
func (a *App) Whoami(ctx context.Context, asJSON bool) (err error) {
	defer escapeError(&err, asJSON)
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	doc, err := a.readForDisplay(ctx, r, "/v1/whoami", asJSON)
	if doc == nil {
		return err
	}
	var w server.Whoami
	if err := json.Unmarshal(doc, &w); err != nil || w.Principal == nil {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatWhoami)
	}
	out := a.humanOutput()
	p := w.Principal
	switch r.tokenFrom {
	case tokenSession:
		fmt.Fprintf(out, "Signed in as %s (%s).\n", escapeHuman(p.Display, false), escapeHuman(dash(p.Person), false))
		fmt.Fprintf(out, "Control plane %s (%s). Issuer %s. Sign-in expires %s.\n", r.base, r.from, p.Issuer, dash(p.Expires))
	case tokenDev:
		fmt.Fprintf(out, "%s (%s), dev token of %s\n", r.base, r.from, escapeHuman(p.Display, false))
	default:
		fmt.Fprintf(out, "%s (%s), %s token of %s in %s: %s, person %s, expires %s\n", r.base, r.from, p.Kind, p.Issuer, r.tokenFrom,
			escapeHuman(p.Display, false), escapeHuman(dash(p.Person), false), dash(p.Expires))
	}
	fmt.Fprintf(out, "Teams: %s\n", dash(strings.Join(w.Teams, ", ")))
	if len(w.Grants) == 0 {
		fmt.Fprintln(out, "No grants.")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ENVIRONMENT\tSTACK\tCAN\tRISKS")
	for _, g := range w.Grants {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", strings.Join(g.Envs, ","), strings.Join(g.Stacks, ","), strings.Join(g.Can, " "), dash(strings.Join(g.Risks, " ")))
	}
	return tw.Flush()
}
