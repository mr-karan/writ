package ui_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/cli"
)

// The plan page opens on the plan's raw diff, as tofu show prints it, from
// the masked plan, and writ show --remote prints the same diff in place of
// its list of changes. Neither holds the stack's secret.
func TestTofuPlanRawDiff(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	body, doc := x.page("/ui/plans/" + p.Plan.ID)
	raw := first(doc, classed("raw"))
	if raw == nil {
		t.Fatalf("the plan page has no raw diff:\n%s", words(doc))
	}
	if _, open := attr(raw, "open"); !open {
		t.Error("the raw diff is folded")
	}
	diff := text(first(raw, isTag("pre")))
	for _, want := range rawDiffLines {
		if !strings.Contains(diff, want) {
			t.Errorf("the raw diff lacks %q:\n%s", want, diff)
		}
	}
	for _, page := range []string{body, diff} {
		for _, secret := range []string{canaryFirst, canarySecond} {
			if strings.Contains(page, secret) {
				t.Errorf("the plan page holds %s", secret)
			}
		}
	}
	// A reader who filters the changes reads them by resource.
	_, filtered := x.page("/ui/plans/" + p.Plan.ID + "?action=forget")
	if raw := first(filtered, classed("raw")); raw == nil {
		t.Error("a filtered page has no raw diff")
	} else if _, open := attr(raw, "open"); open {
		t.Error("the raw diff is open on a filtered page")
	}

	shown := x.show(p.Plan.ID)
	for _, want := range append(rawDiffLines, "OpenTofu 1.13.9 plan of app@dev") {
		if !strings.Contains(shown, want) {
			t.Errorf("writ show lacks %q:\n%s", want, shown)
		}
	}
	for _, gone := range []string{"(replace, because of", canaryFirst, canarySecond} {
		if strings.Contains(shown, gone) {
			t.Errorf("writ show holds %q:\n%s", gone, shown)
		}
	}
}

// The raw diff of a plan with a value under a sensitive mark and a secret
// the mask learned inside another value shows neither, on the plan page
// and in writ show.
func TestTofuPlanRawDiffMasks(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(tofuRecording{plan: "../../../server/testdata/rawdiff/plan.json", apply: "second-apply.jsonl"})
	body, doc := x.page("/ui/plans/" + p.Plan.ID)
	diff := text(first(first(doc, classed("raw")), isTag("pre")))
	shown := x.show(p.Plan.ID)
	for where, got := range map[string]string{"the plan page": body, "writ show": shown} {
		// The canaries of internal/server/testdata/rawdiff/plan.json.
		for _, secret := range []string{"rawdiff-canary-token-5c1e9a", "rawdiff-canary-second-8d2f4b", "canary"} {
			if strings.Contains(got, secret) {
				t.Errorf("%s holds %q", where, secret)
			}
		}
	}
	for _, got := range []string{diff, shown} {
		for _, want := range []string{
			"      ~ password          = (sensitive value)\n",
			"          + \"note\" = \"rotated with (sensitive)\"\n",
			"export DB_PASSWORD=(sensitive)\n",
			"      ~ root_block_device {\n          ~ volume_size = 20 -> 40\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("the raw diff lacks %q:\n%s", want, got)
			}
		}
	}
}

// show is what writ show --remote ID prints, without color.
func (x *tofuUI) show(id string) string {
	x.t.Helper()
	return x.shown(cli.ShowOptions{ID: id})
}

// shown is what writ show --remote prints for o.
func (x *tofuUI) shown(o cli.ShowOptions) string {
	x.t.Helper()
	home := x.t.TempDir()
	dev := filepath.Join(home, "writ", "dev")
	if err := os.MkdirAll(dev, 0o700); err != nil {
		x.t.Fatal(err)
	}
	if err := cli.WriteDevClient(dev, x.base, strings.Repeat("d", 40), "tester"); err != nil {
		x.t.Fatal(err)
	}
	var out bytes.Buffer
	app := cli.New(cli.Options{Stdout: &out, Stderr: &bytes.Buffer{}, LookupEnv: func(name string) (string, bool) {
		switch name {
		case "XDG_DATA_HOME":
			return home, true
		case "XDG_CONFIG_HOME":
			return filepath.Join(home, "config"), true
		}
		return "", false
	}})
	if err := app.Show(context.Background(), o); err != nil {
		x.t.Fatalf("writ show: %v\n%s", err, out.String())
	}
	return out.String()
}

// rawDiffLines are lines of the raw diff of the recording second.
var rawDiffLines = []string{
	"  # random_pet.rotated must be replaced\n-/+ resource \"random_pet\" \"rotated\" {\n",
	"      ~ keepers   = { # forces replacement\n          ~ \"secret\" = (sensitive value)\n        }\n        # (2 unchanged attributes hidden)\n",
	"      + content              = (sensitive value)\n",
	"  # random_pet.gone will be removed from the OpenTofu state but will not be destroyed\n  . resource \"random_pet\" \"gone\" {\n",
	"  # random_id.imported will be imported\n",
	"Plan: 1 to import, 3 to add, 0 to change, 1 to destroy, 1 to forget.\n\nChanges to Outputs:\n",
	"  ~ secret  = (sensitive value)\n",
}
