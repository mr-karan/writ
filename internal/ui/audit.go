package ui

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

type auditData struct {
	Env, Stack, Person, Op, Result, Plan, Run, Since, Until, Cursor string
	PersonName                                                      string
	Envs, Ops, Results                                              []string
	EnvPick, OpPick, ResultPick, TimePick                           picker
	Filtered, MoreOpen                                              bool
	Errors                                                          []auditFormError
	APIErrors                                                       []server.Diagnostic
	PersonChoices                                                   []auditPersonChoice
	// Reads shows the reads beside the changes. With no op filter the
	// page shows only the changes, as GET /v1/audit?changes=true does,
	// unless reads=1 asks for every row.
	Reads bool
	// ChangesHref and ReadsHref are the page with only the changes and
	// with the reads too.
	ChangesHref, ReadsHref string
	Rows                   []auditView
	Next                   string
}

// auditView is an audit row and the sentence the page says of it.
type auditView struct {
	server.AuditRow
	Line         auditLine
	PersonName   string
	TimelinePlan string
	// Reads is the reads parameter of the page's links.
	Reads string
}

// ReadsParam is the reads parameter of a link of the audit page: "1" when the
// page shows the reads, else "", which link leaves out.
func (d auditData) ReadsParam() string {
	if d.Reads {
		return "1"
	}
	return ""
}

// Changes reports whether the page shows only the changes.
func (d auditData) Changes() bool { return !d.Reads && d.Op == "" }

func (d auditData) Timeline() bool { return d.Plan != "" }

func (d auditData) PageLabel() string {
	if d.Timeline() {
		return "Later entries"
	}
	return "Older entries"
}

