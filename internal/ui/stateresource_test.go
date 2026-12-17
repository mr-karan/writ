package ui_test

import (
	"cmp"
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tfstate"
)

// sealState writes raw as state version v of stack@env, sealed with env's
// key as writ serve's http backend seals a state, with secrets as the
// secret set the mask of the apply that wrote it sealed with it.
func sealState(t *testing.T, cfg *server.Config, loc, env, stack string, v int64, raw string, secrets []string) {
	t.Helper()
	key, err := tfstate.OpenKey(cmp.Or(cfg.StateKeyPath(cfg.Envs[env]), server.DevKeyPath(cfg.Data, env)))
	if err != nil {
		t.Fatal(err)
	}
	ring := tfstate.NewKeyring(key)
	if _, err := controltest.Raw(t, loc).ExecContext(context.Background(), `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed, index_secrets)
		VALUES (?, ?, ?, ?, 'lineage-1', 'sha', 'old-run', ?, ?, ?)`, env, stack, v, v+3, time.Now().UnixMilli(),
		ring.SealState([]byte(raw), env, stack, v), ring.SealIndexSecrets(secrets, env, stack, v)); err != nil {
		t.Fatal(err)
	}
}

// uiRemote is another stack's sensitive output, which a
// terraform_remote_state data source read, and which nothing marks.
const uiRemote = "ui-remote-output-b71e09"

// keptState is a state of app that holds the resource of the index that
// driftCheck writes, with the stack's first canary where the state marks
// it sensitive and in a sensitive output, its second where nothing marks
// it, which the state version's secret set names, and uiRemote in a data
// source, as tofu writes one.
const keptState = `{"version":4,"serial":4,"lineage":"lineage-1",
 "outputs":{"pw":{"value":"` + canaryFirst + `","type":"string","sensitive":true}},
 "resources":[{"mode":"managed","type":"random_pet","name":"kept","provider":"provider[\"registry.opentofu.org/hashicorp/random\"]","instances":[
  {"schema_version":0,"attributes":{"id":"kept-pet","keepers":{"a":"` + canaryFirst + `","b":"plain"},"length":2,"prefix":"x-` + canarySecond + `"},
   "sensitive_attributes":[[{"type":"get_attr","value":"keepers"},{"type":"index","value":{"value":"a","type":"string"}}]]}]},
  {"mode":"data","type":"terraform_remote_state","name":"b","provider":"provider[\"terraform.io/builtin/terraform\"]","instances":[
   {"schema_version":0,"attributes":{"backend":"local","config":{"value":{"path":"../b/terraform.tfstate"},"type":["object",{"path":"string"}]},"defaults":null,
    "outputs":{"value":{"pw":"` + uiRemote + `"},"type":["object",{"pw":"string"}]},"workspace":null},"sensitive_attributes":[]}]}]}`

// Each resource of a stack on the http backend links the page of its
// attributes, which shows them as tofu state show prints them, from writ
// serve's masked state: no canary, and (sensitive value) where the state
// marks one. A data source has no such link, and its page shows none of
// what it read.
func TestStackResourcePage(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	x.driftCheck(second)
	sealState(t, x.cfg, x.cfg.Database, server.DevEnv, "app", 1, keptState, []string{canarySecond})
	stack, doc := x.page("/ui/stack?stack=app&env=dev")
	var hrefs []string
	each(byID(t, doc, "index-rows"), func(n *html.Node) {
		if v, ok := attr(n, "href"); ok && n.Data == "a" && strings.HasPrefix(v, "/ui/stack/resource?") {
			hrefs = append(hrefs, v)
		}
	})
	if len(hrefs) != 1 || hrefs[0] != "/ui/stack/resource?address=random_pet.kept&env=dev&stack=app" {
		t.Fatalf("the resources' links: %q", hrefs)
	}
	href := hrefs[0]
	status, _, data := visit(t, x.c, "GET", x.base+"/ui/stack/resource?address=data.terraform_remote_state.b&env=dev&stack=app", nil)
	if status != 400 || !strings.Contains(data, "shows no value of a data source") {
		t.Errorf("the page of a data source: %d %s", status, data)
	}
	for _, page := range []string{stack, data} {
		if strings.Contains(page, uiRemote) {
			t.Errorf("a page holds %s", uiRemote)
		}
	}
	body, page := x.page(href)
	got := words(page)
	for _, want := range []string{`resource "random_pet" "kept" {`, `"a" = (sensitive value)`, `"b" = "plain"`, `prefix = "x-(sensitive)"`, "state version 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("the page lacks %q: %s", want, got)
		}
	}
	_, _, js := visit(t, x.c, "GET", x.base+href+"&as=json", nil)
	if !strings.Contains(js, `"format":"writ.state-resource/v0"`) {
		t.Errorf("the page's main document: %s", js)
	}
	for _, c := range []string{canaryFirst, canarySecond, uiRemote} {
		if strings.Contains(body, c) || strings.Contains(js, c) {
			t.Errorf("the resource's page holds %s", c)
		}
	}
}
