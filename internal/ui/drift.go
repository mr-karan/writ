package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

type driftData struct {
	Env, Stack string
	Every      span
	Check      *server.DriftCheckInfo
	Changes    driftChangesView
	Took       span
	FixCommand bool
}

// driftChangesView holds a drift check's changes for drift-changes,
// linking each address to its resource page when readable and formatting
// any stored masked attribute values through the plan page's formatter.
type driftChangesView struct {
	Outside, Code int
	Changes       []driftChangeRow
	HasValues     bool
}

type driftChangeRow struct {
	Address      string
	ResourceHref string
	Kind         string
	Action       string
	Attributes   []string
	Detail       *tofuChangeView
}

func newDriftChangesView(c *server.DriftCheckInfo, stack, env string, indexed map[string]bool) driftChangesView {
	v := driftChangesView{Outside: c.Outside, Code: c.Code}
	if len(c.Changes) == 0 {
		return v
	}
	withValues := 0
	for i, ch := range c.Changes {
		row := driftChangeRow{
			Address:    ch.Address,
			Kind:       ch.Kind,
			Action:     ch.Action,
			Attributes: ch.Attributes,
		}
		if indexed[ch.Address] && !isDataSourceAddr(ch.Address) {
			row.ResourceHref = link("/ui/stack/resource", "stack", stack, "env", env, "address", ch.Address)
		}
		if len(ch.Values) > 0 {
			cv := driftChangeToTofuView(ch.Address, ch.Kind, ch.Action, ch.Values, "drift-change-"+strconv.Itoa(i+1))
			if len(cv.Attrs) > 0 || len(cv.Unknown) > 0 {
				row.Detail = &cv
				withValues++
			}
		}
		v.Changes = append(v.Changes, row)
	}
	v.HasValues = withValues > 0
	for i := range v.Changes {
		if v.Changes[i].Detail != nil {
			v.Changes[i].Detail.Open = withValues <= unfoldedChanges
		}
	}
	return v
}

func isDataSourceAddr(address string) bool {
	return strings.HasPrefix(address, "data.") || strings.Contains(address, ".data.")
}

// driftChangeToTofuView formats stored masked DriftAttr values through
// the same valueOf / prettyValue / addMapAttrs helpers that the plan
// page uses.
func driftChangeToTofuView(address, kind, action string, vals []server.DriftAttr, anchor string) tofuChangeView {
	cv := tofuChangeView{
		Anchor: anchor,
		Addr:   address,
		Kind:   action,
		Sign:   sign(action),
		Drift:  kind == driftOutside,
	}
	for _, da := range vals {
		cv.HasBefore = cv.HasBefore || da.HasBefore
		cv.HasAfter = cv.HasAfter || da.HasAfter || da.AfterUnknown
	}
	for _, da := range vals {
		av := tofuAttrView{Name: da.Name, Forces: da.Forces, SecretChanges: da.SecretChanges}
		cv.Secret = cv.Secret || av.SecretChanges
		if !av.Forces && !av.SecretChanges && !da.AfterUnknown && !da.AfterPartUnk && cv.addMapAttrs(da.Name, da.Before, da.After) {
			continue
		}
		if da.HasBefore {
			av.Before, av.BeforePretty = valueOf(da.Before), prettyValue(da.Before)
		}
		switch {
		case da.AfterUnknown:
			av.After = "(known after apply)"
		case da.HasAfter:
			av.After, av.AfterPretty = valueOf(da.After), prettyValue(da.After)
			if da.AfterPartUnk {
				av.After += " (parts known after apply)"
			}
		}
		if !cv.HasBefore && av.After == "(known after apply)" {
			cv.Unknown = append(cv.Unknown, av)
		} else {
			cv.Notes = cv.Notes || av.Forces || av.SecretChanges
			cv.Attrs = append(cv.Attrs, av)
		}
	}
	return cv
}

