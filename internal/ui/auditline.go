package ui

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// auditLine is an audit row as one sentence in the past tense, led by who
// acted, and the facts the row's details list.
type auditLine struct {
	// Actor leads the sentence. ActorKind selects the icon for a principal.
	Actor     string
	ActorKind string
	// Principal is true when Actor names the row's principal.
	Principal bool
	Parts     []auditPart
	// Refused is true for a row whose decision was not allowed and that
	// needed one: denied, auth-failed, refused, or error.
	Refused bool
	// Request is the method and path the row records, with the route's
	// wildcards filled from the row or elided, "" for an event.
	Request string
	// Serial, Lineage, and Version are those of an adoption, read from
	// its reason.
	Serial, Lineage, Version string
	// ReasonSaid is true when the sentence includes the reason.
	ReasonSaid bool
}

// Says reports whether the sentence links href.
func (l auditLine) Says(href string) bool {
	for _, p := range l.Parts {
		if p.Href == href {
			return true
		}
	}
	return false
}

// auditPart is a piece of a sentence: plain words, an id that links, a
// link, or a value set as code.
type auditPart struct {
	Text, Href string
	// Kind is "" for words, id, code, summary, or attached punctuation.
	Kind string
}

func words(s string) auditPart { return auditPart{Text: s} }

func planPart(id string) []auditPart {
	if id == "" {
		return []auditPart{words("a plan")}
	}
	return []auditPart{words("plan"), {Text: short(id), Href: "/ui/plans/" + id, Kind: "id"}}
}

func runPart(id string) []auditPart {
	if id == "" {
		return []auditPart{words("a run")}
	}
	return []auditPart{words("run"), {Text: short(id), Href: "/ui/runs/" + id, Kind: "id"}}
}

// sentence joins words, a plan, a run, or a value into parts. A string
// that is "{plan}" or "{run}" stands for the row's plan or run.
func sentence(r server.AuditRow, bits ...string) []auditPart {
	var out []auditPart
	for _, b := range bits {
		switch b {
		case "{plan}":
			out = append(out, planPart(r.Plan)...)
		case "{run}":
			out = append(out, runPart(r.Run)...)
		default:
			out = append(out, words(b))
		}
	}
	return out
}

// auditPhrases are what a request of each route did, by method and route
// as an audit row records them, for a row that was allowed or needed no
// decision.
var auditPhrases = map[string][]string{
	"POST /v1/auth/device":                  {"started a sign-in from the CLI"},
	"POST /v1/auth/device/token":            {"asked whether a CLI sign-in finished"},
	"POST /v1/auth/browser":                 {"started a sign-in in the browser"},
	"POST /v1/auth/browser/token":           {"finished a sign-in in the browser"},
	"DELETE /v1/auth/session":               {"signed out"},
	"GET /v1/sessions":                      {"listed the sessions"},
	"DELETE /v1/sessions/{id}":              {"ended a session"},
	"GET /v1/whoami":                        {"read who they are signed in as"},
	"GET /v1/plans":                         {"listed plans"},
	"POST /v1/plans":                        {"requested", "{plan}"},
	"GET /v1/plans/{id}":                    {"read", "{plan}"},
	"POST /v1/plans/{id}/approvals":         {"approved", "{plan}"},
	"DELETE /v1/plans/{id}/approvals/mine":  {"withdrew an approval of", "{plan}"},
	"POST /v1/plans/{id}/reject":            {"rejected", "{plan}"},
	"POST /v1/approvals":                    {"approved the plans of a pipeline"},
	"GET /v1/runs/{id}":                     {"read", "{run}"},
	"GET /v1/runs/{id}/log":                 {"read the log of", "{run}"},
	"GET /v1/applies":                       {"listed runs"},
	"GET /v1/config":                        {"read the config"},
	"GET /v1/policy":                        {"read the policy"},
	"GET /v1/policy/hits":                   {"read policy hits"},
	"POST /v1/apply-requests/{key}/outcome": {"asked for the outcome of an apply"},
	"GET /v1/repos":                         {"listed repositories"},
	"POST /v1/repos":                        {"added a repository"},
	"GET /v1/repos/{name}":                  {"read a repository"},
	"POST /v1/dev/ui-link":                  {"opened the control UI from the CLI"},
	"GET /v1/drift":                         {"listed drift checks"},
	"GET /v1/drift/{id}":                    {"read a drift check"},
	"GET /v1/index":                         {"read the state index"},
	"GET /v1/overview":                      {"read the overview"},
	"GET /v1/audit":                         {"read the audit log"},
	"POST /v1/state/migrate":                {"moved the state to Writ's http backend"},
	"POST /v1/state/pull":                   {"pulled the unsealed state"},
	"POST /ui/plans/{id}/approve":           {"approved", "{plan}"},
	"POST /ui/plans/{id}/reject":            {"rejected", "{plan}"},
	"POST /ui/plans/{id}/apply":             {"asked to apply", "{plan}"},
	"POST /ui/repos/new":                    {"added a repository"},
	"POST /ui/settings":                     {"changed their settings"},
	"POST /ui/logout":                       {"signed out"},
}

