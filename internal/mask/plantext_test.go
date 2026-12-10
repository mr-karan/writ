package mask

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

var updateText = flag.Bool("update-text", false, "rewrite testdata/text/*.masked.txt from what PlanText returns")

// The canaries of testdata/text/secrets: a variable declared sensitive, a
// secret of several lines, a secret too short to sweep, and a value the
// run's environment holds.
const (
	textSensitive = "sk-canary-sensitive-var-4f81c2"
	textPin       = "zq7"
	textEnv       = "env-canary-provider-9d3e7a"
	textPEM       = "-----BEGIN CANARY KEY-----\ncanary-pem-line-one-7a3d91\ncanary-pem-line-two-0be44c\n-----END CANARY KEY-----"
)

var textCanaries = []string{
	textSensitive,
	"c2stY2FuYXJ5LXNlbnNpdGl2ZS12YXItNGY4MWMy", // base64 of textSensitive
	"canary-pem-line-one-7a3d91", "canary-pem-line-two-0be44c", "BEGIN CANARY KEY",
	textEnv,
}

// textFixture masks a recording of testdata/text: `tofu show -json` and
// `tofu show -no-color` of one saved plan, as OpenTofu 1.13.9 wrote them.
func textFixture(t *testing.T, name string) (m *Mask, raw []byte, doc *Plan, text string) {
	t.Helper()
	raw = readFile(t, filepath.Join("testdata", "text", name+".json"))
	text = string(readFile(t, filepath.Join("testdata", "text", name+".txt")))
	m = New([]string{textEnv})
	doc, err := m.Plan(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m, raw, doc, text
}

func readFile(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A plan whose document the mask changes nowhere but under OpenTofu's own
// marks keeps OpenTofu's text byte for byte: a set of objects that moves
// one CIDR from one rule to another, a map, nested blocks, a replace, a
// heredoc, a JSON text, drift, and a value under a sensitive mark.
func TestPlanTextKeepsOpenTofusText(t *testing.T) {
	for name, lines := range map[string][]string{
		"sg": {
			"  # aws_security_group.edge will be updated in-place\n",
			"      ~ ingress                = [\n          - {\n              - cidr_blocks      = [\n                  - \"198.51.100.75/32\",\n                  - \"203.0.113.118/32\",\n                ]\n              - description      = \"Allow HTTPS from the deploy hosts\"\n",
			"          + {\n              + cidr_blocks      = [\n                  + \"198.51.100.75/32\",\n                  + \"203.0.113.118/32\",\n                ]\n              + description      = \"Allow SSH from the deploy hosts\"\n",
			"            # (2 unchanged elements hidden)\n        ]\n",
			"Plan: 0 to add, 1 to change, 0 to destroy.\n",
		},
		"plain": {
			"Note: Objects have changed outside of OpenTofu\n",
			"  # local_file.motd has been deleted\n  - resource \"local_file\" \"motd\" {\n",
			"      ~ keepers   = { # forces replacement\n          ~ \"release\" = \"2026.11\" -> \"2026.12\"\n        }\n",
			"      ~ subject { # forces replacement\n          ~ organization = \"Example\" -> \"Example Platform\" # forces replacement\n",
			"              - exec serve --port 8080\n              + exec serve --port 8443\n            EOT\n",
			"          ~ policy = jsonencode(\n",
			"      ~ content              = (sensitive value) # forces replacement\n",
			"          - cost  = \"shared\"\n          ~ env   = \"staging\" -> \"production\"\n          + tier  = \"edge\"\n",
			"  ~ db_password = (sensitive value)\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, raw, doc, text := textFixture(t, name)
			got, err := m.PlanText(raw, doc, []byte(text))
			if err != nil {
				t.Fatal(err)
			}
			if got != text {
				t.Errorf("PlanText changed OpenTofu's text:\n%s", got)
			}
			for _, want := range lines {
				if !strings.Contains(got, want) {
					t.Errorf("the text lacks %q", want)
				}
			}
			for _, secret := range []string{"plain-canary-first-8c1e44", "plain-canary-second-77f0a2"} {
				if strings.Contains(got, secret) {
					t.Errorf("the text holds %s", secret)
				}
			}
		})
	}
}

// OpenTofu's text of testdata/text/secrets prints every canary, and what
// PlanText returns prints none: not the sensitive variable where its mark
// was removed, plain or in base64, not a value of the run's environment,
// not a secret OpenTofu reformats into a heredoc or through jsonencode,
// not a short secret that is a whole value, and not an instance key.
func TestPlanTextHidesWhatTheDocumentHides(t *testing.T) {
	m, raw, doc, text := textFixture(t, "secrets")
	for _, c := range append([]string{`"` + textPin + `"`}, textCanaries...) {
		if !strings.Contains(text, c) {
			t.Fatalf("the recording does not print %s, so the test proves nothing of it", c)
		}
	}
	got, err := m.PlanText(raw, doc, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "text", "secrets.masked.txt")
	if *updateText {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := string(readFile(t, golden)); got != want {
		t.Errorf("the masked text is not %s:\n%s", golden, got)
	}
	for _, c := range textCanaries {
		if strings.Contains(got, c) {
			t.Errorf("the masked text holds %s", c)
		}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range textCanaries {
		if strings.Contains(string(body), c) {
			t.Errorf("the masked document holds %s", c)
		}
	}
	for _, want := range []string{
		// A secret the mask knows, where OpenTofu printed it on one line.
		"          - api_key = \"(sensitive)\"\n",
		"          - note    = \"the key is (sensitive) today\"\n",
		"          - encoded = \"(sensitive)\"\n",
		"          - url   = \"https://example.test/?k=(sensitive)\"\n",
		// One that OpenTofu reformats hides its attribute.
		"          ~ policy = (sensitive)\n          ~ script = (sensitive)\n            # (1 unchanged attribute hidden)\n",
		"          - plain  = \"stays\"\n          - policy = (sensitive)\n          - script = (sensitive)\n        } -> (known after apply)\n",
		// A short secret hides the value it is the whole of, and no more.
		"          - mode   = (sensitive)\n",
		"          - longer = \"zq7-and-more\"\n",
		"  # terraform_data.keyed[\"(sensitive)\"] will be updated in-place\n",
		"  ~ greeting = \"stage 1 for (sensitive)\" -> \"stage 2 for (sensitive)\"\n",
		"Plan: 0 to add, 6 to change, 0 to destroy.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the masked text lacks %q:\n%s", want, got)
		}
	}
}

// showJSON is a plan of one terraform_data, as `tofu show -json` writes
// it, whose after value and address the test sets.
func showJSON(t *testing.T, address string, sensitive map[string]any, after map[string]any) []byte {
	t.Helper()
	variables, declared := map[string]any{}, map[string]any{}
	for name, v := range sensitive {
		variables[name] = map[string]any{"value": v}
		declared[name] = map[string]any{"sensitive": true}
	}
	change := map[string]any{
		"address": address, "mode": "managed", "type": "terraform_data", "name": "x",
		"provider_name": "terraform.io/builtin/terraform",
		"change":        map[string]any{"actions": []string{"create"}, "before": nil, "after": after, "after_unknown": map[string]any{}, "before_sensitive": false, "after_sensitive": map[string]any{}},
	}
	if _, key, ok := strings.Cut(address, `["`); ok {
		change["index"] = strings.TrimSuffix(key, `"]`)
	}
	b, err := json.Marshal(map[string]any{
		"format_version": "1.2", "terraform_version": "1.13.9", "variables": variables,
		"configuration":    map[string]any{"root_module": map[string]any{"variables": declared}},
		"resource_changes": []any{change},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// PlanText returns an error, and no text, where it cannot hide in the
// text what the document hides: the plan is then read from its document.
func TestPlanTextFailsClosed(t *testing.T) {
	const head = "\n  # terraform_data.x will be created\n  + resource \"terraform_data\" \"x\" {\n"
	for _, tc := range []struct {
		name      string
		address   string
		sensitive map[string]any
		after     map[string]any
		text      string
		want      string
	}{
		{
			// A sensitive object's key is a secret too, and here it is an
			// attribute's own name, which the text has nothing to hide under.
			name: "an attribute's name is a short secret", address: "terraform_data.x",
			sensitive: map[string]any{"s": map[string]any{"input": "long-enough-value"}},
			after:     map[string]any{"input": "plain"},
			text:      head + "      + input = \"plain\"\n    }\n",
			want:      "a key or an attribute's name",
		},
		{
			// The pass rewrites an address in a comment. One in a string's
			// own text it cannot tell from the text.
			name: "a short secret in an instance key shows outside a comment", address: `terraform_data.x["zq7"]`,
			sensitive: map[string]any{"s": "zq7"},
			after:     map[string]any{"input": "see\nterraform_data.x[\"zq7\"]"},
			text:      "\n  # terraform_data.x[\"zq7\"] will be created\n  + resource \"terraform_data\" \"x\" {\n      + input = <<-EOT\n            see\n            terraform_data.x[\"zq7\"]\n        EOT\n    }\n",
			want:      "the mask replaced a value",
		},
		{
			name: "a heredoc never ends", address: "terraform_data.x",
			after: map[string]any{"input": "a\nb"},
			text:  head + "      + input = <<-EOT\n            a\n            b\n    }\n",
			want:  "does not have the shape",
		},
		{
			name: "a hidden list never closes", address: "terraform_data.x",
			sensitive: map[string]any{"s": "zq7"},
			after:     map[string]any{"mode": []any{"zq7"}},
			text:      head + "      + mode = [\n          + \"zq7\",\n    }\n",
			want:      "does not have the shape",
		},
		{
			name: "a hidden attribute in a form the pass does not read", address: "terraform_data.x",
			sensitive: map[string]any{"s": "zq7"},
			after:     map[string]any{"mode": "zq7"},
			text:      head + "      + mode: \"zq7\"\n    }\n",
			want:      "the mask replaced a value",
		},
		{
			name: "the text is not UTF-8", address: "terraform_data.x",
			after: map[string]any{"input": "plain"},
			text:  head + "      + input = \"\xff\"\n    }\n",
			want:  "not UTF-8",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := showJSON(t, tc.address, tc.sensitive, tc.after)
			m := New(nil)
			doc, err := m.Plan(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.PlanText(raw, doc, []byte(tc.text))
			if err == nil || got != "" || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("PlanText = %q, %v; want an error that holds %q", got, err, tc.want)
			}
			for name, v := range tc.sensitive {
				if s, ok := v.(string); ok && strings.Contains(err.Error(), s) {
					t.Errorf("the error quotes the value of %s", name)
				}
			}
		})
	}
	t.Run("a text of another plan", func(t *testing.T) {
		m, raw, _, text := textFixture(t, "sg")
		other, _, _, _ := textFixture(t, "plain")
		doc, err := other.Plan(readFile(t, filepath.Join("testdata", "text", "plain.json")))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := m.PlanText(raw, doc, []byte(text)); err == nil || got != "" {
			t.Fatalf("PlanText = %q, %v; want an error", got, err)
		}
	})
	t.Run("a text over the limit", func(t *testing.T) {
		m, raw, doc, _ := textFixture(t, "sg")
		if got, err := m.PlanText(raw, doc, make([]byte, MaxPlanText+1)); err == nil || got != "" {
			t.Fatalf("PlanText = %q, %v; want an error", got, err)
		}
	})
}

// PlanText returns no text of a plan that imports by a resource's
// identity: OpenTofu prints the identity, and the masked document does
// not hold it. The plan's document names it under change.importing, and
// OpenTofu 1.13 writes it in one of two comments, whose words are the
// format strings of its binary. A terraform_data has no identity, so no
// recording holds one, and what stands after the words here is a guess.
// Each case has one sign alone.
func TestPlanTextRefusesAnIdentityImport(t *testing.T) {
	const identity = "canary-identity-91c4"
	const body = "  + resource \"terraform_data\" \"x\" {\n      + input = \"plain\"\n    }\n"
	plain := showJSON(t, "terraform_data.x", nil, map[string]any{"input": "plain"})
	var plan map[string]any
	if err := json.Unmarshal(plain, &plan); err != nil {
		t.Fatal(err)
	}
	change := plan["resource_changes"].([]any)[0].(map[string]any)["change"].(map[string]any)
	change["importing"] = map[string]any{"identity": map[string]any{"id": identity}}
	named, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		text string
	}{
		{"the comment under a change", plain, "\n  # terraform_data.x will be created\n  # (imported using resource identity: {\"id\":\"" + identity + "\"})\n" + body},
		{"the comment of an import alone", plain, "\n  # terraform_data.x will be imported\n  # imported using resource identity \"" + identity + "\"\n" + body},
		{"the document alone", named, "\n  # terraform_data.x will be created\n" + body},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New(nil)
			doc, err := m.Plan(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.PlanText(tc.raw, doc, []byte(tc.text))
			if err == nil || got != "" || !strings.Contains(err.Error(), "imports by a resource's identity") {
				t.Fatalf("PlanText = %q, %v; want the text refused for the identity", got, err)
			}
			if strings.Contains(err.Error(), identity) {
				t.Error("the error quotes the identity")
			}
		})
	}
	// The same plan and text without a sign of an identity pass.
	m := New(nil)
	doc, err := m.Plan(plain)
	if err != nil {
		t.Fatal(err)
	}
	text := "\n  # terraform_data.x will be created\n" + body
	if got, err := m.PlanText(plain, doc, []byte(text)); err != nil || got != text {
		t.Errorf("PlanText = %q, %v; want the text as it is", got, err)
	}
}

// The pass reads the shapes OpenTofu gives a value. It hides the whole of
// an attribute whose value the line sweep cannot hide as the document
// does, and nothing after it, keeps the note that a hidden value forces a
// replace, leaves a heredoc's own lines unread, and writes out a
// character a terminal would act on. A name alone hides nothing.
func TestPlanTextShapes(t *testing.T) {
	const head = "\n  # terraform_data.x will be created\n  + resource \"terraform_data\" \"x\" {\n"
	// pin is a secret too short to sweep out of a line, so it hides the
	// attribute it is the whole value of.
	pin := map[string]any{"s": "zq7"}
	for _, tc := range []struct {
		name        string
		address     string
		after       map[string]any
		text, want  string
		sensitive   map[string]any
		environment []string
	}{
		{
			name: "a short secret as an instance key, in the comments that quote it", address: `terraform_data.x["zq7"]`,
			sensitive: pin,
			after:     map[string]any{"input": "plain"},
			text:      "\n  # terraform_data.x[\"zq7\"] will be created\n  # (because key [\"zq7\"] is not in for_each map)\n  + resource \"terraform_data\" \"x\" {\n      + input = \"plain\"\n    }\n",
			want:      "\n  # terraform_data.x[\"(sensitive)\"] will be created\n  # (because key [\"(sensitive)\"] is not in for_each map)\n  + resource \"terraform_data\" \"x\" {\n      + input = \"plain\"\n    }\n",
		},
		{
			name:      "a secret of several lines in a heredoc, with a line that looks like its end",
			sensitive: map[string]any{"s": "EOT\n}\n\nlast-line-of-the-secret"},
			after:     map[string]any{"script": "EOT\n}\n\nlast-line-of-the-secret", "next": "kept"},
			text:      head + "      + next   = \"kept\"\n      + script = <<-EOT\n            EOT\n            }\n\n            last-line-of-the-secret\n        EOT\n    }\n",
			want:      head + "      + next   = \"kept\"\n      + script = (sensitive)\n    }\n",
		},
		{
			// A sensitive object's key is a secret too. Here it is a key
			// inside a block, so the block is what hides it.
			name:      "a list, a block, and a labeled block",
			sensitive: map[string]any{"s": map[string]any{"zq": "zq7"}},
			after:     map[string]any{"rule": []any{map[string]any{"zq": "value-in-a-block"}}, "modes": []any{"zq7"}, "next": "kept"},
			text:      head + "      + modes = [\n          + \"zq7\",\n        ] # forces replacement\n      + next  = \"kept\"\n\n      + rule {\n          + zq = \"value-in-a-block\"\n        }\n      + rule \"label\" {\n          + zq = \"value-in-a-block\"\n        }\n    }\n",
			want:      head + "      + modes = (sensitive) # forces replacement\n      + next  = \"kept\"\n\n      + rule = (sensitive)\n      + rule = (sensitive)\n    }\n",
		},
		{
			name:      "what OpenTofu hides itself stays as OpenTofu wrote it",
			sensitive: pin,
			after:     map[string]any{"mode": "zq7", "next": "kept"},
			text:      head + "      + mode = \"zq7\"\n      + mode = (sensitive value)\n      ~ mode = (write-only attribute)\n      + mode = (known after apply)\n      - mode = (sensitive value) -> null # forces replacement\n      + next = \"kept\"\n    }\n",
			want:      head + "      + mode = (sensitive)\n      + mode = (sensitive value)\n      ~ mode = (write-only attribute)\n      + mode = (known after apply)\n      - mode = (sensitive value) -> null # forces replacement\n      + next = \"kept\"\n    }\n",
		},
		{
			name:      "a heredoc's lines name no attribute",
			sensitive: pin,
			after:     map[string]any{"mode": "zq7", "script": "mode = not-an-attribute\nmode {\n"},
			text:      head + "      + mode   = \"zq7\"\n      + script = <<-EOT\n            mode = not-an-attribute\n            mode {\n        EOT\n    }\n",
			want:      head + "      + mode   = (sensitive)\n      + script = <<-EOT\n            mode = not-an-attribute\n            mode {\n        EOT\n    }\n",
		},
		{
			name:      "a value changes its type across a hidden attribute",
			sensitive: pin,
			after:     map[string]any{"mode": "zq7", "next": "kept"},
			text:      head + "      ~ mode = {\n          - a = \"value-before\"\n        } -> <<-EOT\n            zq7\n            more\n        EOT\n      + next = \"kept\"\n    }\n",
			want:      head + "      ~ mode = (sensitive)\n      + next = \"kept\"\n    }\n",
		},
		{
			// The text asks only what the document hides, not what a name
			// says: here the document shows both values.
			name:  "a name hides nothing the document shows",
			after: map[string]any{"max_token_ttl": json.Number("3600"), "note": "password = hunter2-is-not-hidden"},
			text:  head + "      + max_token_ttl = 3600\n      + note          = \"password = hunter2-is-not-hidden\"\n    }\n",
			want:  head + "      + max_token_ttl = 3600\n      + note          = \"password = hunter2-is-not-hidden\"\n    }\n",
		},
		{
			name:  "a character a terminal acts on",
			after: map[string]any{"script": "a\n\x1b[2Jb\u202e\n"},
			text:  head + "      + script = <<-EOT\n            a\n            \x1b[2Jb\u202e\n        EOT\n    }\n",
			want:  head + "      + script = <<-EOT\n            a\n            \\x1b[2Jb\\u202e\n        EOT\n    }\n",
		},
		{
			name:        "a secret of the environment in a line of a heredoc",
			environment: []string{"environment-value-1"},
			after:       map[string]any{"script": "a\nuse environment-value-1 here\n"},
			text:        head + "      + script = <<-EOT\n            a\n            use environment-value-1 here\n        EOT\n    }\n",
			want:        head + "      + script = (sensitive)\n    }\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := showJSON(t, cmp.Or(tc.address, "terraform_data.x"), tc.sensitive, tc.after)
			m := New(tc.environment)
			doc, err := m.Plan(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.PlanText(raw, doc, []byte(tc.text))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("PlanText:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

// PlanText has no rule of its own for what to hide: it follows the
// document. Whatever rule made the document hide a value, the text hides
// the attribute that holds it, and a value the document shows, the text
// shows.
func TestPlanTextFollowsTheDocument(t *testing.T) {
	const text = "\n  # terraform_data.x will be created\n  + resource \"terraform_data\" \"x\" {\n      + input = {\n          + first  = \"one\"\n          + second = {\n              + inner = \"two\"\n            }\n          + third  = \"three\"\n        }\n    }\n"
	raw := showJSON(t, "terraform_data.x", nil, map[string]any{"input": map[string]any{"first": "one", "second": map[string]any{"inner": "two"}, "third": "three"}})
	m := New(nil)
	doc, err := m.Plan(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.PlanText(raw, doc, []byte(text))
	if err != nil || got != text {
		t.Fatalf("PlanText = %v, and changed a text whose document hides nothing:\n%s", err, got)
	}
	// Another rule of the document's hides two values.
	input := doc.ResourceChanges[0].Change.After.(map[string]any)["input"].(map[string]any)
	input["first"], input["second"] = Sensitive, Sensitive
	got, err = m.PlanText(raw, doc, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	const want = "\n  # terraform_data.x will be created\n  + resource \"terraform_data\" \"x\" {\n      + input = {\n          + first  = (sensitive)\n          + second = (sensitive)\n          + third  = \"three\"\n        }\n    }\n"
	if got != want {
		t.Errorf("PlanText:\n%s\nwant:\n%s", got, want)
	}
}

// The secrets of testdata/text/matrix, by kind: one of a line, one of
// several lines, and ones that hold a backslash, HTML's characters,
// control characters, a quote, and what starts a template, each long
// enough to sweep out of a longer string and, but the one of several
// lines, too short for it.
var (
	matrixLong  = []string{"mx-canary-long-5d1c0e", "mx-canary-multi-one-7f\nmx-canary-multi-two-3a\nmx-canary-multi-three-9c", `mx-canary\back-slash-2b`, "mx-canary&amp<lt>gt-6e", "mx-canary\x01ctl-\ttab-8d", `mx-canary"quote-4f`, "mx-canary-${tmpl}-77aa", "mx-canary-%{pct}-55bb"}
	matrixShort = []string{"zq7", `z\q`, "a&b", "c\x01d", `q"r`, "a${b", "c%{d"}
)

// shows returns the form in which text holds one of the secrets, "" when
// it holds none. It knows nothing of how PlanText works: it lists the
// ways OpenTofu and Go write a string: as it is, as %q and JSON quote it,
// and as HCL quotes it, which is how OpenTofu writes an instance key in an
// address. A long secret may be nowhere, whole or as one of its lines. A
// short one may not stand between quotes; the masked plan, too, shows one
// inside a longer string.
func shows(text string, long, short []string) string {
	forms := func(s string) []string {
		q := strconv.Quote(s)
		j, _ := json.Marshal(s)
		var plain bytes.Buffer
		enc := json.NewEncoder(&plain)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s)
		h := hclwrite.TokensForValue(cty.StringVal(s)).Bytes()
		return []string{s, q[1 : len(q)-1], string(j[1 : len(j)-1]), strings.Trim(strings.TrimSpace(plain.String()), `"`), string(h[1 : len(h)-1]), escapeControls(s)}
	}
	for _, s := range long {
		for _, piece := range append(strings.Split(s, "\n"), s) {
			for _, f := range forms(piece) {
				if strings.Contains(text, f) {
					return f
				}
			}
		}
	}
	for _, s := range short {
		for _, f := range forms(s) {
			if strings.Contains(text, `"`+f+`"`) {
				return `"` + f + `"`
			}
		}
	}
	return ""
}

// TestPlanTextMatrix masks recordings of OpenTofu 1.13.9 that print each
// kind of secret in each place the text prints a value: a whole value,
// part of a longer string, a line of a heredoc, an element of a list, a
// key of a map, a value inside a JSON text, an instance key of a resource
// and of a module in the comment that names a resource, in the reason of
// a change, and in the address a resource moved from, an import id, and
// an output. OpenTofu's text shows every one, and the masked text
// shows none.
func TestPlanTextMatrix(t *testing.T) {
	for _, name := range []string{"matrix-create", "matrix"} {
		t.Run(name, func(t *testing.T) {
			raw := readFile(t, filepath.Join("testdata", "text", name+".json"))
			text := string(readFile(t, filepath.Join("testdata", "text", name+".txt")))
			for _, s := range matrixLong {
				if shows(text, []string{s}, nil) == "" {
					t.Fatalf("the recording does not print %q, so the test proves nothing of it", s)
				}
			}
			for _, s := range matrixShort {
				if shows(text, nil, []string{s}) == "" {
					t.Fatalf("the recording does not print %q, so the test proves nothing of it", s)
				}
			}
			m := New(nil)
			doc, err := m.Plan(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.PlanText(raw, doc, []byte(text))
			if err != nil {
				t.Fatal(err)
			}
			if f := shows(got, matrixLong, matrixShort); f != "" {
				t.Errorf("the masked text holds %q:\n%s", f, got)
			}
			body, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if f := shows(string(body), matrixLong, matrixShort); f != "" {
				t.Errorf("the masked document holds %q", f)
			}
			golden := filepath.Join("testdata", "text", name+".masked.txt")
			if *updateText {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if want := string(readFile(t, golden)); got != want {
				t.Errorf("the masked text is not %s:\n%s", golden, got)
			}
		})
	}
}

// TestPlanTextRefuses masks recordings of OpenTofu 1.13.9 whose text the
// mask does not let out. An import id of several lines is several lines
// of the text, each of which could read as anything, and one that holds
// a control character is a character the text has as it is. A short
// secret inside a JSON text shows between quotes where OpenTofu prints
// the text through jsonencode, in a plan that hides it elsewhere.
func TestPlanTextRefuses(t *testing.T) {
	for name, want := range map[string]string{
		"refused-import-multi": "imports by an id that holds a control character",
		"refused-import-ctl":   "imports by an id that holds a control character",
		"refused-short-json":   "the mask replaced a value",
	} {
		t.Run(name, func(t *testing.T) {
			raw := readFile(t, filepath.Join("testdata", "text", name+".json"))
			text := readFile(t, filepath.Join("testdata", "text", name+".txt"))
			if shows(string(text), matrixLong, matrixShort) == "" {
				t.Fatal("the recording prints no secret, so the test proves nothing")
			}
			m := New(nil)
			doc, err := m.Plan(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.PlanText(raw, doc, text)
			if err == nil || got != "" || !strings.Contains(err.Error(), want) {
				t.Fatalf("PlanText = %q, %v; want an error that holds %q", got, err, want)
			}
			if f := shows(err.Error(), matrixLong, matrixShort); f != "" {
				t.Errorf("the error quotes %q", f)
			}
		})
	}
}

// The second pass reads no shape, so a line the first pass misreads drops
// the text. Each text here holds a value the sweep hid in the document,
// where the first pass does not look: under a symbol OpenTofu does not
// write, as JSON writes it in a comment, as a line of its own, as a key
// without quotes, and under a key whose value the first pass does not
// compare.
func TestPlanTextSecondPass(t *testing.T) {
	const head = "\n  # terraform_data.x will be created\n  + resource \"terraform_data\" \"x\" {\n"
	const pem = "first-line-of-the-secret\nsecond-line-of-the-secret"
	for _, tc := range []struct {
		name      string
		sensitive map[string]any
		after     map[string]any
		text      string
	}{
		{
			name:      "a short secret under a symbol the pass does not know",
			sensitive: map[string]any{"s": "a&b"},
			after:     map[string]any{"mode": "a&b"},
			text:      head + "      * mode = \"a&b\"\n    }\n",
		},
		{
			name:      "a short secret as JSON writes it, in a comment",
			sensitive: map[string]any{"s": "a&b"},
			after:     map[string]any{"mode": "a&b"},
			text:      head + "      # (because of \"a\\u0026b\")\n      + mode = \"a&b\"\n    }\n",
		},
		{
			name:      "a line of a secret of several lines, outside a heredoc",
			sensitive: map[string]any{"s": pem},
			after:     map[string]any{"script": pem},
			text:      head + "      + script = (known after apply)\n    }\nsecond-line-of-the-secret\n",
		},
		{
			name:      "a value of a JSON text, on a line of its own",
			sensitive: map[string]any{"s": "zq7"},
			after:     map[string]any{"doc": "[\"zq7\"]", "mode": "zq7"},
			text:      head + "      + doc  = (known after apply)\n      + mode = (known after apply)\n      + \"zq7\",\n    }\n",
		},
		{
			// OpenTofu writes a key that reads as a name without quotes.
			name:      "a short secret as a key without quotes, under a symbol the pass does not know",
			sensitive: map[string]any{"s": "zq7"},
			after:     map[string]any{"tags": map[string]any{"zq7": "v"}},
			text:      head + "      * tags = {\n          * zq7 = \"v\"\n        }\n    }\n",
		},
		{
			name:      "a short secret as a key without quotes, on a line of its own",
			sensitive: map[string]any{"s": "zq7"},
			after:     map[string]any{"tags": map[string]any{"zq7": "v"}},
			text:      head + "      + tags = (known after apply)\n    }\n  zq7 = \"v\"\n",
		},
		{
			// The pass hides the map and does not compare what the key
			// holds, which is a secret all the same.
			name:      "a value under a key the sweep rewrote",
			sensitive: map[string]any{"s": "zq7", "p": "a&b"},
			after:     map[string]any{"tags": map[string]any{"zq7": map[string]any{"pin": "a&b"}}},
			text:      head + "      + tags = (known after apply)\n    }\n      * pin = \"a&b\"\n",
		},
		{
			name:      "a key under a key the sweep rewrote",
			sensitive: map[string]any{"s": "zq7", "p": "a&b"},
			after:     map[string]any{"tags": map[string]any{"zq7": map[string]any{"a&b": "v"}}},
			text:      head + "      + tags = (known after apply)\n    }\n      * \"a&b\" = \"v\"\n",
		},
		{
			// Two keys the document writes as one: the pass compares the
			// value of one of them, and which one is not fixed.
			name:      "a value under a key that the document has once for two",
			sensitive: map[string]any{"s": "sk-canary-key-one-11", "t": "sk-canary-key-two-22", "p": "a&b"},
			after:     map[string]any{"tags": map[string]any{"sk-canary-key-one-11": []any{"a&b"}, "sk-canary-key-two-22": []any{"plain"}}},
			text:      head + "      + tags = (known after apply)\n    }\n      * \"a&b\",\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := showJSON(t, "terraform_data.x", tc.sensitive, tc.after)
			m := New(nil)
			doc, err := m.Plan(raw)
			if err != nil {
				t.Fatal(err)
			}
			// The pass reads a map in no fixed order, so each case runs
			// often enough to take every order.
			for range 32 {
				got, err := m.PlanText(raw, doc, []byte(tc.text))
				if err == nil || got != "" || !strings.Contains(err.Error(), "the mask replaced a value") {
					t.Fatalf("PlanText = %q, %v; want the text refused for a value it shows", got, err)
				}
			}
		})
	}
}