// indexedResources returns the addresses in the newest http state index
// of stack@env when backend is "http" and the reader can read the index.
func (f *fetch) indexedResources(stack, env, backend string) map[string]bool {
	if backend != "http" || stack == "" || env == "" {
		return nil
	}
	var index server.StateIndexDoc
	if !f.also(link("/v1/index", "env", env, "stack", stack), &index) || index.Backend != "http" {
		return nil
	}
	out := make(map[string]bool, len(index.Resources))
	for _, r := range index.Resources {
		out[r.Address] = true
	}
	return out
}

// driftCheck shows one drift check of GET /v1/drift/{id}: what started
// it, its commit and outcome, and the changes it found or its error.
func (u *UI) driftCheck(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	id := r.PathValue("id")
	target := "/v1/drift/" + url.PathEscape(id)
	var raw json.RawMessage
	if r.URL.Query().Get("as") == "json" {
		if !f.main(target, &raw) {
			return
		}
	} else {
		status, body := f.call(target)
		switch status {
		case http.StatusOK:
			f.api = append(f.api, target)
			raw = body
		case http.StatusNotFound:
			if len(id) >= server.MinShortIDLen {
				ref, ok, err := u.srv.BrowserResolveDrift(r.Context(), s, id)
				if err != nil {
					u.log.Error("resolve short drift id", "err", err)
					u.errorPage(w, r, s, http.StatusServiceUnavailable, "unavailable", []server.Diagnostic{{Severity: "error", Class: "state-io", Message: "the control database failed"}}, nil)
					return
				}
				if ok && ref != id {
					http.Redirect(w, r, redirectWithQuery("/ui/drift/"+url.PathEscape(ref), r.URL.RawQuery), http.StatusSeeOther)
					return
				}
			}
			u.errorPage(w, r, s, http.StatusNotFound, "not found", []server.Diagnostic{{Severity: "error", Class: "usage", Message: "no drift check " + id}}, f.api)
			return
		default:
			f.api = append(f.api, target)
			f.refused(status, body)
			return
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc server.DriftCheckDoc
	if err := dec.Decode(&doc); err != nil {
		u.log.Error("decode a document", "format", server.FormatDriftCheck, "err", err)
		u.errorPage(w, r, s, http.StatusInternalServerError, "internal error", []server.Diagnostic{{Severity: "error", Class: "internal", Message: "Writ sent a document the control UI cannot read"}}, f.api)
		return
	}
	if doc.Check == nil {
		u.errorPage(w, r, s, http.StatusInternalServerError, "internal error", []server.Diagnostic{{Severity: "error", Class: "internal", Message: "Writ sent a drift check document with no check"}}, f.api)
		return
	}
	c := doc.Check
	indexed := f.indexedResources(doc.Stack, doc.Env, doc.Backend)
	d := driftData{Env: doc.Env, Stack: doc.Stack, Check: c, Changes: newDriftChangesView(c, doc.Stack, doc.Env, indexed)}
	if every, err := time.ParseDuration(doc.Every); err == nil && every > 0 {
		d.Every = span{doc.Every, fmt.Sprintf("PT%dS", int(every.Seconds()))}
	}
	if c.CheckedAt != "" {
		d.Took.Text, d.Took.ISO = took(c.StartedAt, c.CheckedAt)
	}
	d.FixCommand = strings.HasPrefix(c.Fix, "writ ")
	p := &page{Title: "Drift check " + short(c.Ref), Section: "drift", Data: d}
	p.Here.Env, p.Here.Stack = doc.Env, doc.Stack
	p.Crumbs = []crumb{
		{doc.Env, link("/ui/", "env", doc.Env)},
		{doc.Stack, link("/ui/stack", "stack", doc.Stack, "env", doc.Env, "view", "drift")},
		{Name: p.Title},
	}
	if c.Status == "planning" {
		p.Refresh = 5
	}
	f.render("drift-check", p)
}