// stateOps are what a request of the state backend did, by its op.
var stateOps = map[string]string{
	"state-read":   "read the state",
	"state-write":  "wrote the state",
	"state-lock":   "locked the state",
	"state-unlock": "unlocked the state",
}

// adoptReason is the start of an adoption's reason, as POST
// /v1/state/adopt writes it for the http backend and for S3.
var adoptReason = regexp.MustCompile(`^adopted (?:state version (\d+) of \S+, )?serial (\d+) of lineage ([^\s:]+)`)

// routeWildcard is a wildcard of a route pattern.
var routeWildcard = regexp.MustCompile(`\{[^}]*\}`)

// auditSentence says what an audit row records as one sentence. A row
// it has no words for says its method, route, and status, or its kind,
// as code, so nothing the row records is hidden.
func auditSentence(r server.AuditRow) auditLine {
	l := auditLine{Request: auditRequest(r)}
	l.Actor, l.ActorKind, l.Principal = auditActor(r)
	if m := adoptReason.FindStringSubmatch(r.Reason); m != nil && (r.Kind == "state-adopt" || r.Op == "adopt") {
		l.Version, l.Serial, l.Lineage = m[1], m[2], m[3]
	}
	switch r.Decision {
	case "denied", "auth-failed", "refused", "error":
		l.Refused = true
		l.Parts = withSummary(refusalParts(r), r.Summary)
		return l
	}
	switch r.Kind {
	case "started":
		l.Parts = sentence(r, "started")
		return l
	case "plan-started":
		l.Parts = sentence(r, "requested", "{plan}")
		return l
	case "plan-finished":
		l.Actor, l.ActorKind, l.Principal = "", "", false
		l.Parts, l.ReasonSaid = withSummary(append(planPart(r.Plan), words(planFinished(r.Reason))), r.Summary), true
		return l
	case "apply-finished":
		l.Actor, l.ActorKind, l.Principal = "", "", false
		l.Parts = append(append(runPart(r.Run), words("of")), planPart(r.Plan)...)
		l.Parts, l.ReasonSaid = append(l.Parts, words(runFinished(r.Reason))), true
		return l
	case "state-unlock":
		if r.Route == "" {
			l.Parts = sentence(r, "released the state lock of", "{run}")
			return l
		}
	case "repo-added":
		l.Parts = sentence(r, "added a repository the config lists")
		return l
	case "repo-removed":
		l.Parts = sentence(r, "removed a repository")
		return l
	case "sign-in":
		l.Parts = sentence(r, "signed in")
		return l
	case "sign-out":
		l.Parts = sentence(r, "signed out")
		return l
	case "state-adopt":
		l.Parts = adopted(l)
		return l
	case "state-migrate":
		l.Parts = sentence(r, "moved the state to Writ's http backend")
		return l
	case "state-move":
		if len(r.Stacks) == 2 {
			l.Parts = sentence(r, "moved state from", r.Stacks[0]+"@"+r.Env, "to", r.Stacks[1]+"@"+r.Env)
		} else {
			l.Parts = sentence(r, "moved state between stacks")
		}
		return l
	case "state-pull":
		l.Parts = sentence(r, "pulled the unsealed state")
		return l
	}
	if r.Op == "hook" {
		if parts, ok := hookParts(r, &l); ok {
			l.Parts = parts
			return l
		}
	}
	if s, ok := stateOps[r.Op]; ok && strings.HasPrefix(r.Route, "/v1/tfstate/") {
		l.Parts = sentence(r, s)
		switch {
		case r.Run != "":
			l.Parts = append(l.Parts, sentence(r, "for", "{run}")...)
		case r.Plan != "":
			l.Parts = append(l.Parts, sentence(r, "for", "{plan}")...)
		}
		return l
	}
	key := r.Method + " " + r.Route
	switch {
	case key == "POST /v1/state/adopt":
		l.Parts = adopted(l)
	case key == "POST /v1/plans/{id}/reject":
		l.Parts, l.ReasonSaid = rejected(r), true
	case key == "POST /v1/runs":
		l.Parts = applyParts(r)
	case auditPhrases[key] != nil:
		l.Parts = sentence(r, auditPhrases[key]...)
	case strings.HasPrefix(r.Route, "/ui/static/"):
		l.Parts = sentence(r, "loaded the control UI's files")
	case (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.Route, "/ui/"):
		l.Parts = sentence(r, "opened a page of the control UI")
	default:
		l.Actor, l.ActorKind, l.Principal = "", "", false
		if l.Request != "" {
			l.Parts = []auditPart{{Text: l.Request + " " + strconv.Itoa(r.Status), Kind: "code"}}
		} else {
			l.Parts = []auditPart{{Text: r.Kind, Kind: "code"}}
		}
	}
	return l
}

