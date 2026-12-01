package policy_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var regoBlock = regexp.MustCompile("(?s)```rego\n(.*?)\n```")

// TestCookbookMatchesExamples keeps docs/policies/cookbook.md and
// examples/policy from drifting apart: each paragraph of each Rego block
// on the page must appear, as written, in one of the example files or
// their tests, which conftest verify runs.
func TestCookbookMatchesExamples(t *testing.T) {
	page, err := os.ReadFile("../../docs/policies/cookbook.md")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	err = filepath.WalkDir("../../examples/policy", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".rego") {
			return err
		}
		b, err := os.ReadFile(path)
		files = append(files, string(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	blocks := regoBlock.FindAllSubmatch(page, -1)
	if len(blocks) == 0 {
		t.Fatal("the cookbook has no Rego block")
	}
	for _, block := range blocks {
		for _, para := range strings.Split(string(block[1]), "\n\n") {
			found := false
			for _, f := range files {
				if strings.Contains(f, para) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("the cookbook shows Rego that no file in examples/policy has:\n%s", para)
			}
		}
	}
}
