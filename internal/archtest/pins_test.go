package archtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// moving is a tool, an action, or a package named by a ref that moves.
var moving = regexp.MustCompile(`@(latest|main|master|HEAD)\b`)

// TestDependenciesArePinned holds what go.mod and the lock files do not
// pin by themselves: a workflow names each action by its commit, no recipe
// or script installs a tool at a ref that moves, and the website's
// packages name one version each.
func TestDependenciesArePinned(t *testing.T) {
	workflows, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil || len(workflows) == 0 {
		t.Fatalf("no workflow found: %v", err)
	}
	for _, problem := range unpinned(t, workflows, "../../justfile", "../../release/build.sh", "../../release/install.sh", "../../deploy/nix/vendor-hash.sh") {
		t.Error(problem)
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	b, err := os.ReadFile("../../website/package.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		t.Fatal(err)
	}
	exact := regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	for _, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name, version := range deps {
			if !exact.MatchString(version) {
				t.Errorf("website/package.json asks for %s %q: name one exact version", name, version)
			}
		}
	}
}

// unpinned returns what the workflows and the other files leave to a ref
// that moves.
func unpinned(t *testing.T, workflows []string, others ...string) []string {
	t.Helper()
	uses := regexp.MustCompile(`(?m)^\s*(?:-\s*)?uses:\s*(\S+)`)
	commit := regexp.MustCompile(`@[0-9a-f]{40}$`)
	var out []string
	for _, file := range slices.Concat(workflows, others) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimPrefix(file, "../../")
		if slices.Contains(workflows, file) {
			for _, m := range uses.FindAllSubmatch(b, -1) {
				if action := string(m[1]); !strings.HasPrefix(action, "./") && !commit.MatchString(action) {
					out = append(out, name+" uses "+action+": name the action by its full commit, with the version in a comment")
				}
			}
		}
		for _, m := range moving.FindAll(b, -1) {
			out = append(out, name+" names "+string(m)+": pin an exact version")
		}
	}
	return out
}

// The rule catches an action named by a tag and a tool at a moving ref.
func TestDependenciesArePinnedCatches(t *testing.T) {
	dir := t.TempDir()
	workflow := filepath.Join(dir, "ci.yml")
	recipe := filepath.Join(dir, "justfile")
	for file, text := range map[string]string{
		workflow: "steps:\n  - uses: actions/checkout@v7\n  - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n  - uses: ./local\n",
		recipe:   "lint:\n\tgo run honnef.co/go/tools/cmd/staticcheck@latest ./...\n\tgo run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...\n",
	} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := unpinned(t, []string{workflow}, recipe)
	if len(got) != 2 || !strings.Contains(got[0], "actions/checkout@v7:") || !strings.Contains(got[1], "@latest") {
		t.Errorf("unpinned found %q, want the action at a tag and the tool at latest", got)
	}
}
