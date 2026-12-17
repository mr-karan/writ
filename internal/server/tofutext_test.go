package server_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// recordedText is `tofu show -no-color` of a plan of
// internal/mask/testdata/text, as OpenTofu 1.13.9 wrote it.
func recordedText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "mask", "testdata", "text", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TextLines keeps every line of OpenTofu's text as it is and gives each
// the kind its symbol shows. A heredoc's lines have a kind only where
// OpenTofu marks them added or removed, and a brace has none.
func TestTextLines(t *testing.T) {
	t.Parallel()
	text := recordedText(t, "plain")
	lines := server.TextLines(text)
	var b strings.Builder
	kinds := map[string]string{}
	for _, l := range lines {
		b.WriteString(l.Text + "\n")
		kinds[l.Text] = l.Kind
	}
	if b.String() != text {
		t.Fatalf("the lines are not the text:\n%s", b.String())
	}
	for line, want := range map[string]string{
		"Note: Objects have changed outside of OpenTofu":       "head",
		"  # local_file.motd has been deleted":                 "head",
		"  - resource \"local_file\" \"motd\" {":               "delete",
		"OpenTofu will perform the following actions:":         "head",
		"-/+ resource \"random_pet\" \"name\" {":               "replace",
		"      ~ keepers   = { # forces replacement":           "update",
		"          ~ \"release\" = \"2026.11\" -> \"2026.12\"": "update",
		"        # (2 unchanged attributes hidden)":            "note",
		"              - exec serve --port 8080":               "delete",
		"              + exec serve --port 8443":               "create",
		"                #!/bin/sh":                            "",
		"            EOT":                                      "",
		"    }":                                                "",
		"Changes to Outputs:":                                  "head",
		"  ~ db_password = (sensitive value)":                  "update",
	} {
		if got, ok := kinds[line]; !ok || got != want {
			t.Errorf("the line %q has the kind %q (present: %v), want %q", line, got, ok, want)
		}
	}
}

// SplitText cuts OpenTofu's text into one block a resource, from the
// comment that names it to its closing brace, tells a block of drift from
// one of the plan, and keeps the lines under Changes to Outputs.
func TestSplitText(t *testing.T) {
	t.Parallel()
	text := recordedText(t, "plain")
	parts := server.SplitText(text)
	var heads []string
	for _, b := range parts.Blocks {
		head := b.Lines[0].Text
		if b.Drift {
			head = "drift:" + head
		}
		heads = append(heads, head)
		if last := b.Lines[len(b.Lines)-1].Text; last != "    }" {
			t.Errorf("the block of %q ends with %q", head, last)
		}
		// A second comment gives the reason of a change, in brackets.
		for _, l := range b.Lines[1:] {
			if strings.HasPrefix(l.Text, "  # ") && !strings.HasPrefix(l.Text, "  # (") {
				t.Errorf("the block of %q runs into %q", head, l.Text)
			}
		}
	}
	if want := strings.Count(text, "\n  # ") - strings.Count(text, "\n  # ("); len(heads) != want {
		t.Errorf("%d blocks for the text's %d resources: %q", len(heads), want, heads)
	}
	if !slices.Contains(heads, "  # terraform_data.retired[0] will be destroyed") || !strings.Contains(text, "\n  # (because index [0] is out of range for count)\n") {
		t.Errorf("no block has the reason of its change: %q", heads)
	}
	if heads[0] != "drift:  # local_file.motd has been deleted" {
		t.Errorf("the first block is %q", heads[0])
	}
	for _, h := range heads[1:] {
		if strings.HasPrefix(h, "drift:") {
			t.Errorf("a block of the plan reads as drift: %q", h)
		}
	}
	_, outputs, _ := strings.Cut(text, "Changes to Outputs:\n")
	var got strings.Builder
	for _, l := range parts.Outputs {
		got.WriteString(l.Text + "\n")
	}
	if got.String() != outputs || outputs == "" {
		t.Errorf("the outputs are:\n%s\nwant:\n%s", got.String(), outputs)
	}

	drift := parts.Blocks[0]
	for _, c := range []struct {
		address, previous, deposed string
		want                       bool
	}{
		{"local_file.motd", "", "", true},
		{"local_file.motd", "", "00000001", false},
		{"local_file.mot", "", "", false},
		{"local_file.motd2", "", "", false},
	} {
		if got := drift.Shows(c.address, c.previous, c.deposed); got != c.want {
			t.Errorf("Shows(%q, %q, %q) = %v", c.address, c.previous, c.deposed, got)
		}
	}
	for head, c := range map[string]struct {
		address, previous, deposed string
	}{
		"  # random_pet.a (deposed object 00000001) will be destroyed": {"random_pet.a", "", "00000001"},
		"  # random_pet.old has moved to random_pet.new":               {"random_pet.new", "random_pet.old", ""},
		"  # random_pet.k[\"a b\"] will be created":                    {`random_pet.k["a b"]`, "", ""},
	} {
		b := server.TextBlock{Lines: []server.DiffLine{{Text: head}}}
		if !b.Shows(c.address, c.previous, c.deposed) {
			t.Errorf("the block %q does not show %+v", head, c)
		}
	}
}

// PlanAsText puts OpenTofu's whole text between the heading and the
// warnings of the plan's stored text, in place of the list of changes.
func TestPlanAsTextHoldsTheWholeText(t *testing.T) {
	t.Parallel()
	doc := &mask.Plan{FormatVersion: "1.2", TerraformVersion: "1.13.9"}
	stored := "OpenTofu 1.13.9 plan of app@dev\n\n" + server.TofuSummary(doc) + "Warning: a provider is deprecated\n"
	for _, name := range []string{"plain", "sg", "secrets"} {
		own := recordedText(t, name)
		var b strings.Builder
		for _, l := range server.PlanAsText(stored, own, "", doc) {
			b.WriteString(l.Text + "\n")
		}
		if want := "OpenTofu 1.13.9 plan of app@dev\n\n" + strings.TrimLeft(own, "\n") + "Warning: a provider is deprecated\n"; b.String() != want {
			t.Errorf("%s: the plan as text is:\n%s", name, b.String())
		}
	}
}
