package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// maskedStateFile masks testdata/statereads/NAME as writ serve does, and
// reads the masked state back as a page or the CLI reads it.
func maskedStateFile(t *testing.T, name string) *mask.State {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "statereads", name))
	if err != nil {
		t.Fatal(err)
	}
	st, err := mask.New(nil).State(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var back mask.State
	if err := dec.Decode(&back); err != nil {
		t.Fatal(err)
	}
	return &back
}

// testdata/statereads holds what tofu 1.13.11 wrote for one stack of
// random, local, and tls resources, a data source, a module, and a
// tainted instance: the state, `tofu state list`, and `tofu state show` of
// each address in turn. The state's tls_private_key is a throwaway key
// made for this test, and guards nothing. The masked state lists the same
// addresses, and TofuStateShow writes what tofu wrote, but the
// write-only attributes, which tofu knows from the provider's schema and
// the state holds as null, and a data source's attributes, which writ
// serve never shows.
func TestTofuStateShow(t *testing.T) {
	t.Parallel()
	st := maskedStateFile(t, "state.json")
	list, err := os.ReadFile(filepath.Join("testdata", "statereads", "list.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var addrs []string
	var got strings.Builder
	for _, o := range st.Resources {
		addrs = append(addrs, o.Address)
		if o.Mode == "data" {
			if len(o.Values) != 0 {
				t.Errorf("the data source %s keeps attributes: %v", o.Address, o.Values)
			}
			continue
		}
		got.WriteString(server.DiffText(server.TofuStateShow(o)))
	}
	if g, w := strings.Join(addrs, "\n")+"\n", string(list); g != w {
		t.Errorf("the addresses:\n%s\nwant:\n%s", g, w)
	}
	show, err := os.ReadFile(filepath.Join("testdata", "statereads", "show.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	data := false
	for line := range strings.Lines(string(show)) {
		if strings.HasPrefix(line, "# ") {
			data = strings.HasPrefix(line, "# data.") || strings.Contains(line, ".data.")
		}
		if !data && !strings.HasSuffix(line, "= (write-only attribute)\n") {
			want.WriteString(line)
		}
	}
	if got.String() != want.String() {
		t.Errorf("tofu state show:\n%s\nwant:\n%s", got.String(), want.String())
	}
}

// testdata/statereads/dynamic.tf is terraform_data of each kind of value
// of a dynamic type, which the state keeps as {"value", "type"}; the state
// and the text are what tofu 1.13.9 wrote for it, `tofu state show` of
// each address in turn. TofuStateShow writes the value alone, as tofu
// does: an object's and a map's keys bare when they are identifiers, a
// list of objects as a list, a set and a tuple as lists. It differs where
// the mask hides more than tofu does: the unmarked copy of a marked
// password in output, and the copy of a value marked whole, whose key the
// mask learns. The values "object" and "string" show, as the mask learns
// no word of a type.
func TestTofuStateShowDynamic(t *testing.T) {
	t.Parallel()
	var got strings.Builder
	for i, o := range maskedStateFile(t, "dynamic.tfstate").Resources {
		if i > 0 {
			got.WriteString("\n")
		}
		got.WriteString(server.DiffText(server.TofuStateShow(o)))
	}
	got.WriteString("\n")
	show, err := os.ReadFile(filepath.Join("testdata", "statereads", "dynamic-show.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`password = "dyn-secret-pw-7f3a"`, `password = (sensitive value)`,
		`zq = "dyn-secret-whole-2c9e"`, `"(sensitive)" = (sensitive value)`,
	).Replace(string(show))
	if got.String() != want {
		t.Errorf("tofu state show:\n%s\nwant:\n%s", got.String(), want)
	}
	for _, word := range []string{`kind   = "object"`, `str    = "string"`, `type   = "t"`, `value  = "v"`} {
		if !strings.Contains(got.String(), word) {
			t.Errorf("tofu state show lacks %s", word)
		}
	}
}

// Canaries of rawStateLeaks: one under each kind of path that
// sensitive_attributes holds, one in a sensitive output, and one under a
// secret's name.
const (
	readTop    = "read-top-attr-0c7e5a"
	readBlock  = "read-nested-block-91d2f0"
	readList   = "read-list-elem-6b3a8e"
	readMap    = "read-map-value-27fd14"
	readOutput = "read-output-d41c09"
	readNested = "read-nested-output-5e8b72"
	// readUnmarked is under a secret's name, which no mark covers and the
	// mask does not know: it shows.
	readUnmarked = "read-unmarked-attr-ae0193"
)

// rawStateLeaks is a state an apply writes to the http backend. It also
// holds, where nothing marks them, the plan's sensitive variable, which
// only the version's secret set names, and a provider_env value, which
// writ serve gives each run, in an attribute, a map key, an output, and
// the keys of addresses.
const rawStateLeaks = `{"version":4,"terraform_version":"1.13.11","serial":2,"lineage":"lineage-1",
 "outputs":{
  "pet":{"value":"keen-mole","type":"string"},
  "leak":{"value":"` + tofuEnvSecret + `","type":"string"},
  "pw":{"value":"` + readOutput + `","type":"string","sensitive":true},
  "conn":{"value":{"hosts":["db"],"auth":{"pw":"` + readNested + `"}},"type":["object",{"auth":["object",{"pw":"string"}],"hosts":["list","string"]}],"sensitive":true}
 },
 "resources":[
  {"mode":"managed","type":"aws_db_instance","name":"orders","provider":"provider[\"registry.opentofu.org/hashicorp/aws\"]","instances":[
   {"schema_version":0,"private":"cHJpdmF0ZQ==",
    "attributes":{"id":"orders-db","password":"` + readTop + `","admin_password":"` + readUnmarked + `","description":"for ` + tofuCanary + `",
     "ingress":[{"cidr":"10.0.0.0/8","note":"` + readBlock + `"}],"replicas":["a1","` + readList + `"],
     "tags":{"Name":"orders","Owner":"` + readMap + `","` + tofuEnvSecret + `":"k"}},
    "sensitive_attributes":[
     [{"type":"get_attr","value":"password"}],
     [{"type":"get_attr","value":"ingress"},{"type":"index","value":{"value":0,"type":"number"}},{"type":"get_attr","value":"note"}],
     [{"type":"get_attr","value":"replicas"},{"type":"index","value":{"value":1,"type":"number"}}],
     [{"type":"get_attr","value":"tags"},{"type":"index","value":{"value":"Owner","type":"string"}}]
    ]}]},
  {"mode":"managed","type":"random_pet","name":"p","provider":"provider[\"registry.opentofu.org/hashicorp/random\"]","instances":[
   {"index_key":"` + tofuCanary + `","schema_version":0,"attributes":{"id":"keen-mole","length":2},"sensitive_attributes":[]},
   {"index_key":"plain","schema_version":0,"attributes":{"id":"` + tofuEnvSecret + `-pet","length":2},"sensitive_attributes":[]}
  ]}
 ]}`

var readCanaries = []string{readTop, readBlock, readList, readMap, readOutput, readNested, tofuCanary, tofuEnvSecret, "cHJpdmF0ZQ=="}

// applyState makes the next apply of runner write state as the newest
// state version, as tofu does through the http backend.
func applyState(runner *fakeTofu, state string) {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	runner.apply = func(ctx context.Context, c stateCall) ([]byte, error) {
		for _, step := range []struct{ method, path, body string }{
			{"LOCK", "/lock", `{"ID":"lock-2","Operation":"OperationTypeApply"}`},
			{"POST", "?ID=lock-2", state},
			{"UNLOCK", "/lock", `{"ID":"lock-2"}`},
		} {
			if status := runner.call(c, step.method, step.path, step.body); status != http.StatusOK {
				return nil, fmt.Errorf("%s of the state: %d", step.method, status)
			}
		}
		return nil, nil
	}
}

// The state reads answer only from the masked state: no canary reaches a
// list, a show of any address, the outputs, or the text TofuStateShow and
// TofuOutputs write of them, and each hidden value reads (sensitive
// value) there. A read needs a read grant on the stack@env and a state
// on the http backend with a secret set. A CI job's token reads the list
// and the outputs, and a person reads an address's attributes too.
func TestStateReads(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := driftFixture(t, runner)
	applyState(runner, rawStateLeaks)
	applyDriftApp(t, f)
	reader, person := f.token(nil), f.reviewer()

	leaks := func(what string, body []byte) {
		t.Helper()
		for _, c := range readCanaries {
			if strings.Contains(string(body), c) {
				t.Errorf("%s holds %s:\n%s", what, c, body)
			}
		}
	}

	r := f.do("GET", "/v1/state/resources?env=prod&stack=app", reader, nil)
	leaks("the list", r.body)
	var list server.StateResourcesDoc
	if r.status != http.StatusOK || json.Unmarshal(r.body, &list) != nil || list.Format != server.FormatStateResources || list.Version != 2 || list.Serial != 2 {
		t.Fatalf("GET /v1/state/resources: %d %s", r.status, r.body)
	}
	var addrs []string
	for _, row := range list.Resources {
		addrs = append(addrs, row.Address)
	}
	if want := []string{"aws_db_instance.orders", `random_pet.p["(sensitive)"]`, `random_pet.p["plain"]`}; !slices.Equal(addrs, want) {
		t.Fatalf("the addresses %q, want %q", addrs, want)
	}

	var text strings.Builder
	for _, a := range addrs {
		r := f.do("GET", "/v1/state/resources?"+url.Values{"env": {"prod"}, "stack": {"app"}, "address": {a}}.Encode(), person, nil)
		leaks("the show of "+a, r.body)
		var doc server.StateResourceDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || doc.Format != server.FormatStateResource || len(doc.Objects) != 1 {
			t.Fatalf("GET /v1/state/resources?address=%s: %d %s", a, r.status, r.body)
		}
		text.WriteString(server.DiffText(server.TofuStateShow(doc.Objects[0])))
	}
	r = f.do("GET", "/v1/state/outputs?env=prod&stack=app", reader, nil)
	leaks("the outputs", r.body)
	var outs server.StateOutputsDoc
	if r.status != http.StatusOK || json.Unmarshal(r.body, &outs) != nil || outs.Format != server.FormatStateOutputs || len(outs.Outputs) != 4 {
		t.Fatalf("GET /v1/state/outputs: %d %s", r.status, r.body)
	}
	text.WriteString(server.DiffText(server.TofuOutputs(outs.Outputs)))
	leaks("the text", []byte(text.String()))
	for _, want := range []string{
		"    password       = (sensitive value)\n",
		`    admin_password = "` + readUnmarked + `"` + "\n",
		`    description    = "for (sensitive)"` + "\n",
		"        note = (sensitive value)\n",
		"        \"Owner\"       = (sensitive value)\n",
		"conn = (sensitive value)\n",
		"pw = (sensitive value)\n",
		"pet = \"keen-mole\"\n",
	} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("the text lacks %q:\n%s", want, text.String())
		}
	}

	for _, c := range []struct {
		name, query, tok string
		status           int
		want             string
	}{
		{"a reader of web alone", "/v1/state/resources?env=prod&stack=app", f.token(map[string]any{"project_id": "4343"}), http.StatusForbidden, "may not read app@prod"},
		{"a principal in no team", "/v1/state/outputs?env=prod&stack=app", f.token(map[string]any{"project_id": "9999"}), http.StatusForbidden, "may not read app@prod"},
		{"a stack with no state version", "/v1/state/resources?env=prod&stack=web", reader, http.StatusNotFound, "keeps no state version of web@prod"},
		{"an address the state lacks", "/v1/state/resources?env=prod&stack=app&address=random_pet.q", person, http.StatusNotFound, "has no resource instance at the address asked for"},
		{"the address of a secret key", "/v1/state/resources?" + url.Values{"env": {"prod"}, "stack": {"app"}, "address": {`random_pet.p["` + tofuCanary + `"]`}}.Encode(), person, http.StatusNotFound, "has no resource instance"},
		{"an address for a CI job", "/v1/state/resources?env=prod&stack=app&address=aws_db_instance.orders", reader, http.StatusForbidden, "only a person signed in can read the attributes of a resource"},
		{"an output the state lacks", "/v1/state/outputs?env=prod&stack=app&name=nope", reader, http.StatusNotFound, "has no output nope"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := f.do("GET", c.query, c.tok, nil)
			if r.status != c.status || !strings.Contains(string(r.body), c.want) {
				t.Fatalf("got %d %s, want %d %q", r.status, r.body, c.status, c.want)
			}
		})
	}

	// A state version with no secret set, as one written before writ
	// serve kept them, is read by nobody.
	if _, err := controltest.Raw(t, f.loc).ExecContext(context.Background(), "UPDATE tfstate_versions SET index_secrets = NULL"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/state/resources?env=prod&stack=app", "/v1/state/outputs?env=prod&stack=app"} {
		r := f.do("GET", path, reader, nil)
		leaks(path+" of a version with no secret set", r.body)
		if r.status != http.StatusConflict || !strings.Contains(string(r.body), "state version 2 of app@prod has no secret set") {
			t.Errorf("GET %s of a version with no secret set: %d %s", path, r.status, r.body)
		}
	}
}

// testdata/statereads/remote-state.json is what tofu 1.13.11 wrote for a
// stack that reads another stack's state through terraform_remote_state:
// the other stack's outputs, its sensitive one among them, in plain text,
// with no sensitive_attributes, and terraform_data.y, whose input copies
// the sensitive one. The list names the data source, and a show of it is
// refused, so no read shows what it read. A copy outside it is a value
// OpenTofu does not mark, which shows, as in y and in the output db that
// the test adds.
func TestStateReadsDataSources(t *testing.T) {
	t.Parallel()
	const remote = "REMOTESECRET42xyz"
	raw, err := os.ReadFile(filepath.Join("testdata", "statereads", "remote-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeTofu{}
	f := driftFixture(t, runner)
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	// The lineage of the state the fixture's first apply wrote.
	state["lineage"] = "lineage-1"
	state["outputs"] = map[string]any{"db": map[string]any{"value": remote, "type": "string"}}
	raw, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	applyState(runner, string(raw))
	applyDriftApp(t, f)
	person := f.reviewer()
	for _, c := range []struct {
		path, tok string
		status    int
		want      string
		copies    bool
	}{
		{"/v1/state/resources?env=prod&stack=app", f.token(nil), http.StatusOK, `"address":"data.terraform_remote_state.b"`, false},
		{"/v1/state/resources?env=prod&stack=app&address=data.terraform_remote_state.b", person, http.StatusBadRequest, "writ serve shows no value of a data source", false},
		{"/v1/state/resources?env=prod&stack=app&address=terraform_data.x", person, http.StatusOK, `"input":{"type":"string","value":"hello"}`, false},
		{"/v1/state/resources?env=prod&stack=app&address=terraform_data.y", person, http.StatusOK, `"input":{"type":"string","value":"` + remote + `"}`, true},
		{"/v1/state/outputs?env=prod&stack=app", person, http.StatusOK, `"db":{"sensitive":false,"type":"string","value":"` + remote + `"}`, true},
	} {
		r := f.do("GET", c.path, c.tok, nil)
		if r.status != c.status || !strings.Contains(string(r.body), c.want) {
			t.Errorf("GET %s: %d %s, want %d %q", c.path, r.status, r.body, c.status, c.want)
		}
		leaks := []string{"plainvalue", "../b/terraform.tfstate"}
		if !c.copies {
			leaks = append(leaks, remote)
		}
		for _, leak := range leaks {
			if strings.Contains(string(r.body), leak) {
				t.Errorf("GET %s holds %s:\n%s", c.path, leak, r.body)
			}
		}
	}
}

// At most StateReadSlots reads mask a state at once: past a short wait, a
// read is answered 503 with Retry-After. A masked state is kept for the
// next read of the same version, and a new version is masked again. A
// read the cache answers is audited as one that masks.
func TestStateReadsBoundAndCache(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := driftFixture(t, runner)
	applyState(runner, rawStateLeaks)
	applyDriftApp(t, f)
	person := f.reviewer()
	list := "/v1/state/resources?env=prod&stack=app"

	release := f.srv.HoldStateReads(server.StateReadSlots, 20*time.Millisecond)
	r := f.do("GET", list, person, nil)
	release()
	if r.status != http.StatusServiceUnavailable || r.header.Get("Retry-After") != "1" || !strings.Contains(string(r.body), "writ serve is reading other states") {
		t.Fatalf("a read with every slot taken: %d %v %s", r.status, r.header, r.body)
	}
	for _, path := range []string{list, list, "/v1/state/outputs?env=prod&stack=app", list + "&address=aws_db_instance.orders"} {
		if r := f.do("GET", path, person, nil); r.status != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, r.status, r.body)
		}
	}
	if masked, kept := f.srv.StatesMasked(); masked != 1 || kept != 1 {
		t.Errorf("after four reads of one version, %d states masked and %d kept, want 1 and 1", masked, kept)
	}
	// Each read, from the cache too, writes one read row with the
	// stack@env, and a show the masked address it matched, and no value.
	for _, c := range []struct {
		path  string
		addrs []string
	}{
		{list, nil},
		{"/v1/state/outputs?env=prod&stack=app", nil},
		{list + "&address=aws_db_instance.orders", []string{"aws_db_instance.orders"}},
		{list + "&address=" + url.QueryEscape(`random_pet.p["`+tofuCanary+`"]`), nil},
	} {
		r := f.do("GET", c.path, person, nil)
		rows := f.audit(controltest.AuditFilter{Request: r.header.Get("X-Request-Id")})
		if len(rows) != 1 {
			t.Fatalf("GET %s wrote %d audit rows: %+v", c.path, len(rows), rows)
		}
		e := rows[0]
		if e.Op != "read" || e.Env != "prod" || !slices.Equal(e.Stacks, []string{"app"}) || !slices.Equal(e.Addrs, c.addrs) || e.Status != r.status {
			t.Errorf("the audit row of GET %s: %+v", c.path, e)
		}
		b, _ := json.Marshal(e)
		for _, leak := range readCanaries {
			if strings.Contains(string(b), leak) {
				t.Errorf("the audit row of GET %s holds %s: %s", c.path, leak, b)
			}
		}
	}
	if masked, _ := f.srv.StatesMasked(); masked != 1 {
		t.Errorf("the audited reads masked %d states, want 1 from the cache", masked)
	}
	// Each slot is given back: as many reads at once as there are slots
	// still mask, once the cache misses.
	applyState(runner, strings.Replace(rawStateLeaks, `"serial":2`, `"serial":3`, 1))
	applyDriftApp(t, f)
	if r := f.do("GET", list, person, nil); r.status != http.StatusOK || !strings.Contains(string(r.body), `"version":3`) {
		t.Fatalf("GET %s of a new version: %d %s", list, r.status, r.body)
	}
	if masked, kept := f.srv.StatesMasked(); masked != 2 || kept != 2 {
		t.Errorf("after a read of a new version, %d states masked and %d kept, want 2 and 2", masked, kept)
	}
}