// audit shows the audit log newest first, or a plan's timeline oldest first.
func (u *UI) audit(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	result := q.Get("result")
	resultBad := false
	switch result {
	case "", "all":
		result = ""
	case "done", "refused":
	default:
		resultBad = true
		result = ""
	}
	d := auditData{
		Env:     q.Get("env"),
		Stack:   strings.TrimSpace(q.Get("stack")),
		Person:  strings.TrimSpace(q.Get("person")),
		Op:      q.Get("op"),
		Result:  result,
		Plan:    strings.TrimSpace(q.Get("plan")),
		Run:     strings.TrimSpace(q.Get("run")),
		Since:   strings.TrimSpace(q.Get("since")),
		Until:   strings.TrimSpace(q.Get("until")),
		Cursor:  q.Get("cursor"),
		Reads:   q.Get("reads") == "1",
		Ops:     server.AuditOps,
		Results: server.AuditResults,
	}
	sinceAPI, untilAPI := d.Since, d.Until
	var sinceAt, untilAt time.Time
	sinceOK, untilOK := true, true
	if d.Since != "" {
		t, err := parseAuditTime(d.Since, false)
		if err != nil {
			sinceOK = false
			d.Errors = append(d.Errors, auditFormError{Message: "Since must be a UTC date, date with time, or RFC 3339 timestamp, such as", Code: "2026-11-19"})
		} else {
			sinceAt = t
			sinceAPI = t.Format(time.RFC3339)
		}
	}
	if d.Until != "" {
		t, err := parseAuditTime(d.Until, true)
		if err != nil {
			untilOK = false
			d.Errors = append(d.Errors, auditFormError{Message: "Until must be a UTC date, date with time, or RFC 3339 timestamp, such as", Code: "2026-11-19"})
		} else {
			untilAt = t
			untilAPI = t.Format(time.RFC3339)
		}
	}
	if sinceOK && untilOK && !sinceAt.IsZero() && !untilAt.IsZero() && !untilAt.After(sinceAt) {
		d.Errors = append(d.Errors, auditFormError{Message: "Until must be after since."})
	}
	if resultBad {
		d.Errors = append(d.Errors, auditFormError{Message: "Result must be all, done, or refused."})
	}
	if d.Stack != "" && d.Env == "" {
		d.Errors = append(d.Errors, auditFormError{Message: "Stack requires an environment."})
	}
	if len(d.Person) > 256 {
		d.Errors = append(d.Errors, auditFormError{Message: "Person exceeds the allowed length."})
	}
	if d.Op != "" && !slices.Contains(server.AuditOps, d.Op) {
		d.Errors = append(d.Errors, auditFormError{Message: "Operation must be one of the listed operations."})
	}
	notFound := false
	badInput := len(d.Errors) > 0
	planAPI, runAPI := d.Plan, d.Run
	asJSON := q.Get("as") == "json"
	if !asJSON {
		if d.Plan != "" && !server.IsFullPlanKey(d.Plan) {
			if len(d.Plan) < server.MinShortIDLen {
				badInput = true
				d.Errors = append(d.Errors, auditFormError{Message: "Plan must be a full plan ID or ref, or at least eight characters of one."})
			} else {
				full, ok, err := u.srv.BrowserAuditResolvePlan(r.Context(), s, d.Plan)
				if err != nil {
					u.log.Error("resolve audit plan prefix", "err", err)
					u.errorPage(w, r, s, http.StatusServiceUnavailable, "unavailable", []server.Diagnostic{{Severity: "error", Class: "state-io", Message: "the control database failed"}}, nil)
					return
				}
				if ok {
					d.Plan, planAPI = full, full
				} else {
					notFound = true
					d.Errors = append(d.Errors, auditFormError{Message: "Plan could not be found:", Code: d.Plan})
				}
			}
		}
		if d.Run != "" && !server.IsFullRunID(d.Run) {
			if len(d.Run) < server.MinShortIDLen {
				badInput = true
				d.Errors = append(d.Errors, auditFormError{Message: "Run must be a full run ID, or at least eight characters of one."})
			} else {
				full, ok, err := u.srv.BrowserAuditResolveRun(r.Context(), s, d.Run)
				if err != nil {
					u.log.Error("resolve audit run prefix", "err", err)
					u.errorPage(w, r, s, http.StatusServiceUnavailable, "unavailable", []server.Diagnostic{{Severity: "error", Class: "state-io", Message: "the control database failed"}}, nil)
					return
				}
				if ok {
					d.Run, runAPI = full, full
				} else {
					notFound = true
					d.Errors = append(d.Errors, auditFormError{Message: "Run could not be found:", Code: d.Run})
				}
			}
		}
	}

	changes := ""
	if d.Changes() {
		changes = "true"
	}
	order := ""
	if d.Timeline() {
		order = "oldest"
	}
	if asJSON {
		var doc server.AuditDoc
		target := link("/v1/audit",
			"env", d.Env, "stack", d.Stack, "person", d.Person, "op", d.Op, "result", q.Get("result"), "changes", changes,
			"plan", q.Get("plan"), "run", q.Get("run"), "since", sinceAPI, "until", untilAPI, "cursor", d.Cursor, "order", order, "fold", "true",
		)
		f.main(target, &doc)
		return
	}

	// Resolve a Person display name (anything without a '/' person-ID separator)
	// against audit rows visible to this session.
	if len(d.Errors) == 0 && d.Person != "" && !strings.Contains(d.Person, "/") {
		matches, err := u.srv.BrowserAuditPeople(r.Context(), s, d.Person)
		if err != nil {
			u.log.Error("lookup audit people", "err", err)
			u.errorPage(w, r, s, http.StatusServiceUnavailable, "unavailable", []server.Diagnostic{{Severity: "error", Class: "state-io", Message: "the control database failed"}}, nil)
			return
		}
		switch len(matches) {
		case 1:
			d.Person, d.PersonName = matches[0].Person, matches[0].Display
		default:
			if len(matches) > 1 {
				for _, m := range matches {
					d.PersonChoices = append(d.PersonChoices, auditPersonChoice{
						Display: m.Display,
						Person:  m.Person,
						Href: link("/ui/audit",
							"env", d.Env, "stack", d.Stack, "person", m.Person, "op", d.Op, "result", d.Result,
							"plan", d.Plan, "run", d.Run, "since", d.Since, "until", d.Until, "reads", d.ReadsParam()),
					})
				}
			}
		}
	}

	status := http.StatusOK
	if len(d.Errors) > 0 {
		if notFound && !badInput {
			status = http.StatusNotFound
		} else {
			status = http.StatusBadRequest
		}
	} else if len(d.PersonChoices) == 0 {
		target := link("/v1/audit",
			"env", d.Env, "stack", d.Stack, "person", d.Person, "op", d.Op, "result", d.Result, "changes", changes,
			"plan", planAPI, "run", runAPI, "since", sinceAPI, "until", untilAPI, "cursor", d.Cursor, "order", order, "fold", "true",
		)
		f.api = append(f.api, target)
		apiStatus, body := f.call(target)
		switch {
		case apiStatus == http.StatusOK:
			var doc server.AuditDoc
			if err := json.Unmarshal(body, &doc); err != nil {
				u.log.Error("decode a document", "target", target, "err", err)
				u.errorPage(w, r, s, http.StatusInternalServerError, "internal error", []server.Diagnostic{{Severity: "error", Class: "internal", Message: "Writ sent a document the control UI cannot read"}}, f.api)
				return
			}
			if d.Person == s.Person {
				d.PersonName = s.Display
			}
			for _, row := range doc.Rows {
				name := auditPersonName(row)
				if d.Person != "" && d.PersonName == "" && row.Person == d.Person {
					d.PersonName = name
				}
				d.Rows = append(d.Rows, auditView{AuditRow: row, Line: auditSentence(row), PersonName: name, TimelinePlan: d.Plan, Reads: d.ReadsParam()})
			}
			d.Next = doc.Next
		case apiStatus == http.StatusBadRequest:
			_, diags := refusalOf(body)
			if len(diags) == 0 {
				diags = []server.Diagnostic{{Severity: "error", Class: "usage", Message: "invalid filter"}}
			}
			d.APIErrors = diags
			status = http.StatusBadRequest
		default:
			f.refused(apiStatus, body)
			return
		}
	}

	if envs, ok := f.envNames(); ok {
		d.Envs = envs
	}
	if d.Env != "" && !slices.Contains(d.Envs, d.Env) {
		d.Envs = append(slices.Clone(d.Envs), d.Env)
	}
	d.EnvPick = newPicker("Env", d.Env, d.Envs, func(e string) string {
		st := d.Stack
		if e == "" {
			st = ""
		}
		return link("/ui/audit", "env", e, "stack", st, "person", d.Person, "op", d.Op, "result", d.Result, "plan", d.Plan, "run", d.Run, "since", d.Since, "until", d.Until, "reads", d.ReadsParam())
	})
	d.OpPick = newPicker("Op", d.Op, server.AuditOps, func(op string) string {
		return link("/ui/audit", "env", d.Env, "stack", d.Stack, "person", d.Person, "op", op, "result", d.Result, "plan", d.Plan, "run", d.Run, "since", d.Since, "until", d.Until, "reads", d.ReadsParam())
	})
	d.ResultPick = newPicker("Result", d.Result, server.AuditResults, func(res string) string {
		return link("/ui/audit", "env", d.Env, "stack", d.Stack, "person", d.Person, "op", d.Op, "result", res, "plan", d.Plan, "run", d.Run, "since", d.Since, "until", d.Until, "reads", d.ReadsParam())
	})
	d.ChangesHref = link("/ui/audit", "env", d.Env, "stack", d.Stack, "person", d.Person, "result", d.Result, "plan", d.Plan, "run", d.Run, "since", d.Since, "until", d.Until)
	d.ReadsHref = link("/ui/audit", "env", d.Env, "stack", d.Stack, "person", d.Person, "result", d.Result, "plan", d.Plan, "run", d.Run, "since", d.Since, "until", d.Until, "reads", "1")
	d.TimePick = auditTimePicker(u.now().UTC().Truncate(time.Second), d)
	d.MoreOpen = d.Stack != "" || d.Person != "" || d.Run != "" || d.Since != "" || d.Until != "" || len(d.Errors) > 0 || len(d.APIErrors) > 0 || len(d.PersonChoices) > 0
	d.Filtered = d.Env != "" || d.Op != "" || d.Result != "" || d.Timeline() || d.MoreOpen
	p := &page{
		Title:   "Audit log",
		Section: "audit",
		Data:    d,
		Crumbs:  []crumb{{Name: "Audit log"}},
	}
	if status == http.StatusOK && len(d.PersonChoices) == 0 && d.Result == "" {
		cliData := d
		cliData.Since, cliData.Until = sinceAPI, untilAPI
		p.CLI = auditCLI(cliData)
	}
	if d.Env != "" && d.Stack != "" {
		p.Here.Env, p.Here.Stack = d.Env, d.Stack
	}
	f.renderStatus(status, "audit", p)
}

