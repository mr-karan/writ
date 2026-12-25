package server

import (
	"encoding/json"
	"time"
)

// Document formats of the API. The CLI's own documents, such as
// writ.plan.json/v2 and writ.state/v1, travel inside or as the body,
// unchanged.
const (
	FormatServer      = "writ.server/v0"
	FormatHealth      = "writ.health/v0"
	FormatWhoami      = "writ.whoami/v0"
	FormatPlanRequest = "writ.plan-request/v1"
	FormatRemotePlan  = "writ.remote-plan/v0"
	FormatPlanStatus  = "writ.plan-status/v0"
	FormatRemotePlans = "writ.remote-plans/v0"
	FormatError       = "writ.error/v0"
	FormatRepoRequest = "writ.repo-request/v0"
	FormatRepo        = "writ.repo/v0"
	FormatRepos       = "writ.repos/v0"
	FormatRunRequest  = "writ.run-request/v1"
	FormatRemoteRun   = "writ.remote-run/v0"
	FormatRemoteRuns  = "writ.remote-runs/v0"
	FormatDevice      = "writ.device/v0"
	FormatBrowser     = "writ.browser/v0"
	FormatSession     = "writ.session/v0"
	FormatSessions    = "writ.sessions/v0"
)

// Diagnostic is a diagnostic of the API's own documents, in the fields
// every Writ document's diagnostics have.
type Diagnostic struct {
	Severity string `json:"severity"`
	Class    string `json:"class"`
	Message  string `json:"message"`
}

// ServerInfo is GET /v1/server.
type ServerInfo struct {
	Format  string `json:"format"`
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	URL     string `json:"url"`
	// Dev is true for writ serve --dev, which a CLI may find on its own.
	Dev     bool         `json:"dev"`
	Issuers []IssuerInfo `json:"issuers"`
	// Login is true when writ login is set up: a people issuer exists.
	Login bool `json:"login"`
	// DeviceIssuers are the people issuers whose identity providers
	// offer the device flow, which writ login uses with them by default.
	// writ login signs in with the others in a browser.
	DeviceIssuers []string     `json:"device_issuers"`
	Diagnostics   []Diagnostic `json:"diagnostics"`
}

// IssuerInfo is one trusted issuer.
type IssuerInfo struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
	// Identity names whose user ids the issuer's tokens carry: a person
	// is IDENTITY/user/ID.
	Identity string `json:"identity"`
}

// Health is GET /healthz.
type Health struct {
	Format      string         `json:"format"`
	OK          bool           `json:"ok"`
	Database    bool           `json:"database"`
	Issuers     []IssuerHealth `json:"issuers"`
	Diagnostics []Diagnostic   `json:"diagnostics"`
}

// IssuerHealth is one issuer's key set.
type IssuerHealth struct {
	Name string `json:"name"`
	// KeysAt is the last good fetch of the key set.
	KeysAt string `json:"keys_at"`
	// ClockOffsetMS is the issuer's clock minus this host's, from the Date
	// header of that fetch. Absent when the issuer sent no Date.
	ClockOffsetMS *int64 `json:"clock_offset_ms,omitempty"`
}

// Whoami is GET /v1/whoami.
type Whoami struct {
	Format      string       `json:"format"`
	OK          bool         `json:"ok"`
	Principal   *Principal   `json:"principal"`
	Teams       []string     `json:"teams"`
	Grants      []GrantRow   `json:"grants"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// Principal is who a verified token speaks for.
type Principal struct {
	Kind    string `json:"kind"` // ci-job
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
	Display string `json:"display"`
	// Person is the stable id of the person behind the token, such as
	Person  string `json:"person"`
	Expires string `json:"expires_at"`
	// Session is the id of the session a person signed in with, "" for a
	// CI job or the dev user. It names the session in GET and DELETE
	// /v1/sessions; it is not the token.
	Session string `json:"session,omitempty"`
}

// GrantRow is one grant that applies to the principal.
type GrantRow struct {
	Grant  int      `json:"grant"` // 1-based position in the config's grants
	Envs   []string `json:"envs"`
	Stacks []string `json:"stacks"`
	Can    []string `json:"can"`
	Risks  []string `json:"risks"`
}

// PlanRequest is the body of POST /v1/plans. Source names the commit of a
// repository to plan, which the control plane fetches.
type PlanRequest struct {
	Format string         `json:"format"`
	Env    string         `json:"env"`
	Stacks []string       `json:"stacks"`
	Hints  Hints          `json:"hints"`
	Source *SourceRequest `json:"source,omitempty"`
	// SkipMergeGate plans a merge request's commit that the merge gate
	// would hold. The plan's origin records it.
	SkipMergeGate bool `json:"skip_merge_gate,omitempty"`
}

// SourceRequest names a commit to plan. From a CI job, Repo and Commit may
// be left out: the token's project and sha give them, and when given they
// must equal the token's.
type SourceRequest struct {
	Repo   string `json:"repo"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
	// DefaultBranch asks for the newest commit of the repository's default
	// branch, as the forge shows it now, in place of Ref and Commit. Repo
	// may then be left out too: writ serve plans the repository whose
	// default branch holds the stack. A CI job plans its own commit, and
	// may not set it.
	DefaultBranch bool `json:"default_branch,omitempty"`
}

