package server_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// The canaries are the database passwords of testdata/rawdiff/plan.json,
// before and after. The first is also its sensitive variable's value, in
// user_data, and in a tag.
const (
	rawDiffCanary       = "rawdiff-canary-token-5c1e9a"
	rawDiffCanarySecond = "rawdiff-canary-second-8d2f4b"
)

// maskedRawDiffPlan masks testdata/rawdiff/NAME.json as a run does, and
// reads the masked document back as a page or the CLI reads it.
func maskedRawDiffPlan(t *testing.T, name string) *mask.Plan {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "rawdiff", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := mask.New(nil).Plan(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var back mask.Plan
	if err := dec.Decode(&back); err != nil {
		t.Fatal(err)
	}
	return &back
}

// The raw diff of each plan of testdata/rawdiff is the text beside it.
// plan creates, updates with nested blocks, replaces, and destroys, with
// secrets. lifecycle and reasons are what tofu 1.13.11 wrote for two saved
// plans of terraform_data, local, and random resources: `tofu show -json`
// and the changes of `tofu show`. lifecycle reads a data source, forgets,
// moves, and replaces a tainted resource and one by request; reasons
// deletes out of count and for_each, and replaces by
// replace_triggered_by.
func TestTofuDiff(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"plan", "lifecycle", "reasons"} {
		t.Run(name, func(t *testing.T) {
			got := server.DiffText(server.TofuDiff(maskedRawDiffPlan(t, name)))
			want, err := os.ReadFile(filepath.Join("testdata", "rawdiff", name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("the raw diff:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// The raw diff shows nothing the mask hid: a value under a sensitive mark
// reads (sensitive value), and a secret the mask learned reads (sensitive)
// inside the string that held it. A value OpenTofu doesn't mark shows,
// whatever its attribute is named.
func TestTofuDiffMasks(t *testing.T) {
	t.Parallel()
	got := server.DiffText(server.TofuDiff(maskedRawDiffPlan(t, "plan")))
	for _, secret := range []string{rawDiffCanary, rawDiffCanarySecond, "canary"} {
		if strings.Contains(got, secret) {
			t.Errorf("the raw diff holds %q:\n%s", secret, got)
		}
	}
	for _, want := range []string{
		`~ password          = (sensitive value)`,
		`+ "note" = "rotated with (sensitive)"`,
		"export DB_PASSWORD=(sensitive)",
		`~ auth_token      = "plain-looking-but-named-secret" -> "plain-looking-but-named-secret-2"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the raw diff lacks %q:\n%s", want, got)
		}
	}
}

// Each line of the raw diff has the kind of its symbol, so a page and a
// terminal color it.
func TestTofuDiffKinds(t *testing.T) {
	t.Parallel()
	kinds := map[string]string{}
	for _, l := range server.TofuDiff(maskedRawDiffPlan(t, "plan")) {
		kinds[strings.TrimSpace(l.Text)] = l.Kind
	}
	for text, want := range map[string]string{
		"# aws_s3_bucket.logs will be created":                        "head",
		`+ resource "aws_s3_bucket" "logs" {`:                         "create",
		`- resource "aws_s3_bucket" "old" {`:                          "delete",
		`-/+ resource "aws_db_instance" "main" {`:                     "replace",
		`~ instance_type   = "t3.small" -> "t3.medium"`:               "update",
		"# (3 unchanged blocks hidden)":                               "note",
		"Plan: 2 to add, 1 to change, 2 to destroy.":                  "head",
		`~ engine_version    = "15.4" -> "16.2" # forces replacement`: "update",
	} {
		if got, ok := kinds[text]; !ok || got != want {
			t.Errorf("%q: kind %q (found %v), want %q", text, got, ok, want)
		}
	}
}

// controlText reports the first character of text that a terminal could
// act on: each character but a printable one, a newline, and a tab.
func controlText(text string) (rune, bool) {
	for _, r := range text {
		if r != '\n' && r != '\t' && !unicode.IsGraphic(r) {
			return r, true
		}
	}
	return 0, false
}

// A string of a plan or a state that holds a control character, such as
// ESC or a right-to-left override, is written with it escaped, on one
// line or in a heredoc, and so is a key: a page or a terminal shows the
// text and acts on none of it.
func TestTofuDiffEscapesControl(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("testdata", "rawdiff", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), `"bucket": "app-logs"`, `"bucket": "app\u001b[31m-logs"`, 1)
	text = strings.Replace(text, `"team": "platform"`, `"team": "plat\nfo\u001b]0;x\u0007rm\u202e"`, 1)
	p, err := mask.New(nil).Plan([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	plan := server.DiffText(server.TofuDiff(p))
	show := server.DiffText(server.TofuStateShow(mask.StateObject{Address: "t.n", Mode: "managed", Type: "t", Name: "n",
		Values: map[string]any{"motd": "hi\n\u001b[2Jthere\u202e\n", "k\u001b": "v\u0000"}}))
	for what, got := range map[string]string{"the plan": plan, "the state": show} {
		if r, ok := controlText(got); ok {
			t.Errorf("%s holds %U:\n%s", what, r, got)
		}
		if !strings.Contains(got, `\x1b`) {
			t.Errorf("%s lacks the escaped ESC:\n%s", what, got)
		}
	}
	for _, want := range []string{`"app\x1b[31m-logs"`, `fo\x1b]0;x\arm\u202e`} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan lacks %s:\n%s", want, plan)
		}
	}
	for _, want := range []string{`        \x1b[2Jthere\u202e`, `"k\x1b" = "v\x00"`} {
		if !strings.Contains(show, want) {
			t.Errorf("the state lacks %s:\n%s", want, show)
		}
	}
}

// A change of type and a change between JSON and plain text draw no
// "# forces replacement", as tofu 1.13.9 drew neither in this plan of
// terraform_data, whose replace_paths holds both. The plan is what
// `tofu show -json` wrote; the lines are what `tofu plan` printed, but
// for the key k, which the raw diff quotes, as it has no schema to tell
// an object from a map.
func TestTofuDiffTypeChange(t *testing.T) {
	t.Parallel()
	got := server.DiffText(server.TofuDiff(maskedRawDiffPlan(t, "replace-shape")))
	for _, want := range []string{
		"      ~ triggers_replace = jsonencode(\n            {\n              - k = 1\n            }\n        ) -> \"plain\"\n    }\n",
		"      ~ triggers_replace = \"a\" -> {\n          + \"k\" = \"a\"\n        }\n    }\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the raw diff lacks %q:\n%s", want, got)
		}
	}
}

// Text after a JSON value is not JSON, a multiline string keeps its
// indentation and its blank lines, a change of only the newline at the
// end shows, and a number keeps the text a huge exponent gives it, rather
// than growing into a hundred million digits.
func TestTofuDiffEdges(t *testing.T) {
	t.Parallel()
	plan := `{"format_version":"1.2","resource_changes":[{"address":"t.n","mode":"managed","type":"t","name":"n",
	 "change":{"actions":["update"],
	  "before":{"tail":"x","text":"a\nb","big":1},
	  "after":{"tail":"{} }","text":"a\nb\n","big":1e100000000},
	  "after_unknown":{},"before_sensitive":{},"after_sensitive":{}}}]}`
	p, err := mask.New(nil).Plan([]byte(plan))
	if err != nil {
		t.Fatal(err)
	}
	got := server.DiffText(server.TofuDiff(p))
	for _, want := range []string{
		`~ tail = "x" -> "{} }"`,
		`~ text = "a\nb" -> "a\nb\n"`,
		`~ big  = 1 -> 1e100000000`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the diff lacks %q:\n%s", want, got)
		}
	}
	show := server.DiffText(server.TofuStateShow(mask.StateObject{Address: "t.n", Mode: "managed", Type: "t", Name: "n",
		Values: map[string]any{"script": "  indented\nsecond\n\n", "small": json.Number("1.5e3"), "tiny": json.Number("-2.5E-3")}}))
	for _, want := range []string{
		"script = <<-EOT\n          indented\n        second\n        \n    EOT\n",
		"small  = 1500\n",
		"tiny   = -0.0025\n",
	} {
		if !strings.Contains(show, want) {
			t.Errorf("the state lacks %q:\n%s", want, show)
		}
	}
}
