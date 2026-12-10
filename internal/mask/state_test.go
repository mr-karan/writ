package mask

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// The canaries of stateLeaks, each a secret that no part of the masked
// state may hold.
const (
	stTop      = "st-top-attr-1f0e9d"
	stBlock    = "st-nested-block-6a2c71"
	stList     = "st-list-elem-93be04"
	stMapValue = "st-map-value-5d7a13"
	// stMapKey is the key of a map element under a mark, which OpenTofu
	// and a masked plan show, and so the masked state shows too.
	stMapKey   = "st-map-key-c08e62"
	stWholeMap = "st-whole-map-2b94af"
	stOutput   = "st-output-e71d50"
	stNestedO  = "st-nested-output-48c3b9"
	// stUnmarked and stUnmarkedOut are under a secret's name, which no
	// mark covers and the mask does not know: they show.
	stUnmarked    = "st-unmarked-attr-d6f201"
	stUnmarkedOut = "st-unmarked-output-7e31aa"
	stPrivate     = "st-private-0b5f8c"
	stMisfit      = "st-misfit-path-39d2e7"
	// stEnv is a secret the mask was made with, as writ serve's
	// provider_env or the state version's secret set gives it, which
	// nothing in the state marks.
	stEnv = "st-env-secret-a4c91e"
)

var stCanaries = []string{stTop, stBlock, stList, stMapValue, stWholeMap, stOutput, stNestedO, stPrivate, stMisfit, stEnv}

// stateLeaks is a version 4 state with a canary under each kind of path
// sensitive_attributes holds, in each kind of sensitive output, under a
// secret's name, in an object's private data, and, unmarked, a secret the
// mask knows and a value the state marks elsewhere, in attributes, in
// map keys, and in the keys of addresses.
var stateLeaks = `{"version":4,"terraform_version":"1.13.11","serial":3,"lineage":"L",
 "outputs":{
  "plain":{"value":"plain-` + stEnv + `","type":"string"},
  "pw":{"value":"` + stOutput + `","type":"string","sensitive":true},
  "obj":{"value":{"inner":{"deep":["` + stNestedO + `"]},"n":1},"type":["object",{"inner":["object",{"deep":["list","string"]}],"n":"number"}],"sensitive":true},
  "db_password":{"value":"` + stUnmarkedOut + `","type":"string"},
  "nothing":{"value":null,"type":"string","sensitive":true}
 },
 "resources":[
  {"mode":"managed","type":"aws_db_instance","name":"main","provider":"provider[\"registry.opentofu.org/hashicorp/aws\"]","instances":[
   {"schema_version":0,"private":"` + base64.StdEncoding.EncodeToString([]byte(stPrivate)) + `",
    "attributes":{"id":"db-1","password":"` + stTop + `","master_password":"` + stUnmarked + `","note":"copy of ` + stTop + ` here",
     "ingress":[{"cidr":"10.0.0.0/8","note":"` + stBlock + `"},{"cidr":"10.1.0.0/16","note":"open"}],
     "list":["first","` + stList + `"],
     "tags":{"Name":"db","Owner":"` + stMapValue + `"},
     "labels":{"` + stMapKey + `":"x"},
     "whole":{"a":"` + stWholeMap + `"},
     "misfit":["` + stMisfit + `"]},
    "sensitive_attributes":[
     [{"type":"get_attr","value":"password"}],
     [{"type":"get_attr","value":"ingress"},{"type":"index","value":{"value":0,"type":"number"}},{"type":"get_attr","value":"note"}],
     [{"type":"get_attr","value":"list"},{"type":"index","value":{"value":1,"type":"number"}}],
     [{"type":"get_attr","value":"tags"},{"type":"index","value":{"value":"Owner","type":"string"}}],
     [{"type":"get_attr","value":"labels"},{"type":"index","value":{"value":"` + stMapKey + `","type":"string"}}],
     [{"type":"get_attr","value":"whole"}],
     [{"type":"get_attr","value":"misfit"},{"type":"get_attr","value":"x"}],
     [{"type":"get_attr","value":"absent"}]
    ]}]},
  {"module":"module.net[\"` + stEnv + `\"]","mode":"managed","type":"random_pet","name":"p","provider":"provider[\"registry.opentofu.org/hashicorp/random\"]","instances":[
   {"index_key":"` + stEnv + `","schema_version":0,"attributes":{"id":"pet-` + stEnv + `","prefix":"x"},"sensitive_attributes":[]},
   {"index_key":"` + stTop + `","schema_version":0,"attributes":{"id":"other","prefix":"y"},"sensitive_attributes":[]},
   {"index_key":"plain","status":"tainted","schema_version":0,"attributes":{"id":"tainted-one"},"sensitive_attributes":[]},
   {"index_key":"plain","deposed":"0a1b2c3d","schema_version":0,"attributes":{"id":"old-one"},"sensitive_attributes":[]}
  ]},
  {"mode":"data","type":"local_file","name":"f","provider":"provider[\"registry.opentofu.org/hashicorp/local\"]","instances":[
   {"index_key":0,"schema_version":0,"attributes":{"content":"` + stEnv + `"},"sensitive_attributes":[]}
  ]}
 ],
 "check_results":null}`