// rejected says who rejected a plan, of which stack@env, and why: "alice
// rejected plan 931d8c00 for prod (app): the subnet overlaps".
func rejected(r server.AuditRow) []auditPart {
	parts := sentence(r, "rejected", "{plan}")
	if r.Env != "" {
		where := "for " + r.Env
		if len(r.Stacks) == 1 {
			where += " (" + r.Stacks[0] + ")"
		}
		parts = append(parts, words(where))
	}
	if r.Reason == "" {
		return parts
	}
	if last := &parts[len(parts)-1]; last.Kind == "" {
		last.Text += ":"
	} else {
		parts = append(parts, words("for the reason:"))
	}
	return append(parts, words(r.Reason))
}

func withSummary(parts []auditPart, summary string) []auditPart {
	if summary != "" {
		return append(parts, auditPart{Text: ":", Kind: "punct"}, auditPart{Text: summary, Kind: "summary"})
	}
	return parts
}

func planFinished(status string) string {
	switch status {
	case server.PlanPending:
		return "needs approval"
	case server.PlanApproved:
		return "is ready to apply"
	case server.PlanNoChanges:
		return "found the stack up to date"
	case server.PlanRefused:
		return "was refused"
	case server.PlanFailed:
		return "failed"
	case server.PlanSuperseded:
		return "was replaced"
	}
	return "finished"
}

func runFinished(status string) string {
	switch status {
	case server.RunApplied:
		return "succeeded"
	case "failed":
		return "failed"
	default:
		return "finished"
	}
}

func applyParts(r server.AuditRow) []auditPart {
	if strings.HasPrefix(r.Reason, "a repeat of the key ") {
		return sentence(r, "retrieved", "{run}", "of", "{plan}")
	}
	if r.Status == 200 || r.Run == "" {
		return sentence(r, "skipped the apply for", "{plan}")
	}
	verb := "started applying"
	if r.RunStatus == server.RunApplied {
		verb = "applied"
	}
	parts := append(sentence(r, verb, "{plan}", "(run"), auditPart{Text: short(r.Run), Href: "/ui/runs/" + r.Run, Kind: "id"},
		auditPart{Text: ")", Kind: "punct"})
	if r.Op == "override" {
		parts = append(parts, words("with an override"))
	}
	return parts
}

func adopted(l auditLine) []auditPart {
	switch {
	case l.Version != "":
		return []auditPart{words("adopted state version"), {Text: l.Version, Kind: "code"}}
	case l.Serial != "":
		return []auditPart{words("adopted serial"), {Text: l.Serial, Kind: "code"}}
	}
	return []auditPart{words("adopted a state")}
}

