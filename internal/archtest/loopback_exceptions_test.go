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
// test binary runs in loopback.sh but that of internal/runas, whose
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
	_, goTest, _ := strings.Cut(string(b), "\ngo-test +args:\n")
	goTest, _, _ = strings.Cut(goTest, "\n\n")
	if !strings.Contains(goTest, "loopback={{quote(justfile_directory())}}/internal/archtest/loopback.sh\n") ||
		!strings.HasSuffix(goTest, "\t\"$loopback\" go test \"$@\"") || strings.Count(goTest, "\t\"$loopback\" ") != 1 {
		t.Errorf("just go-test does not run go test in loopback.sh:\n%s", goTest)
	}
	const outside = "go test -race -timeout 20m ./internal/runas"
	var inside, bare []string
	for _, line := range strings.Split(recipe, "\n") {
		if !strings.HasPrefix(line, "\t") {
			break
		}
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "{{quote(just_executable())}} go-test "):
			inside = append(inside, line)
		case strings.Contains(line, "go test ") && !strings.HasPrefix(line, "#"):
			bare = append(bare, line)
		}
	}
	if len(inside) == 0 || len(bare) != 1 || bare[0] != outside ||
		!strings.Contains(recipe, `packages="$(go list ./... | grep -v '/internal/runas$')"`) {
		t.Errorf("just test runs %q through just go-test and %q outside it: every package but internal/runas goes through it, and only %q runs outside it", inside, bare, outside)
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
