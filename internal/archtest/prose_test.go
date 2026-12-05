package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// styleGuide names the patterns below, so it is the one file they stand in.
const styleGuide = "docs/contributing/style.md"

// marketing are the adjectives and filler that docs/contributing/style.md
// cuts from user-facing text.
var marketing = regexp.MustCompile(`(?i)\b(seamless(ly)?|powerful|robust|effortless(ly)?|comprehensive|calm|battle-tested)\b`)

var (
	// markup is a tag or a template action, whose names are not prose.
	markup      = regexp.MustCompile(`<[^>]*>|\{\{[^}]*\}\}`)
	inlineCode  = regexp.MustCompile("`[^`\n]*`")
	exclamation = regexp.MustCompile(`[A-Za-z]!(\s|$)`)
	heading     = regexp.MustCompile(`^#{1,6} .*\.$`)
)

// TestUserFacingProse holds the docs, the README, the website's pages, and
// the control UI's templates to the mechanical rules of the writing style:
// no em dash and no marketing adjective anywhere, and in Markdown prose no
// exclamation mark and no heading that ends in a period.
func TestUserFacingProse(t *testing.T) {
	var files []string
	for _, root := range []string{"docs", "website/app", "website/components", "internal/ui/templates", "internal/agent/skill"} {
		err := filepath.WalkDir(filepath.Join("../..", root), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			switch filepath.Ext(p) {
			case ".md", ".mdx", ".html", ".tsx":
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	files = append(files, "../../README.md", "../../CONTRIBUTING.md", "../../SECURITY.md")
	if len(files) < 50 {
		t.Fatalf("found %d files of user-facing text, too few to be the docs", len(files))
	}
	for _, file := range files {
		name := filepath.ToSlash(strings.TrimPrefix(file, "../../"))
		if name == styleGuide {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range proseProblems(string(b), strings.HasSuffix(name, ".md")) {
			t.Errorf("%s:%s (%s)", name, problem, styleGuide)
		}
	}
}

// proseProblems returns each break of the rules in text, as "line: what".
// The rules of prose skip a Markdown file's code.
func proseProblems(text string, markdown bool) []string {
	var out []string
	fenced := false
	for i, line := range strings.Split(text, "\n") {
		at := func(what string) { out = append(out, strconv.Itoa(i+1)+": "+what) }
		if strings.Contains(line, "—") {
			at("an em dash")
		}
		if !markdown {
			if w := marketing.FindString(markup.ReplaceAllString(line, "")); w != "" {
				at("the marketing word " + w)
			}
			continue
		}
		if w := marketing.FindString(line); w != "" {
			at("the marketing word " + w)
		}
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if heading.MatchString(line) {
			at("a heading that ends in a period")
		}
		if exclamation.MatchString(inlineCode.ReplaceAllString(line, "")) {
			at("an exclamation mark")
		}
	}
	return out
}

// The rules catch each pattern in prose and leave a Markdown file's code
// alone.
func TestUserFacingProseCatches(t *testing.T) {
	text := "# Plans.\n\nA powerful plan \u2014 at last!\n\n```\nInitialized!\n# A comment.\n```\n\nRun `writ plan!` now.\n"
	want := []string{"1: a heading that ends in a period", "3: an em dash", "3: the marketing word powerful", "3: an exclamation mark"}
	if got := proseProblems(text, true); !slices.Equal(got, want) {
		t.Errorf("proseProblems found %q, want %q", got, want)
	}
	template := "<p class=\"calm\">{{none \"calm\"}}Done!</p>\n<p>A calm page</p>\n"
	if got, want := proseProblems(template, false), []string{"2: the marketing word calm"}; !slices.Equal(got, want) {
		t.Errorf("proseProblems found %q in a template, want %q: only the first two rules read one, and only its text", got, want)
	}
}
