package ui_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/cli"
	"github.com/mr-karan/writ/internal/server"
	"golang.org/x/net/html"
)

// The recordings of internal/mask/testdata/text: `tofu show -json` and
// `tofu show -no-color` of one saved plan each, as OpenTofu 1.13.9 wrote
// them.
var (
	// securityGroup moves one CIDR from one ingress rule of an
	// aws_security_group's set of four to another.
	securityGroup = tofuRecording{plan: "../../../mask/testdata/text/sg.json", text: "../../../mask/testdata/text/sg.txt"}
	// textPlain replaces, changes a map, a heredoc and a JSON text, and
	// finds a file deleted outside OpenTofu.
	textPlain = tofuRecording{plan: "../../../mask/testdata/text/plain.json", text: "../../../mask/testdata/text/plain.txt"}
	// textMatrix has each kind of secret in each place the text prints
	// one, among them instance keys, which the mask hides in an address.
	textMatrix = tofuRecording{plan: "../../../mask/testdata/text/matrix.json", text: "../../../mask/testdata/text/matrix.txt"}
	// textSecrets prints a secret every way OpenTofu's text can.
	textSecrets = tofuRecording{plan: "../../../mask/testdata/text/secrets.json", text: "../../../mask/testdata/text/secrets.txt"}
)

