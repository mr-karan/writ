//go:build tofu

package tofu

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// TestPlanText runs real OpenTofu on a stack of the built-in provider,
// which needs no registry, and reads what the second show printed: the
// plan as OpenTofu prints it for a person, without color, with the value
// that no mark covers and without the one a mark covers.
func TestPlanText(t *testing.T) {
	bin, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatalf("this test needs tofu %s on PATH: %v", Version, err)
	}
	const tf = `
variable "key" {
  type      = string
  sensitive = true
  default   = "text-canary-marked-41d0c7"
}

resource "terraform_data" "x" {
  input = {
    name = "text-canary-plain-9e2b15"
    key  = var.key
  }
}
`
	r := newRunner(t, bin, t.TempDir(), t.TempDir(), 5*time.Minute, 64<<20)
	p, err := r.Plan(context.Background(), Stack{Files: fstest.MapFS{"main.tf": {Data: []byte(tf)}}, Dir: "."})
	if err != nil {
		t.Fatalf("plan: %v", stepText(err))
	}
	if p.TextErr != nil {
		t.Fatalf("the plan's text: %v", stepText(p.TextErr))
	}
	text := string(p.Text)
	for _, want := range []string{
		"OpenTofu will perform the following actions:\n",
		"  # terraform_data.x will be created\n  + resource \"terraform_data\" \"x\" {\n",
		"      + input  = {\n          + key  = (sensitive value)\n          + name = \"text-canary-plain-9e2b15\"\n        }\n",
		"Plan: 1 to add, 0 to change, 0 to destroy.\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "text-canary-marked-41d0c7") || strings.Contains(text, "\x1b[") || strings.Contains(text, "Refreshing state") {
		t.Errorf("the text holds a marked value, color, or the plan's progress:\n%s", text)
	}
	// The JSON of the same plan holds the marked value: only the text
	// hides it.
	if !strings.Contains(string(p.JSON), "text-canary-marked-41d0c7") {
		t.Errorf("show -json does not hold the marked value")
	}
}
