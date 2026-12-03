package release

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The version file names the newest release in CHANGELOG.md, so a Nix build
// of a clean checkout reports the same version as the release binaries.
func TestVersionFileIsNewestRelease(t *testing.T) {
	version, err := os.ReadFile("../version")
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	newest := regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+) `).FindSubmatch(log)
	if newest == nil {
		t.Fatal("CHANGELOG.md has no release heading")
	}
	if got, want := strings.TrimSpace(string(version)), "v"+string(newest[1]); got != want {
		t.Errorf("version says %s and CHANGELOG.md's newest release is %s: set version to %s", got, want, want)
	}
}
