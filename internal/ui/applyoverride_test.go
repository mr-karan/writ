package ui_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

func TestApplyOverrideForm(t *testing.T) {
	for _, tc := range []struct {
		name, ops string
		override  bool
	}{
		{"apply grant only", `["apply"]`, false},
		{"apply and override grants", `["apply", "override"]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "override.rego"), []byte(`package main

import rego.v1

deny contains "maintenance window" if input.writ.decision == "apply"
`), 0o600); err != nil {
				t.Fatal(err)
			}
			f := newFixtureOn(t, controltest.Default(), fmt.Sprintf(`
policy {
  set "maintenance" {
    dir = %q
    level = "overridable"
  }
}
`, dir)+`
grant {
  teams = ["platform"]
  stacks = ["network"]
  envs = ["prod"]
  can = `+tc.ops+`
  risks = ["create", "replace"]
}
`)
			id := f.planMain()
			path := "/ui/plans/" + id
			b := f.browser()
			b.signIn(path)
			if p := b.post(path+"/approve", url.Values{}, "same-origin"); p.status != http.StatusOK {
				t.Fatalf("approve: %d %s", p.status, p.body)
			}
			page := b.get(path)
			api := b.get(path + "?as=json")
			var doc server.RemotePlan
			if err := json.Unmarshal([]byte(api.body), &doc); err != nil || doc.Plan == nil || doc.Plan.ApplyVerdict == nil {
				t.Fatalf("plan JSON: %s", api.body)
			}
			v := doc.Plan.ApplyVerdict
			if v.Reason != server.ApplyPolicyDenied || v.CanOverride != tc.override || !strings.Contains(text(page.doc), v.Sentence) {
				t.Fatalf("plan page and verdict disagree: %+v", v)
			}
			form := first(page.doc, func(n *html.Node) bool {
				action, _ := attr(n, "action")
				return n.Data == "form" && action == path+"/apply"
			})
			if (form != nil) != tc.override {
				t.Fatalf("override form present = %t, want %t", form != nil, tc.override)
			}
			if !tc.override {
				return
			}
			input := first(form, func(n *html.Node) bool {
				name, _ := attr(n, "name")
				_, required := attr(n, "required")
				minimum, _ := attr(n, "minlength")
				maximum, _ := attr(n, "maxlength")
				return n.Data == "textarea" && name == "override" && required && minimum == "10" && maximum == "500"
			})
			if input == nil || !strings.Contains(text(form), "Apply with override") {
				t.Fatal("the form lacks its required reason field or submit button")
			}
			if refused := b.post(path+"/apply", url.Values{"override": {"short"}}, "same-origin"); refused.status != http.StatusBadRequest {
				t.Fatalf("short reason returned %d", refused.status)
			}
			const reason = "Emergency maintenance <OPS-123>"
			b.follow = false
			run := b.post(path+"/apply", url.Values{"override": {reason}}, "same-origin")
			if run.status != http.StatusSeeOther || !strings.HasPrefix(run.header.Get("Location"), "/ui/runs/") {
				t.Fatalf("apply with override returned %d %s", run.status, run.body)
			}
			for _, target := range []string{path, run.header.Get("Location")} {
				view := b.get(target)
				if view.status != http.StatusOK || !strings.Contains(text(view.doc), reason) || strings.Contains(view.body, reason) {
					t.Fatalf("view %s did not render the escaped override reason", target)
				}
			}
		})
	}
}
