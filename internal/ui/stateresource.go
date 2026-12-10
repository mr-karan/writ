package ui

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/mr-karan/writ/internal/addr"
	"github.com/mr-karan/writ/internal/server"
)

type stateResourceData struct {
	Stack, Env, Address string
	Version, Serial     int64
	// Lines are the instance's objects as tofu state show prints them,
	// from writ serve's masked state.
	Lines []server.DiffLine
}

// stackResource shows the resource instance at ?address= in the newest
// state version of a stack@env, as tofu state show prints it. It reads
// only writ serve's masked state, so a value the mask hid shows as
// (sensitive value).
func (u *UI) stackResource(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	d := stateResourceData{Stack: q.Get("stack"), Env: q.Get("env"), Address: q.Get("address")}
	if d.Stack == "" || d.Env == "" || d.Address == "" {
		f.badRequest("a resource's page needs ?stack=, ?env=, and ?address=")
		return
	}
	p := &page{Title: d.Address + " in " + d.Stack, Section: "overview"}
	p.Here.Env, p.Here.Stack = d.Env, d.Stack
	p.Access = u.srv.BrowserStackAccess(s, d.Stack, d.Env)
	p.Crumbs = []crumb{{d.Env, link("/ui/", "env", d.Env)}, {d.Stack, link("/ui/stack", "stack", d.Stack, "env", d.Env)}, {d.Address, ""}}
	p.CLI = "writ state show " + addr.ShellWord(d.Address) + " --stack " + addr.ShellWord(d.Stack) + " --env " + addr.ShellWord(d.Env)
	var raw json.RawMessage
	if !f.main(link("/v1/state/resources", "env", d.Env, "stack", d.Stack, "address", d.Address), &raw) {
		return
	}
	// Numbers stay as the state wrote them.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc server.StateResourceDoc
	if err := dec.Decode(&doc); err != nil {
		u.log.Error("decode a document", "format", server.FormatStateResource, "err", err)
		u.errorPage(w, r, s, http.StatusInternalServerError, "internal error", []server.Diagnostic{{Severity: "error", Class: "internal", Message: "Writ sent a document the control UI cannot read"}}, f.api)
		return
	}
	d.Version, d.Serial = doc.Version, doc.Serial
	for _, o := range doc.Objects {
		d.Lines = append(d.Lines, server.TofuStateShow(o)...)
	}
	p.Data = d
	f.render("stack-resource", p)
}