// The plan page shows a change as OpenTofu prints it, in the colors of
// its lines, with the table of attributes folded under it, and Plan as
// text and writ show --remote hold OpenTofu's whole text. A set whose
// rules trade a CIDR reads as OpenTofu writes it: two rules removed, two
// added, and two left as they are.
func TestTofuPlanOwnText(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(securityGroup)
	recorded, err := os.ReadFile(filepath.Join("..", "mask", "testdata", "text", "sg.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if p.TofuText != string(recorded) || p.TofuTextNote != "" {
		t.Fatalf("the plan's tofu_text is not OpenTofu's text: note %q\n%s", p.TofuTextNote, p.TofuText)
	}
	_, doc := x.page("/ui/plans/" + p.Plan.ID)
	if raw := first(doc, classed("raw")); raw != nil {
		t.Errorf("the page shows Writ's own diff beside OpenTofu's text:\n%s", words(raw))
	}
	change := byID(t, doc, "change-1")
	own := first(change, classed("own"))
	if own == nil {
		t.Fatalf("the change has no block of OpenTofu's text:\n%s", words(change))
	}
	block := text(first(own, isTag("pre")))
	const want = `  # aws_security_group.edge will be updated in-place
  ~ resource "aws_security_group" "edge" {
        id                     = "sg-0123456789abcdef0"
      ~ ingress                = [
          - {
              - cidr_blocks      = [
                  - "198.51.100.75/32",
                  - "203.0.113.118/32",
                ]
              - description      = "Allow HTTPS from the deploy hosts"
`
	if !strings.HasPrefix(block, want) {
		t.Errorf("the block does not start as OpenTofu's text does:\n%s", block)
	}
	for _, line := range []string{
		"          + {\n              + cidr_blocks      = [\n                  + \"198.51.100.75/32\",\n                  + \"203.0.113.118/32\",\n                ]\n              + description      = \"Allow SSH from the deploy hosts\"\n",
		"            # (2 unchanged elements hidden)\n        ]\n",
		"        # (8 unchanged attributes hidden)\n    }\n",
	} {
		if !strings.Contains(block, line) {
			t.Errorf("the block lacks %q:\n%s", line, block)
		}
	}
	if strings.Contains(block, "Plan:") {
		t.Errorf("the block runs past its resource:\n%s", block)
	}
	kinds := map[string]int{}
	each(own, func(n *html.Node) {
		if c, ok := attr(n, "class"); ok && strings.HasPrefix(c, "d-") {
			kinds[c]++
		}
	})
	// A rule of twelve lines and one of eleven go, and the same two come
	// with the CIDR in the other, under one changed line for the resource
	// and one for its attribute.
	if kinds["d-delete"] != 23 || kinds["d-create"] != 23 || kinds["d-update"] != 2 || kinds["d-head"] != 1 || kinds["d-note"] != 2 {
		t.Errorf("the block's lines have the kinds %v", kinds)
	}
	table := first(change, classed("as-table"))
	if table == nil || first(table, isTag("table")) == nil {
		t.Fatalf("the change has no table of attributes under its text:\n%s", words(change))
	}
	if _, open := attr(table, "open"); open {
		t.Error("the table of attributes is open beside OpenTofu's text")
	}
	asText := first(doc, classed("as-text"))
	if asText == nil {
		t.Fatalf("the page has no Plan as text:\n%s", words(doc))
	}
	if got := text(first(asText, isTag("pre"))); !strings.Contains(got, string(recorded)) || !strings.HasPrefix(got, "OpenTofu 1.13.9 plan of app@dev\n") {
		t.Errorf("Plan as text does not hold OpenTofu's whole text:\n%s", got)
	}
	if shown := x.show(p.Plan.ID); !strings.Contains(shown, string(recorded)) || strings.Contains(shown, "Writ wrote this diff") {
		t.Errorf("writ show does not print OpenTofu's whole text:\n%s", shown)
	}
}

// Every block of OpenTofu's text is on the page once, under the change it
// is of: a change of the plan, a change made outside OpenTofu, and the
// changes to outputs.
func TestTofuPlanOwnTextBlocks(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(textPlain)
	if p.TofuTextNote != "" {
		t.Fatalf("the plan keeps no text: %s", p.TofuTextNote)
	}
	_, doc := x.page("/ui/plans/" + p.Plan.ID)
	shown := map[string]int{}
	each(doc, func(n *html.Node) {
		if c, _ := attr(n, "class"); c == "own" {
			shown[text(first(n, isTag("pre")))]++
		}
	})
	parts := server.SplitText(p.TofuText)
	if len(parts.Blocks) != 10 || len(parts.Outputs) == 0 {
		t.Fatalf("the text has %d blocks and %d lines of outputs", len(parts.Blocks), len(parts.Outputs))
	}
	lines := func(ls []server.DiffLine) string {
		var b strings.Builder
		for _, l := range ls {
			b.WriteString(l.Text + "\n")
		}
		return b.String()
	}
	for _, b := range parts.Blocks {
		if got := shown[lines(b.Lines)]; got != 1 {
			t.Errorf("the page shows the block of %q %d times", b.Lines[0].Text, got)
		}
	}
	if got := shown[lines(parts.Outputs)]; got != 1 {
		t.Errorf("the page shows the changes to outputs %d times:\n%s", got, lines(parts.Outputs))
	}
	if len(shown) != len(parts.Blocks)+1 {
		t.Errorf("the page shows %d blocks of text for %d resources and the outputs", len(shown), len(parts.Blocks))
	}
}

// Two instances whose keys the mask hid have one address, so the page
// cannot tell which block of the text is whose. Neither change shows a
// block: each keeps its own table of attributes, and Plan as text has
// both blocks. Every other change shows its block, and the page holds no
// secret of the plan in any form OpenTofu printed it.
func TestTofuPlanOwnTextOfOneAddress(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(textMatrix)
	if p.TofuTextNote != "" {
		t.Fatalf("the plan keeps no text: %s", p.TofuTextNote)
	}
	const hidden = `terraform_data.keyed["(sensitive)"]`
	body, doc := x.page("/ui/plans/" + p.Plan.ID)
	same, withBlock := 0, 0
	each(doc, func(n *html.Node) {
		if c, _ := attr(n, "class"); c != "change" {
			return
		}
		own := first(n, classed("own"))
		if !strings.Contains(text(first(n, isTag("summary"))), hidden) {
			if own != nil {
				withBlock++
			}
			return
		}
		same++
		if own != nil {
			t.Errorf("a change of %s shows a block that may be another instance's:\n%s", hidden, text(own))
		}
		if first(n, isTag("table")) == nil || first(n, classed("as-table")) != nil {
			t.Errorf("a change of %s does not show its own table of attributes:\n%s", hidden, words(n))
		}
	})
	if same < 2 || withBlock == 0 {
		t.Fatalf("the page lists %d changes of %s and %d changes with a block", same, hidden, withBlock)
	}
	asText := text(first(first(doc, classed("as-text")), isTag("pre")))
	if got := strings.Count(asText, "  # "+hidden+" will be destroyed\n"); got != same-1 {
		t.Errorf("Plan as text holds %d blocks of the %d instances that go", got, same-1)
	}
	// A long secret shows nowhere. A short one shows inside a longer
	// string, as it does in the masked plan, and never as a whole value,
	// which OpenTofu writes between quotes.
	secrets := []string{"mx-canary-long-5d1c0e", "mx-canary-multi-one-7f", "mx-canary-multi-two-3a", "back-slash-2b", "gt-6e", "tab-8d", "quote-4f"}
	for _, short := range []string{"zq7", `z\q`, `z\\q`, "a&b", `a\u0026b`, `c\x01d`, `c\u0001d`, `q"r`, `q\"r`} {
		secrets = append(secrets, `"`+short+`"`)
	}
	for _, secret := range secrets {
		if strings.Contains(p.TofuText, secret) || strings.Contains(body, secret) || strings.Contains(body, html.EscapeString(secret)) {
			t.Errorf("the page or the plan's text holds %s", secret)
		}
	}
}

// A plan that keeps no text of OpenTofu's shows Writ's own diff of the
// masked plan, says why on the page and in writ show, and still holds the
// whole diff in Plan as text.
func TestTofuPlanWithoutOwnText(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	if p.TofuText != "" || p.TofuTextNote != "OpenTofu printed no text of this plan" {
		t.Fatalf("tofu_text %q, note %q", p.TofuText, p.TofuTextNote)
	}
	_, doc := x.page("/ui/plans/" + p.Plan.ID)
	raw := first(doc, classed("raw"))
	if raw == nil || !strings.Contains(words(raw), "Writ wrote this diff from the masked plan. OpenTofu printed no text of this plan.") {
		t.Fatalf("the page does not say whose diff it shows:\n%s", words(doc))
	}
	if own := first(doc, classed("own")); own != nil {
		t.Errorf("a change shows a block of a text the plan does not keep:\n%s", words(own))
	}
	asText := first(doc, classed("as-text"))
	if asText == nil {
		t.Fatalf("the page has no Plan as text:\n%s", words(doc))
	}
	got := text(first(asText, isTag("pre")))
	for _, want := range rawDiffLines {
		if !strings.Contains(got, want) {
			t.Errorf("Plan as text lacks %q:\n%s", want, got)
		}
	}
	shown := x.show(p.Plan.ID)
	if !strings.Contains(shown, "\nWrit wrote this diff from the masked plan. OpenTofu printed no text of this plan.\n\n") {
		t.Errorf("writ show does not say whose diff it prints:\n%s", shown)
	}
}

// A secret that OpenTofu's text prints reaches nothing writ serve keeps
// or shows of the plan: a sensitive variable where the code removed its
// mark, on one line, over several, and encoded, and a value the run's
// environment holds, as a provider_env value is. The stored text, the
// API's document, the plan page, writ show, and writ show --json hold
// none of them.
func TestTofuPlanOwnTextMasks(t *testing.T) {
	// Under --dev the run's environment is the shell's TF_VAR_ variables,
	// which the mask learns as it learns an env's provider_env.
	t.Setenv("TF_VAR_label", "env-canary-provider-9d3e7a")
	x := newTofuUI(t)
	p := x.plan(textSecrets)
	canaries := []string{
		"sk-canary-sensitive-var-4f81c2", "c2stY2FuYXJ5LXNlbnNpdGl2ZS12YXItNGY4MWMy",
		"canary-pem-line-one-7a3d91", "canary-pem-line-two-0be44c",
		"env-canary-provider-9d3e7a",
	}
	recorded, err := os.ReadFile(filepath.Join("..", "mask", "testdata", "text", "secrets.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range canaries {
		if !strings.Contains(string(recorded), c) {
			t.Fatalf("the recording does not print %s", c)
		}
	}
	masked, err := os.ReadFile(filepath.Join("..", "mask", "testdata", "text", "secrets.masked.txt"))
	if err != nil {
		t.Fatal(err)
	}
	stored, note, err := x.store.PlanTofuText(context.Background(), p.Plan.Ref)
	if err != nil || note != "" || stored != string(masked) {
		t.Fatalf("the stored text is not the masked text: %v, note %q\n%s", err, note, stored)
	}
	status, api := x.srv.Call(httptest.NewRequest("GET", "/", nil), devSession(t, x.srv), "/v1/plans/"+p.Plan.ID)
	if status != http.StatusOK {
		t.Fatalf("GET the plan: %d %s", status, api)
	}
	body, doc := x.page("/ui/plans/" + p.Plan.ID)
	asJSON := x.shown(cli.ShowOptions{ID: p.Plan.ID, JSON: true})
	shown := x.show(p.Plan.ID)
	for where, got := range map[string]string{"the stored text": stored, "the API's document": string(api), "the plan page": body, "writ show": shown, "writ show --json": asJSON} {
		for _, c := range canaries {
			if strings.Contains(got, c) {
				t.Errorf("%s holds %s", where, c)
			}
		}
	}
	// The masked text is there, so the canaries are absent from a text
	// that was shown.
	for where, got := range map[string]string{"writ show": shown, "the plan page": text(first(first(doc, classed("as-text")), isTag("pre")))} {
		for _, want := range []string{
			"          ~ policy = (sensitive)\n          ~ script = (sensitive)\n",
			"  ~ greeting = \"stage 1 for (sensitive)\" -> \"stage 2 for (sensitive)\"\n",
			"          - note    = \"the key is (sensitive) today\"\n",
			"          - label = \"(sensitive)\"\n",
			"  # terraform_data.keyed[\"(sensitive)\"] will be updated in-place\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s lacks %q:\n%s", where, want, got)
			}
		}
	}
	if !strings.Contains(asJSON, `"tofu_text":`) {
		t.Errorf("writ show --json has no tofu_text:\n%s", asJSON)
	}
	// The block of the change whose address holds a secret is found by the
	// address the masked plan gives it.
	found := false
	each(doc, func(n *html.Node) {
		if c, _ := attr(n, "class"); c == "own" && strings.Contains(text(n), `  # terraform_data.keyed["(sensitive)"] will be updated in-place`) {
			found = true
		}
	})
	if !found {
		t.Errorf("no change shows the block of terraform_data.keyed:\n%s", words(doc))
	}
}
