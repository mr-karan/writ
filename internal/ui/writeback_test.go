package ui_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// TestSettingsShowsWriteBack holds the Settings page's forge with a
// write_token_file to its write-back counts and last error, with no
// token or path on it.
func TestSettingsShowsWriteBack(t *testing.T) {
	t.Parallel()
	const token = "github_pat_UI_WRITE_TOKEN_SECRET"
	tokFile := filepath.Join(t.TempDir(), "github_write")
	if err := os.WriteFile(tokFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFixtureOn(t, controltest.Default(), fmt.Sprintf(`
forge "gh" {
  kind             = "github"
  read_token_file  = %q
  write_token_file = %q
}
`, tokFile, tokFile))
	err := f.store.RecordNotification(context.Background(), control.NotificationResult{Name: "write-back/gh", Event: "comment", Failed: 1,
		Err: "comment on pull request 42: the forge answered 502; the forge failed", At: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	b := f.browser()
	b.signIn("/ui/")
	p := b.get("/ui/settings")
	if p.status != http.StatusOK {
		t.Fatalf("settings: %d", p.status)
	}
	page := strings.Join(strings.Fields(text(p.doc)), " ")
	for _, want := range []string{
		"gh github https://github.com posts plans back: 0 sent, 1 failed failed comment on pull request 42: the forge answered 502; the forge failed",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the Settings page lacks %q:\n%s", want, page)
		}
	}
	if n := strings.Count(page, "posts plans back"); n != 1 {
		t.Errorf("%d forges post plans back, want only gh", n)
	}
	for _, secret := range []string{token, tokFile, "github_write"} {
		if strings.Contains(string(p.body), secret) {
			t.Errorf("the Settings page holds %q", secret)
		}
	}
}