func maskStateLeaks(t *testing.T) *State {
	t.Helper()
	st, err := New([]string{stEnv}).State([]byte(stateLeaks))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// No canary survives the mask, in any part of the masked state.
func TestStateLeaks(t *testing.T) {
	b, err := json.Marshal(maskStateLeaks(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range stCanaries {
		if strings.Contains(string(b), c) {
			t.Errorf("the masked state holds %s:\n%s", c, b)
		}
	}
	if strings.Contains(string(b), "private") || strings.Contains(string(b), base64.StdEncoding.EncodeToString([]byte(stPrivate))) {
		t.Errorf("the masked state holds an object's private data:\n%s", b)
	}
}

// Each path hides exactly what it reaches, and the rest of the value
// stays as it was. A path that does not fit its value hides the part it
// reaches whole, and one to a key the value lacks hides nothing.
func TestStateMarks(t *testing.T) {
	st := maskStateLeaks(t)
	db := st.Resources[0]
	if db.Address != "aws_db_instance.main" || db.Mode != "managed" || db.Provider != `provider["registry.opentofu.org/hashicorp/aws"]` {
		t.Fatalf("the first object: %+v", db)
	}
	want := map[string]any{
		"id": "db-1", "password": Sensitive, "master_password": stUnmarked, "note": "copy of " + Sensitive + " here",
		"ingress": []any{map[string]any{"cidr": "10.0.0.0/8", "note": Sensitive}, map[string]any{"cidr": "10.1.0.0/16", "note": "open"}},
		"list":    []any{"first", Sensitive},
		"tags":    map[string]any{"Name": "db", "Owner": Sensitive},
		"labels":  map[string]any{stMapKey: Sensitive},
		"whole":   Sensitive,
		"misfit":  Sensitive,
	}
	got, _ := json.Marshal(db.Values)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Errorf("the values:\n%s\nwant:\n%s", got, exp)
	}
}

// An address keeps its names and loses each key that is a secret, as a
// plan's addresses do; a tainted object and a deposed one keep their
// address and say what they are.
func TestStateAddresses(t *testing.T) {
	st := maskStateLeaks(t)
	var got []string
	for _, o := range st.Resources {
		a := o.Address
		if o.Tainted {
			a += " tainted"
		}
		if o.Deposed != "" {
			a += " deposed " + o.Deposed
		}
		got = append(got, a)
	}
	want := []string{
		"aws_db_instance.main",
		`module.net["(sensitive)"].random_pet.p["(sensitive)"]`,
		`module.net["(sensitive)"].random_pet.p["(sensitive)"]`,
		`module.net["(sensitive)"].random_pet.p["plain"] tainted`,
		`module.net["(sensitive)"].random_pet.p["plain"] deposed 0a1b2c3d`,
		"data.local_file.f[0]",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the addresses:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A sensitive output is hidden whole, null or not, and only the kind of
// its type shows; any other keeps its value and type, swept, its name
// whatever it is.
func TestStateOutputs(t *testing.T) {
	st := maskStateLeaks(t)
	for name, want := range map[string]StateOutput{
		"plain":       {Type: "string", Value: "plain-" + Sensitive},
		"pw":          {Sensitive: true, Type: "string", Value: Sensitive},
		"obj":         {Sensitive: true, Type: "object", Value: Sensitive},
		"db_password": {Type: "string", Value: stUnmarkedOut},
		"nothing":     {Sensitive: true, Type: "string", Value: Sensitive},
	} {
		if o, ok := st.Outputs[name]; !ok || o != want {
			t.Errorf("output %s: %+v, want %+v", name, o, want)
		}
	}
}

// A data source keeps no attribute: OpenTofu marks nothing of what one
// read, such as the outputs of another stack's state, sensitive ones
// included. Its address stays, and a value it marks is still learned, so
// its copy in a resource is swept.
func TestStateDataSources(t *testing.T) {
	const remote, marked = "remote-sensitive-output-71c3", "data-marked-value-0d9e44"
	raw := `{"version":4,"serial":2,"lineage":"L","outputs":{},"resources":[
  {"mode":"data","type":"terraform_remote_state","name":"b","provider":"provider[\"terraform.io/builtin/terraform\"]","instances":[
   {"schema_version":0,"attributes":{"backend":"local","config":{"value":{"path":"../b/terraform.tfstate"},"type":["object",{"path":"string"}]},"defaults":null,
     "outputs":{"value":{"plain":"plainvalue","pw":"` + remote + `"},"type":["object",{"plain":"string","pw":"string"}]},"workspace":null},
    "sensitive_attributes":[]}]},
  {"mode":"data","type":"aws_secretsmanager_secret_version","name":"s","provider":"provider[\"registry.opentofu.org/hashicorp/aws\"]","instances":[
   {"schema_version":0,"attributes":{"id":"arn","secret_string":"` + marked + `"},"sensitive_attributes":[[{"type":"get_attr","value":"secret_string"}]]}]},
  {"mode":"managed","type":"terraform_data","name":"copy","provider":"provider[\"terraform.io/builtin/terraform\"]","instances":[
   {"schema_version":0,"attributes":{"id":"x","input":{"value":"` + marked + `","type":"string"}},"sensitive_attributes":[]}]}]}`
	st, err := New(nil).State([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(st)
	for _, c := range []string{remote, marked, "plainvalue", "../b/terraform.tfstate"} {
		if strings.Contains(string(b), c) {
			t.Errorf("the masked state holds %s:\n%s", c, b)
		}
	}
	if len(st.Resources) != 3 || st.Resources[0].Address != "data.terraform_remote_state.b" || len(st.Resources[0].Values) != 0 || len(st.Resources[1].Values) != 0 {
		t.Errorf("the data sources: %+v", st.Resources)
	}
}

// A path that names an element of a set by its value hides the set
// whole, and the mask reads the rest of the state. It learns the set's
// values, but not the names of its blocks' attributes, which another
// resource keeps as they are.
func TestStateSetElement(t *testing.T) {
	raw := `{"version":4,"resources":[
  {"mode":"managed","type":"aws_security_group","name":"a","instances":[{"attributes":{"id":"kept",
    "ingress":[{"description":"` + stTop + `","from_port":443,"cidr_blocks":["10.9.0.0/16"]},{"description":"web","from_port":80,"cidr_blocks":[]}]},
   "sensitive_attributes":[[{"type":"get_attr","value":"ingress"},{"type":"index","value":{"value":{"description":"` + stTop + `","from_port":443,"cidr_blocks":["10.9.0.0/16"]},
     "type":["object",{"description":"string","from_port":"number","cidr_blocks":["list","string"]}]}}]]}]},
  {"mode":"managed","type":"aws_security_group","name":"b","instances":[{"attributes":{"id":"other",
    "ingress":[{"description":"ssh","from_port":22,"cidr_blocks":["10.9.0.0/16"]}]},"sensitive_attributes":[]}]}]}`
	st, err := New(nil).State([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if v := st.Resources[0].Values; v["ingress"] != Sensitive || v["id"] != "kept" {
		t.Errorf("the values: %+v", v)
	}
	b, _ := json.Marshal(st.Resources[1].Values)
	if want := `{"id":"other","ingress":[{"cidr_blocks":["(sensitive)"],"description":"ssh","from_port":22}]}`; string(b) != want {
		t.Errorf("the other resource: %s, want %s", b, want)
	}
}

// A state the mask cannot read is an error that quotes nothing of it.
func TestStateRefuses(t *testing.T) {
	for name, raw := range map[string]string{
		"not JSON":                     `{"version":4,"resources":[` + stTop,
		"version 3":                    `{"version":3,"resources":[]}`,
		"no version":                   `{"resources":[]}`,
		"flat attributes":              `{"version":4,"resources":[{"mode":"managed","type":"t","name":"n","instances":[{"attributes_flat":{"a":"` + stTop + `"}}]}]}`,
		"a step of a type":             `{"version":4,"resources":[{"mode":"managed","type":"t","name":"n","instances":[{"attributes":{"a":"` + stTop + `"},"sensitive_attributes":[[{"type":"` + stTop + `","value":"a"}]]}]}]}`,
		"a path not a list":            `{"version":4,"resources":[{"mode":"managed","type":"t","name":"n","instances":[{"attributes":{"a":"` + stTop + `"},"sensitive_attributes":["` + stTop + `"]}]}]}`,
		"a key not a string or number": `{"version":4,"resources":[{"mode":"managed","type":"t","name":"n","instances":[{"index_key":["` + stTop + `"],"attributes":{}}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			st, err := New(nil).State([]byte(raw))
			if err == nil {
				t.Fatalf("the mask read it: %+v", st)
			}
			if strings.Contains(err.Error(), stTop) {
				t.Errorf("the error quotes the state: %v", err)
			}
		})
	}
}

// A value of a dynamic type, such as terraform_data's input, sits in the
// state in a {"value", "type"} wrapper that a mark's path steps through
// without naming. The state is from a real tofu 1.13.9 apply of
// terraform_data with sensitive() nested in input: a path into the value
// hides only what it reaches, including a key named type or value, and the
// copy of the secret in output is swept.
func TestStateDynamic(t *testing.T) {
	st, err := New(nil).State(fixture(t, "dynamic-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "DYNSECRET") {
		t.Errorf("the masked state holds the secret:\n%s", b)
	}
	want := map[string]string{
		"terraform_data.lst":   `{"type":["tuple",["string","string"]],"value":["first","(sensitive)"]}`,
		"terraform_data.obj":   `{"type":["object",{"a":"string","b":"string"}],"value":{"a":"(sensitive)","b":"ok"}}`,
		"terraform_data.typ":   `{"type":["object",{"other":"string","type":"string"}],"value":{"other":"fine","type":"(sensitive)"}}`,
		"terraform_data.val":   `{"type":["object",{"type":"string","value":"string"}],"value":{"type":"plain","value":"(sensitive)"}}`,
		"terraform_data.whole": `"(sensitive)"`,
	}
	for _, o := range st.Resources {
		w, ok := want[o.Address]
		if !ok {
			continue
		}
		delete(want, o.Address)
		got, _ := json.Marshal(o.Values["input"])
		if string(got) != w {
			t.Errorf("%s input: %s, want %s", o.Address, got, w)
		}
		if out, _ := json.Marshal(o.Values["output"]); o.Address != "terraform_data.whole" && string(out) != w {
			t.Errorf("%s output: %s, want the copy swept as %s", o.Address, out, w)
		}
	}
	if len(want) != 0 {
		t.Errorf("the masked state lacks %v", want)
	}
}

// An object of a mode other than managed, such as one a later OpenTofu
// adds, shows no attribute, as a data source shows none.
func TestStateOtherModes(t *testing.T) {
	st, err := New(nil).State([]byte(`{"version":4,"serial":1,"lineage":"L","outputs":{},"resources":[
	 {"mode":"ephemeral","type":"t","name":"n","provider":"p","instances":[{"attributes":{"token":"shown-nowhere"},"sensitive_attributes":[]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Resources) != 1 || len(st.Resources[0].Values) != 0 {
		t.Errorf("the object of mode ephemeral: %+v", st.Resources)
	}
}
