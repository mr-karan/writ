package archtest

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// cloudSDKs are the modules that build requests to a cloud API.
var cloudSDKs = []string{"github.com/aws/", "cloud.google.com/", "github.com/Azure/", "google.golang.org/api/"}

// TestOnlyRunasRunsOutsideLoopback holds just check to its promise: every
// test binary runs through loopback.sh but that of internal/runas, whose
// tests map subordinate uids, and that package and what it imports can
// build no request to a cloud API.
func TestOnlyRunasRunsOutsideLoopback(t *testing.T) {
	b, err := os.ReadFile("../../justfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\ncheck: lint test\n") {
		t.Error("just check does not run lint and test")
	}
	_, recipe, found := strings.Cut(string(b), "\ntest shard=\"all\":\n")
	if !found {
		t.Fatal("the justfile has no test recipe")
	}
	var tests []string
	for _, line := range strings.Split(recipe, "\n") {
		if !strings.HasPrefix(line, "\t") {
			break
		}
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "go test ") {
			tests = append(tests, line)
		}
	}
	const outside = "go test -race -timeout 20m ./internal/runas"
	if len(tests) != 2 || tests[1] != outside ||
		!strings.Contains(tests[0], "-exec {{justfile_directory()}}/internal/archtest/loopback.sh") ||
		!strings.Contains(recipe, `packages="$(go list ./... | grep -v '/internal/runas$')"`) {
		t.Errorf("just check runs %q: every package but internal/runas goes through loopback.sh, and only %q runs outside it", tests, outside)
	}
	out, err := exec.Command("go", "list", "-deps", "-test", module+"/internal/runas").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		for _, sdk := range cloudSDKs {
			if strings.HasPrefix(dep, sdk) {
				t.Errorf("internal/runas, which runs outside loopback.sh, imports %s: a package that can call a cloud API runs where only loopback exists", dep)
			}
		}
	}
}
