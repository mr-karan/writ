package cli

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// diffPlan is a remote plan that creates, updates, and destroys, with the
// text writ serve gives it: a heading, the list of its changes, and a
// warning.
func diffPlan(t *testing.T) server.RemotePlan {
	t.Helper()
	change := func(name string, actions []string, before, after any) mask.ResourceChange {
		return mask.ResourceChange{Address: "random_pet." + name, Mode: "managed", Type: "random_pet", Name: name,
			Change: mask.Change{Actions: actions, Before: before, After: after}}
	}
	doc := &mask.Plan{FormatVersion: "1.2", TerraformVersion: "1.13.9", ResourceChanges: []mask.ResourceChange{
		change("new", []string{"create"}, nil, map[string]any{"length": json.Number("2")}),
		change("grown", []string{"update"}, map[string]any{"id": "a-b", "length": json.Number("2")}, map[string]any{"id": "a-b", "length": json.Number("3")}),
		change("old", []string{"delete"}, map[string]any{"id": "c-d"}, nil),
	}}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return server.RemotePlan{Document: body, Text: "OpenTofu 1.13.9 plan of app@dev\n\n" + server.TofuSummary(doc) + "Warning: a provider is deprecated\n"}
}

// For a plan that keeps no text of OpenTofu's, writ plan and writ show
// print Writ's diff of the masked plan in place of the list of changes,
// under a line that says whose diff it is, in color on a terminal and
// plain in a pipe, with the heading before it and the warnings after it.
func TestPrintPlanTextDiff(t *testing.T) {
	p := diffPlan(t)
	var plain bytes.Buffer
	printPlanText(out{w: &plain}, p)
	want := `OpenTofu 1.13.9 plan of app@dev

Writ wrote this diff from the masked plan. This plan was made before Writ kept OpenTofu's text.

  # random_pet.new will be created
  + resource "random_pet" "new" {
      + length = 2
    }

  # random_pet.grown will be updated in-place
  ~ resource "random_pet" "grown" {
        id     = "a-b"
      ~ length = 2 -> 3
    }

  # random_pet.old will be destroyed
  - resource "random_pet" "old" {
      - id = "c-d" -> null
    }

Plan: 1 to add, 1 to change, 1 to destroy.
Warning: a provider is deprecated
`
	if plain.String() != want {
		t.Errorf("plain:\n%s\nwant:\n%s", plain.String(), want)
	}

	var color bytes.Buffer
	printPlanText(out{w: &color, color: true}, p)
	for _, line := range []string{
		"\x1b[32m  + resource \"random_pet\" \"new\" {\x1b[0m\n",
		"\x1b[33m      ~ length = 2 -> 3\x1b[0m\n",
		"\x1b[31m      - id = \"c-d\" -> null\x1b[0m\n",
		"\x1b[1m  # random_pet.old will be destroyed\x1b[0m\n",
		"        id     = \"a-b\"\n",
	} {
		if !strings.Contains(color.String(), line) {
			t.Errorf("in color, the diff lacks %q:\n%q", line, color.String())
		}
	}
	if got := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(color.String(), ""); got != want {
		t.Errorf("in color, the text differs from plain:\n%s", got)
	}
}

// A plan that keeps OpenTofu's text prints it whole between the heading
// and the warnings, colored by the symbol each line starts with, and a
// plan that says why it keeps none prints the reason.
func TestPrintPlanTextOwn(t *testing.T) {
	p := diffPlan(t)
	p.TofuText = `
Note: Objects have changed outside of OpenTofu

OpenTofu will perform the following actions:

  # random_pet.grown will be updated in-place
  ~ resource "random_pet" "grown" {
        id     = "a-b"
      ~ length = 2 -> 3
      ~ prefix = <<-EOT
          - one
          + two
            - not removed
            # not a comment
        EOT
        # (1 unchanged attribute hidden)
    }

Plan: 1 to add, 1 to change, 1 to destroy.
`
	var plain bytes.Buffer
	printPlanText(out{w: &plain}, p)
	want := "OpenTofu 1.13.9 plan of app@dev\n" + p.TofuText + "Warning: a provider is deprecated\n"
	if plain.String() != want {
		t.Errorf("plain:\n%s\nwant:\n%s", plain.String(), want)
	}
	var color bytes.Buffer
	printPlanText(out{w: &color, color: true}, p)
	for _, line := range []string{
		"\x1b[1mNote: Objects have changed outside of OpenTofu\x1b[0m\n",
		"\x1b[1m  # random_pet.grown will be updated in-place\x1b[0m\n",
		"\x1b[33m  ~ resource \"random_pet\" \"grown\" {\x1b[0m\n",
		"\x1b[33m      ~ length = 2 -> 3\x1b[0m\n",
		"\x1b[33m      ~ prefix = <<-EOT\x1b[0m\n",
		"\x1b[31m          - one\x1b[0m\n",
		"\x1b[32m          + two\x1b[0m\n",
		"\n            - not removed\n            # not a comment\n        EOT\n",
		"\x1b[2m        # (1 unchanged attribute hidden)\x1b[0m\n",
		"\x1b[1mPlan: 1 to add, 1 to change, 1 to destroy.\x1b[0m\n",
	} {
		if !strings.Contains(color.String(), line) {
			t.Errorf("in color, the text lacks %q:\n%q", line, color.String())
		}
	}
	if got := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(color.String(), ""); got != want {
		t.Errorf("in color, the text differs from plain:\n%s", got)
	}

	p.TofuText, p.TofuTextNote = "", "Writ withheld OpenTofu's text of this plan: the text is not the text of this plan"
	plain.Reset()
	printPlanText(out{w: &plain}, p)
	if !strings.HasPrefix(plain.String(), "OpenTofu 1.13.9 plan of app@dev\n\nWrit wrote this diff from the masked plan. Writ withheld OpenTofu's text of this plan: the text is not the text of this plan.\n\n  # random_pet.new will be created\n") {
		t.Errorf("a plan whose text was kept back:\n%s", plain.String())
	}
}

// A text that does not hold the list of changes the masked plan gives,
// such as one from a writ serve of another version, prints as it is.
func TestPrintPlanTextAsItIs(t *testing.T) {
	q := diffPlan(t)
	q.Text = "OpenTofu 1.13.9 plan of app@dev\n\n  + random_pet.new (create)\n"
	var b bytes.Buffer
	printPlanText(out{w: &b}, q)
	if b.String() != q.Text {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), q.Text)
	}
}
