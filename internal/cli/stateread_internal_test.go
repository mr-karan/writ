package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// Canaries of readState: one the state marks sensitive, one in a
// sensitive output, one the mask knows that nothing marks, as writ
// serve's provider_env gives it, and another stack's sensitive output
// that a terraform_remote_state data source read, which nothing marks.
const (
	cliMarked = "cli-marked-attr-4e1b07"
	cliOutput = "cli-output-9c3fa2"
	cliKnown  = "cli-known-secret-62d8e5"
	cliRemote = "cli-remote-output-0f83d1"
)

const cliRawState = `{"version":4,"serial":7,"lineage":"L",
 "outputs":{"pw":{"value":"` + cliOutput + `","type":"string","sensitive":true},"pet":{"value":"keen-mole","type":"string"},"seen":{"value":"x-` + cliKnown + `","type":"string"}},
 "resources":[{"mode":"managed","type":"random_password","name":"db","provider":"provider[\"registry.opentofu.org/hashicorp/random\"]","instances":[
  {"index_key":"` + cliKnown + `","attributes":{"id":"none","result":"` + cliMarked + `","keepers":{"a":"` + cliKnown + `"},"length":20},
   "sensitive_attributes":[[{"type":"get_attr","value":"result"}]]}]},
  {"mode":"data","type":"terraform_remote_state","name":"b","provider":"provider[\"terraform.io/builtin/terraform\"]","instances":[
   {"schema_version":0,"attributes":{"backend":"local","config":{"value":{"path":"../b/terraform.tfstate"},"type":["object",{"path":"string"}]},"defaults":null,
    "outputs":{"value":{"plain":"plainvalue","pw":"` + cliRemote + `"},"type":["object",{"plain":"string","pw":"string"}]},"workspace":null},
    "sensitive_attributes":[]}]}]}`

// maskedStateStandIn serves the state reads of writ serve from the mask's output
// of cliRawState, as writ serve answers them.
func maskedStateStandIn(t *testing.T) *httptest.Server {
	t.Helper()
	st, err := mask.New([]string{cliKnown}).State([]byte(cliRawState))
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var doc any
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/v1/state/resources" && q.Has("address"):
			d := server.StateResourceDoc{Format: server.FormatStateResource, OK: true, Stack: "app", Env: "prod", Version: 3, Serial: 7, Address: q.Get("address"), Diagnostics: []server.Diagnostic{}}
			for _, o := range st.Resources {
				if o.Address == q.Get("address") {
					d.Objects = append(d.Objects, o)
				}
			}
			doc = d
		case r.URL.Path == "/v1/state/resources":
			d := server.StateResourcesDoc{Format: server.FormatStateResources, OK: true, Stack: "app", Env: "prod", Version: 3, Serial: 7, Diagnostics: []server.Diagnostic{}}
			for _, o := range st.Resources {
				d.Resources = append(d.Resources, server.StateResourceRow{Address: o.Address, Mode: o.Mode, Type: o.Type, Name: o.Name, Provider: o.Provider})
			}
			doc = d
		case r.URL.Path == "/v1/state/outputs":
			d := server.StateOutputsDoc{Format: server.FormatStateOutputs, OK: true, Stack: "app", Env: "prod", Version: 3, Serial: 7, Outputs: st.Outputs, Diagnostics: []server.Diagnostic{}}
			if q.Has("name") {
				d.Outputs = map[string]mask.StateOutput{q.Get("name"): st.Outputs[q.Get("name")]}
			}
			doc = d
		default:
			http.NotFound(w, r)
			return
		}
		if q.Get("env") != "prod" || q.Get("stack") != "app" {
			t.Errorf("%s asks for %s@%s", r.URL.Path, q.Get("stack"), q.Get("env"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
	}))
}

// writ state list, writ state show, and writ output print only what writ
// serve's masked state holds, as text and as JSON: a value the state marks
// sensitive and a sensitive output print as (sensitive value), and a
// secret the mask knows is swept from values and addresses. A data source
// is listed, and nothing it read prints.
func TestStateReadsPrintMasked(t *testing.T) {
	s := maskedStateStandIn(t)
	defer s.Close()
	addr := `random_password.db["(sensitive)"]`
	for _, c := range []struct {
		name string
		run  func(a *App, asJSON bool) error
		want []string
	}{
		{"state list", func(a *App, j bool) error {
			return a.StateList(context.Background(), StateReadOptions{JSON: j, Stack: "app"})
		}, []string{addr + "\n", "data.terraform_remote_state.b\n"}},
		{"state show", func(a *App, j bool) error {
			return a.StateShow(context.Background(), StateReadOptions{JSON: j, Stack: "app", Address: addr})
		}, []string{"# " + addr + ":\n", `resource "random_password" "db" {` + "\n", "    result  = (sensitive value)\n", `        "a" = (sensitive value)` + "\n"}},
		{"output", func(a *App, j bool) error {
			return a.Output(context.Background(), StateReadOptions{JSON: j, Stack: "app"})
		},
			[]string{"pet = \"keen-mole\"\n", "pw = (sensitive value)\n", "seen = \"x-(sensitive)\"\n"}},
		{"output NAME", func(a *App, j bool) error {
			return a.Output(context.Background(), StateReadOptions{JSON: j, Stack: "app", Name: "pw"})
		},
			[]string{"(sensitive value)\n"}},
	} {
		for _, asJSON := range []bool{false, true} {
			var out bytes.Buffer
			a := standInApp(t, s.URL, &out)
			a.opts.Env = "prod"
			if err := c.run(a, asJSON); err != nil {
				t.Fatalf("%s (json %v): %v", c.name, asJSON, err)
			}
			for _, canary := range []string{cliMarked, cliOutput, cliKnown, cliRemote} {
				if strings.Contains(out.String(), canary) {
					t.Errorf("%s (json %v) prints %s:\n%s", c.name, asJSON, canary, out.String())
				}
			}
			if asJSON {
				if !json.Valid(out.Bytes()) {
					t.Errorf("%s --json printed no JSON document:\n%s", c.name, out.String())
				}
				continue
			}
			for _, w := range c.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("%s prints no %q:\n%s", c.name, w, out.String())
				}
			}
		}
	}
}

// writ state list prints each address on one line, a newline in it
// escaped as each other control character is, so an address cannot print
// as two.
func TestStateListEscapes(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(server.StateResourcesDoc{Format: server.FormatStateResources, OK: true, Stack: "app", Env: "prod", Version: 3, Serial: 7,
			Resources: []server.StateResourceRow{{Address: "module.m\x1b[2J\nfake.n", Mode: "managed", Type: "null_resource", Name: "n"}}, Diagnostics: []server.Diagnostic{}})
	}))
	defer s.Close()
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	if err := a.StateList(context.Background(), StateReadOptions{Stack: "app"}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), `module.m\u001b[2J\u000afake.n`+"\n"; got != want {
		t.Errorf("writ state list prints %q, want %q", got, want)
	}
}