func auditTimePicker(now time.Time, d auditData) picker {
	current := "all"
	if d.Since != "" || d.Until != "" {
		current = "custom"
	}
	p := picker{Label: "Time", Value: current}
	p.Items = append(p.Items, pickItem{
		Name:    "all",
		Href:    link("/ui/audit", "env", d.Env, "stack", d.Stack, "person", d.Person, "op", d.Op, "result", d.Result, "plan", d.Plan, "run", d.Run, "reads", d.ReadsParam()),
		Current: d.Since == "" && d.Until == "",
	})
	for _, w := range []struct {
		name string
		d    time.Duration
	}{
		{"last hour", time.Hour},
		{"last day", 24 * time.Hour},
		{"last week", 7 * 24 * time.Hour},
		{"last month", 30 * 24 * time.Hour},
	} {
		since := now.Add(-w.d).Format(time.RFC3339)
		p.Items = append(p.Items, pickItem{
			Name: w.name,
			Href: link("/ui/audit", "env", d.Env, "stack", d.Stack, "person", d.Person, "op", d.Op, "result", d.Result, "plan", d.Plan, "run", d.Run, "since", since, "reads", d.ReadsParam()),
		})
	}
	return p
}

func auditCLI(d auditData) string {
	parts := []string{"writ audit --remote"}
	if d.Changes() {
		parts = append(parts, "--changes")
	}
	for _, kv := range [][2]string{
		{"--env", d.Env}, {"--stack", d.Stack}, {"--person", d.Person},
		{"--op", d.Op}, {"--plan", d.Plan}, {"--run", d.Run},
		{"--since", d.Since}, {"--until", d.Until},
	} {
		if kv[1] != "" {
			parts = append(parts, kv[0], kv[1])
		}
	}
	if d.Cursor != "" && !d.Timeline() {
		parts = append(parts, "--cursor", d.Cursor)
	}
	return strings.Join(parts, " ")
}

func auditPersonName(r server.AuditRow) string {
	if r.Person == "" {
		return ""
	}
	if r.PrincipalKind == "ci-job" {
		if i := strings.LastIndex(r.Principal, " ("); i >= 0 && strings.HasSuffix(r.Principal, ")") {
			return r.Principal[i+2 : len(r.Principal)-1]
		}
		return ""
	}
	return r.Principal
}

// auditRecord names one audit row in writ.audit/v0 by its request id (and
// env when set, since pipeline approvals across environments share a
// request id).
func auditRecord(r server.AuditRow) string {
	if r.Request == "" {
		return ""
	}
	if r.Env != "" {
		return record("request", r.Request, "env", r.Env)
	}
	return record("request", r.Request)
}
