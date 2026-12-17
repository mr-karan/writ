package ui_test

import (
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control/controltest"
)

// A plan rejected before Writ removed plan review still opens, and offers
// no apply.
func TestRejectedPlanPage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.plan(nil)
	raw := controltest.Raw(t, f.loc)
	if _, err := raw.ExecContext(t.Context(), "UPDATE plans SET status = 'rejected' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	b := f.browser()
	b.signIn("/ui/")
	page := b.get("/ui/plans/" + id)
	if page.status != 200 {
		t.Fatalf("plan page status = %d, want 200", page.status)
	}
	checkPage(t, page, "")
	if strings.Contains(page.body, "/plans/"+id+"/apply") {
		t.Error("plan page offers apply for a rejected plan")
	}
}
