package ui

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/server"
)

// The plan page of a live plan offers a Reject form beside Approve, which
// posts a required reason to /ui/plans/{id}/reject. A rejected plan shows
// its stamp, who rejected it and why, and offers neither form.
func TestRejectOnPlanPage(t *testing.T) {
	a, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: a, now: time.Now}
	if u.tmpl, err = parseTemplates(u); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	const why = "the subnet overlaps the VPN range"
	for _, tc := range []struct {
		name      string
		status    string
		author    string
		rejection *server.RejectionInfo
		form      bool
		want      []string
	}{
		{"pending, by another", "pending", "gitlab/user/1001", nil, true, []string{"Reject this plan", "Approve this plan"}},
		{"approved, by another", "approved", "gitlab/user/1001", nil, true, []string{"Reject this plan"}},
		{"pending, by the reader", "pending", "gitlab/user/2002", nil, true, []string{"Reject this plan", "You made this plan"}},
		{"rejected", "rejected", "gitlab/user/1001", &server.RejectionInfo{Person: "gitlab/user/3003", Display: "carol", Reason: why}, false,
			[]string{"Rejected by carol : " + why, "It can no longer be approved or applied.", "Approve failed rejected", "Apply void"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := server.PlanInfo{ID: id, Ref: "ref1", Env: "prod", Status: tc.status, Stacks: []server.PlanStack{{Stack: "app"}}, Origin: json.RawMessage(`{}`),
				Author: server.Principal{Person: tc.author, Display: "alice"}, Source: server.PlanSourceInfo{Kind: server.SourceCommit},
				Approvals: server.PlanApprovals{Need: 1, Rules: []int{1}}, Rejection: tc.rejection}
			var b bytes.Buffer
			if err := u.tmpl.ExecuteTemplate(&b, "plan", &page{Session: &server.Session{Person: "gitlab/user/2002", Display: "bob"}, Data: newPlanView(&p, "", 1)}); err != nil {
				t.Fatal(err)
			}
			root, err := html.Parse(bytes.NewReader(b.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			var words strings.Builder
			walk(root, func(n *html.Node) {
				if n.Type == html.TextNode {
					words.WriteString(n.Data + " ")
				}
			})
			all := strings.Join(strings.Fields(words.String()), " ")
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("the page lacks %q:\n%s", w, all)
				}
			}
			var form, reason, stamp bool
			walk(root, func(n *html.Node) {
				if action := attrOf(n, "action"); n.Data == "form" && action == "/ui/plans/"+id+"/reject" {
					method := attrOf(n, "method")
					form = method == "post"
				}
				if name := attrOf(n, "name"); n.Data == "textarea" && name == "reason" {
					required := slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "required" })
					minlength := attrOf(n, "minlength")
					maxlength := attrOf(n, "maxlength")
					reason = required && minlength == "10" && maxlength == "500"
				}
				if class := attrOf(n, "class"); strings.Contains(class, "status-rejected") && strings.Contains(class, "stamp-void") {
					stamp = true
				}
			})
			if form != tc.form || reason != tc.form {
				t.Errorf("the reject form: %v, its reason field required within 10 to 500: %v; want %v", form, reason, tc.form)
			}
			if stamp != (tc.status == "rejected") {
				t.Errorf("the rejected stamp shows: %v", stamp)
			}
			if tc.status == "rejected" && strings.Contains(all, "Reject this plan") {
				t.Error("a rejected plan offers a rejection")
			}
		})
	}
}

// walk calls fn on n and each node below it.
func walk(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}
