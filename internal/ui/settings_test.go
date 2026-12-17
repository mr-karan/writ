package ui_test

import (
	"strings"
	"testing"
)

// The settings page writes the retention periods as it writes the other
// lifetimes, 720h and not 720h0m0s.
func TestSettingsRetentionReadsShort(t *testing.T) {
	t.Parallel()
	f := auditUIFixture(t)
	root := signInGroup(f, "9009", "root", "acme/admins")
	p := root.get("/ui/settings")
	if p.status != 200 {
		t.Fatalf("settings: %d", p.status)
	}
	// A plan is spent for 90 days by default, a duration of 2160h0m0s.
	if body := text(p.doc); !strings.Contains(body, "Spent plans kept90 days") || strings.Contains(body, "m0s") || !strings.Contains(body, "16 MiB") {
		t.Errorf("settings do not write the retention in days and body limit in MiB: %s", body)
	}
}