// hookParts says what a forge's webhook delivery did: it queued a read
// of the default branch's head, or was taken and read nothing.
func hookParts(r server.AuditRow, l *auditLine) ([]auditPart, bool) {
	forge, ok := strings.CutPrefix(r.Principal, "forge ")
	if !ok {
		return nil, false
	}
	switch forge {
	case "gitlab":
		l.Actor, l.Principal = "GitLab", false
	case "github":
		l.Actor, l.Principal = "GitHub", false
	}
	l.ActorKind = ""
	if r.Decision == "allowed" {
		return []auditPart{words("push queued a read of the default branch")}, true
	}
	return []auditPart{words("sent a delivery that queued nothing")}, true
}

// auditActor is who a row says acted: its principal, the Git host of a
// webhook, OpenTofu for a run's call to the state backend, Writ for an
// event of its own, or a caller that never proved who it was.
func auditActor(r server.AuditRow) (name, kind string, principal bool) {
	switch {
	case r.Principal == "config" && r.PrincipalKind == "":
		return "Writ", "", false
	case r.PrincipalKind == "ci-job" && r.Principal != "":
		return ciIdentity(r), r.PrincipalKind, true
	case r.Principal != "":
		return r.Principal, r.PrincipalKind, true
	case strings.HasPrefix(r.Route, "/v1/tfstate/") && (r.Decision == "allowed" || r.Decision == "none"):
		return "OpenTofu", "", false
	case r.Kind != "request" && r.Kind != "sign-in" && r.Kind != "sign-out" && r.Kind != "state-write":
		return "Writ", "", false
	}
	return "a caller", "", false
}

func refusalParts(r server.AuditRow) []auditPart {
	switch {
	case r.Kind == "sign-in" || strings.HasPrefix(r.Route, "/v1/auth/"):
		return sentence(r, "could not sign in")
	case r.Op == "apply":
		return sentence(r, "could not apply", "{plan}")
	case r.Op == "plan":
		return sentence(r, "could not request", "{plan}")
	case r.Op == "approve" && strings.HasSuffix(r.Route, "/reject"):
		return sentence(r, "could not reject", "{plan}")
	case r.Op == "approve":
		return sentence(r, "could not approve", "{plan}")
	case r.Op == "hook":
		return sentence(r, "could not deliver a webhook")
	case r.Plan != "":
		return sentence(r, "could not complete a request for", "{plan}")
	case r.Run != "":
		return sentence(r, "could not complete a request for", "{run}")
	}
	return sentence(r, "could not complete a request")
}

func ciIdentity(r server.AuditRow) string {
	if id, ok := strings.CutPrefix(r.Via, "gitlab job "); ok && id != "" {
		if name := auditPersonName(r); name != "" {
			return "#" + id + " (" + name + ")"
		}
		return "#" + id
	}
	if _, id, ok := strings.Cut(r.Principal, " #"); ok {
		return "#" + id
	}
	if _, id, ok := strings.Cut(r.Principal, " run "); ok {
		return "#" + id
	}
	return r.Principal
}

// auditRequest is the method and path a row records, with each wildcard
// of its route filled from what the row shows, or elided: a route
// pattern's braces never show.
func auditRequest(r server.AuditRow) string {
	if r.Route == "" {
		return ""
	}
	path := routeWildcard.ReplaceAllStringFunc(r.Route, func(w string) string {
		switch w {
		case "{$}":
			return ""
		case "{id}":
			switch {
			case strings.Contains(r.Route, "/plans/") && r.Plan != "":
				return r.Plan
			case strings.Contains(r.Route, "/runs/") && r.Run != "":
				return r.Run
			}
		case "{run}":
			if r.Run != "" {
				return r.Run
			}
		case "{stack}":
			if len(r.Stacks) == 1 {
				return r.Stacks[0]
			}
		case "{forge}":
			if f, ok := strings.CutPrefix(r.Principal, "forge "); ok {
				return f
			}
		case "{repo}":
			if repo := server.HookRepo(r); repo != "" {
				return repo
			}
		}
		return "…"
	})
	if r.Method == "" {
		return path
	}
	return r.Method + " " + path
}