// Hints are what a job says about itself. They pick where a note goes and
// never decide anything.
type Hints struct {
	MergeRequest int `json:"merge_request,omitempty"`
}

// RemotePlan is a kept plan, as POST /v1/plans and GET /v1/plans/{id}
// return it.
type RemotePlan struct {
	Format string    `json:"format"`
	OK     bool      `json:"ok"`
	Plan   *PlanInfo `json:"plan"`
	// Document is the writ.plan.json/v2 document of the plan, as writ plan
	// --json prints it, once the plan ends.
	Document json.RawMessage `json:"document"`
	// Text is the plan as writ plan prints it.
	Text string `json:"text"`
	// TofuText is the plan as OpenTofu prints it, `tofu show` of the saved
	// plan, masked. A plan without it has TofuTextNote when writ serve
	// kept the text back, which says why, and neither when it was made
	// before writ serve kept the text. GET /v1/plans/{id} alone sets them.
	TofuText     string `json:"tofu_text,omitempty"`
	TofuTextNote string `json:"tofu_text_note,omitempty"`
	// Policy is the writ.policy-decision/v1 of the plan point, null when
	// no policy judged the plan.
	Policy json.RawMessage `json:"policy"`
	// Shared are the resources a plan not yet applied would change or take
	// over that another stack@env manages too. GET /v1/plans/{id} alone
	// sets it.
	Shared []SharedResource `json:"shared,omitempty"`
	// Network is the writ.network/v1 of the plan's run, null under
	// egress_mode off or when OpenTofu did not run.
	Network json.RawMessage `json:"network"`
	// MergeGate is the merge gate's answer when it started no plan: on 200
	// when the merge request leaves the stack unchanged, and on 409.
	MergeGate   *MergeGate   `json:"merge_gate,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// PlanStatus is GET /v1/plans/{id}/status: the status and newer_plan that
// GET /v1/plans/{id} gives the same caller.
type PlanStatus struct {
	Format      string       `json:"format"`
	OK          bool         `json:"ok"`
	Status      string       `json:"status"`
	NewerPlan   string       `json:"newer_plan,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// PlanInfo is a plan's resource fields.
type PlanInfo struct {
	// Ref names the plan from the request on. ID is the saved plan's
	// signature, known when the plan ends; "" before.
	Ref               string      `json:"ref"`
	ID                string      `json:"id"`
	Status            string      `json:"status"`
	Env               string      `json:"env"`
	Stacks            []PlanStack `json:"stacks"`
	Author            Principal   `json:"author"`
	RequestedAt       string      `json:"requested_at"`
	MadeAt            string      `json:"made_at,omitempty"`
	ExpiresAt         string      `json:"expires_at,omitempty"`
	Risks             []string    `json:"risks"`
	TeamsThatMayApply []string    `json:"teams_that_may_apply"`
	// StartedBy is what started the plan: StartedByPerson for a person's
	// session or the dev user, StartedByCI for a CI job, or StartedByWrit
	// for automatic planning.
	StartedBy string `json:"started_by"`
	// Origin identifies a CI run when known. For a plan started by
	// Writ after a merge, merged_request is the merge request number.
	Origin json.RawMessage `json:"origin"`
	// SupersededBy is the id of a newer saved plan of the same stack@env
	// from the same merge request, "" when none.
	SupersededBy string `json:"superseded_by"`
	// NewerPlan is the id of a newer plan that makes this live plan stale,
	// "" when none.
	NewerPlan string `json:"newer_plan,omitempty"`
	// Merge is the merge request whose merge changed the stack, on a plan
	// of the default branch when the Git host named one.
	Merge *PlanMergeInfo `json:"merge,omitempty"`
	// MergedPlan is the plan of the merge linked to a review plan's stack
	// and environment. Only GET /v1/plans/{id} fills it.
	MergedPlan string `json:"merged_plan,omitempty"`
	// ApplyVerdict and ApplyBlocked report eligibility on GET /v1/plans/{id}.
	ApplyVerdict *ApplyVerdict `json:"apply_verdict,omitempty"`
	ApplyBlocked string        `json:"apply_blocked,omitempty"`
	// Source is what the plan was made from.
	Source PlanSourceInfo `json:"source"`
	// SupersededWhy says why the plan was superseded.
	SupersededWhy string `json:"superseded_why,omitempty"`
	// History is each change of the plan's status, oldest first. Only GET
	// /v1/plans/{id} fills it.
	History []PlanEvent `json:"history,omitempty"`
	// Run is the run that applied the plan, "" before one began.
	Run string `json:"run,omitempty"`
	// Override is the reason recorded on the run that applied this plan.
	Override string `json:"override,omitempty"`
	// NoRefresh is true for a plan that ran with -refresh=false under
	// merge_request_plans (with refresh = false), so it shows no drift.
	NoRefresh bool `json:"no_refresh,omitempty"`
	// PreviewProviderEnv is true for a plan that ran with
	// merge_request_plans.provider_env values in place of the env's
	// provider_env, and with -refresh=false when NoRefresh.
	PreviewProviderEnv bool `json:"preview_provider_env,omitempty"`
	// PolicyOutcome is what the set GET /v1/plans?policy_set= names did
	// to the plan at the plan point, deny or warn. Only that list fills it.
	PolicyOutcome string `json:"policy_outcome,omitempty"`
	// Yours is true when the caller started the plan, opened its merge
	// request, or merged it.
	Yours bool `json:"yours,omitempty"`
}

// PlanMergeInfo is the merge request a default-branch plan stands for:
// its number, title, and page, who merged it, and who opened it.
type PlanMergeInfo struct {
	Number int64  `json:"number"`
	Title  string `json:"title,omitempty"`
	URL    string `json:"url,omitempty"`
	// Display is who merged it, as the Git host names them.
	Display string `json:"display,omitempty"`
	// AuthorDisplay is who opened it, as the Git host names them.
	AuthorDisplay string `json:"author_display,omitempty"`
}

// PlanEvent is one change of a plan's status.
type PlanEvent struct {
	At     string `json:"at"`
	From   string `json:"from"`
	To     string `json:"to"`
	Person string `json:"person,omitempty"`
	By     string `json:"by,omitempty"`
	Run    string `json:"run,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// RunRequest is the body of POST /v1/runs. It names a default-branch plan by ID.
type RunRequest struct {
	Format string `json:"format"`
	Plan   string `json:"plan,omitempty"`
	// Override is a person's reason for applying despite an overridable block.
	Override string `json:"override,omitempty"`
}

// RemoteRun is writ.remote-run/v0: an apply the control plane runs, as
// POST /v1/runs and GET /v1/runs/{id} return it.
type RemoteRun struct {
	Format string   `json:"format"`
	OK     bool     `json:"ok"`
	Run    *RunInfo `json:"run"`
	// Document is writ.tofu-apply/v0 once the run ends, or writ.apply/v0
	// for an apply that could not start or was lost, and null before.
	Document json.RawMessage `json:"document"`
	// Text is the apply as writ apply prints it, once the run ends.
	Text string `json:"text"`
	// Policy is the writ.policy-decision/v1 of the apply point that let
	// the run begin, null when no policy judged it.
	Policy json.RawMessage `json:"policy"`
	// Network is the writ.network/v1 of the run, null while it applies,
	// under egress_mode off, or when OpenTofu did not run.
	Network     json.RawMessage `json:"network"`
	Diagnostics []Diagnostic    `json:"diagnostics"`
}

// RemoteRuns is GET /v1/applies: the runs writ serve started, newest
// first, without their documents.
type RemoteRuns struct {
	Format string    `json:"format"`
	OK     bool      `json:"ok"`
	Runs   []RunInfo `json:"runs"`
	// More is true when older runs were left out.
	More bool `json:"more"`
	// Next is the cursor of the following page, "" on the last.
	Next        string       `json:"next,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// RunInfo is a run's fields.
type RunInfo struct {
	ID       string    `json:"id"`
	Plan     string    `json:"plan"`
	Status   string    `json:"status"`
	Env      string    `json:"env"`
	Stack    string    `json:"stack"`
	Actor    Principal `json:"actor"`
	Override string    `json:"override"`
	// NamedBy is plan when the request named the plan's id, and merged
	// when it named a merged commit, MergedCommit.
	NamedBy      string `json:"named_by"`
	MergedCommit string `json:"merged_commit,omitempty"`
	RoleSession  string `json:"role_session,omitempty"`
	StartedAt    string `json:"started_at"`
	EndedAt      string `json:"ended_at,omitempty"`
	// Sources is the source digest of the run's plan. Only GET
	// /v1/applies sets it.
	Sources string `json:"sources,omitempty"`
}

// PlanSourceInfo is what a plan was made from: a commit of a repository.
// A plan kept from before writ serve planned only commits has none.
type PlanSourceInfo struct {
	Kind   string `json:"kind"` // SourceCommit
	Repo   string `json:"repo,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
	// RefCheck is how a commit plan's ref was checked: on-ref when the
	// forge showed the commit is on the ref, no-ref when the plan names
	// none.
	RefCheck string `json:"ref_check,omitempty"`
}

// SourceCommit is the kind of a plan's source.
const SourceCommit = "commit"

// PlanStack is one stack of a plan.
type PlanStack struct {
	Stack        string `json:"stack"`
	Changes      int    `json:"changes"`
	SourceDigest string `json:"source_digest"`
}

// RemotePlans is GET /v1/plans.
type RemotePlans struct {
	Format      string       `json:"format"`
	OK          bool         `json:"ok"`
	Plans       []PlanInfo   `json:"plans"`
	Next        string       `json:"next,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// RepoRequest is the body of POST /v1/repos. It names a forge and a
// project, and never a credential: the forge's token is a file the config
// names.
type RepoRequest struct {
	Format string `json:"format"`
	Name   string `json:"name"`
	// Forge is a forge's name in the config, or the host of its URL. Under
	// writ serve --dev, dir names a local Git repository.
	Forge string `json:"forge"`
	// Project is the project's path, such as acme/infra, or its id; for
	// dir, the absolute path of the repository.
	Project string `json:"project"`
	// Path is the directory in the project that holds the stacks.
	Path   string `json:"path"`
	Prefix string `json:"prefix"`
}

// RepoInfo is a repository's fields.
type RepoInfo struct {
	Name          string `json:"name"`
	Forge         string `json:"forge"`
	Kind          string `json:"kind"`
	ForgeURL      string `json:"forge_url"`
	Project       string `json:"project"`
	ProjectID     string `json:"project_id"`
	Path          string `json:"path"`
	Prefix        string `json:"prefix"`
	DefaultBranch string `json:"default_branch"`
	WebURL        string `json:"web_url"`
	// Origin is api for a repository added through POST /v1/repos, and
	// config for one the config pins.
	Origin  string `json:"origin"`
	AddedBy string `json:"added_by"`
	AddedAt string `json:"added_at"`
	// Head is the newest commit of the default branch read.
	Head       string `json:"head"`
	HeadReadAt string `json:"head_read_at"`
	PolledAt   string `json:"polled_at"`
	// Error says why the last poll failed, "" when it worked.
	Error   string `json:"error"`
	ErrorAt string `json:"error_at,omitempty"`
	// Stacks counts the stacks found at the head, in writ.repos/v0 only.
	Stacks *int `json:"stacks,omitempty"`
}

// RepoDoc is writ.repo/v0: a repository and the stacks found at the head
// of its default branch.
type RepoDoc struct {
	Format      string       `json:"format"`
	OK          bool         `json:"ok"`
	Repo        RepoInfo     `json:"repo"`
	Commit      *CommitInfo  `json:"commit"`
	Stacks      []FoundStack `json:"stacks"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// CommitInfo is a commit the control plane read.
type CommitInfo struct {
	SHA    string `json:"sha"`
	ReadAt string `json:"read_at"`
	// Files and Bytes count the estate's own files.
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// FoundStack is an OpenTofu stack discovery found in a commit.
type FoundStack struct {
	// Stack is its name on the control plane: the prefix and its
	// directory from the repository's path.
	Stack string `json:"stack"`
	// Dir is its directory in the project.
	Dir string `json:"dir"`
	// Served are the environments this control plane plans the stack in,
	// and NotServed the ones it does not.
	Served    []string        `json:"served"`
	NotServed []string        `json:"not_served"`
	Providers []FoundProvider `json:"providers"`
}

// FoundProvider is a provider a stack's .terraform.lock.hcl pins, and
// whether this control plane runs it.
type FoundProvider struct {
	Source  string `json:"source"`
	Version string `json:"version"`
	Runs    bool   `json:"runs"`
}

// ReposDoc is writ.repos/v0.
type ReposDoc struct {
	Format string `json:"format"`
	OK     bool   `json:"ok"`
	// Pinned is set when the config lists the repositories.
	Pinned      bool         `json:"pinned"`
	Repos       []RepoInfo   `json:"repos"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
