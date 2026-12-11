package forge_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/forge/forgetest"
)

// labelHost is a stand-in with the label calls the tests make of it.
type labelHost interface {
	writeHost
	LabelRequest(projectID int, number int64, names ...string)
	RequestLabels(projectID int, number int64) []string
	AddLabel(projectID int, l forgetest.Label)
	Labels(projectID int) []forgetest.Label
}

var (
	labelChanges = forge.Label{Name: "writ: changes", Color: "1d76db", Description: "Writ: a plan creates, updates, or replaces a resource"}
	labelDestroy = forge.Label{Name: "writ: destroy", Color: "d93f0b", Description: "Writ: a plan destroys or replaces a resource"}
	labelNone    = forge.Label{Name: "writ: no-changes", Color: "0e8a16", Description: "Writ: every stack's plan changes nothing"}
)

// SetLabels adds what is missing, creates a label the project lacks with
// its color and description, removes the Writ labels that no longer
// hold, and leaves every other label alone.
func TestWriterSetLabels(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.host.(labelHost)
			h.AddProject(4242, "acme/infra", "main")
			h.SetWriteToken(writeToken)
			w := tc.writer(writeToken)
			color := func(c string) string {
				if tc.name == "gitlab" {
					return "#" + c
				}
				return c
			}
			// An admin made writ: destroy already, with another color.
			h.AddLabel(4242, forgetest.Label{Name: "writ: destroy", Color: color("000000")})
			h.LabelRequest(4242, 42, "writ-merge-anyway", "kind:network", "writ: no-changes", "writ:changes")

			if err := w.SetLabels(ctx, "4242", 42, "writ: ", []forge.Label{labelChanges, labelDestroy}); err != nil {
				t.Fatal(err)
			}
			want := []string{"kind:network", "writ-merge-anyway", "writ: changes", "writ: destroy", "writ:changes"}
			if got := h.RequestLabels(4242, 42); !slices.Equal(got, want) {
				t.Fatalf("labels\n got %q\nwant %q", got, want)
			}
			wantDefs := []forgetest.Label{
				{Name: "writ: destroy", Color: color("000000")},
				{Name: "writ: changes", Color: color("1d76db"), Description: labelChanges.Description},
			}
			if got := h.Labels(4242); !slices.Equal(got, wantDefs) {
				t.Fatalf("project labels\n got %+v\nwant %+v", got, wantDefs)
			}

			// The same labels again only read.
			h.Calls()
			if err := w.SetLabels(ctx, "4242", 42, "writ: ", []forge.Label{labelDestroy, labelChanges}); err != nil {
				t.Fatal(err)
			}
			for _, c := range h.Calls() {
				if !strings.HasPrefix(c, "GET ") {
					t.Errorf("labels the merge request has already were written again: %s", c)
				}
			}

			// A plan again that changes nothing.
			if err := w.SetLabels(ctx, "4242", 42, "writ: ", []forge.Label{labelNone}); err != nil {
				t.Fatal(err)
			}
			want = []string{"kind:network", "writ-merge-anyway", "writ: no-changes", "writ:changes"}
			if got := h.RequestLabels(4242, 42); !slices.Equal(got, want) {
				t.Fatalf("labels after a plan with no changes\n got %q\nwant %q", got, want)
			}

			// No Writ label holds: only Writ's are removed.
			if err := w.SetLabels(ctx, "4242", 42, "writ: ", nil); err != nil {
				t.Fatal(err)
			}
			want = []string{"kind:network", "writ-merge-anyway", "writ:changes"}
			if got := h.RequestLabels(4242, 42); !slices.Equal(got, want) {
				t.Fatalf("labels after none hold\n got %q\nwant %q", got, want)
			}

			for _, bad := range []struct {
				prefix string
				want   []forge.Label
			}{{"", nil}, {"writ: ", []forge.Label{{Name: "kind:network"}}}, {"writ: ", []forge.Label{{Name: "writ: a,b"}}}} {
				if err := w.SetLabels(ctx, "4242", 42, bad.prefix, bad.want); err == nil {
					t.Errorf("SetLabels(%q, %+v) took a label it must refuse", bad.prefix, bad.want)
				}
			}
		})
	}
}

// A failed write is an error SetLabels returns, retryable for a 502 and
// not for a token that may not write.
func TestWriterSetLabelsFailures(t *testing.T) {
	ctx := context.Background()
	for _, tc := range writers(t) {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.host.(labelHost)
			h.AddProject(4242, "acme/infra", "main")
			h.SetWriteToken(writeToken)

			h.FailWrites(1, 502)
			err := tc.writer(writeToken).SetLabels(ctx, "4242", 42, "writ: ", []forge.Label{labelChanges})
			if err == nil || !forge.Retryable(err) || !strings.Contains(err.Error(), "502") {
				t.Errorf("a 502: %v, retryable %v", err, forge.Retryable(err))
			}
			read := "glpat-read"
			if tc.name == "github" {
				read = ghToken
			}
			err = tc.writer(read).SetLabels(ctx, "4242", 42, "writ: ", []forge.Label{labelChanges})
			if err == nil || forge.Retryable(err) || !strings.Contains(err.Error(), "the token needs") {
				t.Errorf("the read token: %v", err)
			}
			if got := h.RequestLabels(4242, 42); len(got) != 0 {
				t.Errorf("labels %q after failed writes", got)
			}
		})
	}
}
