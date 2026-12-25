package control_test

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
)

// Changes counts a write by the time it returns, and leaves out the rows
// that every request writes.
func TestChanges(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		n := s.Changes()
		if err := s.Audit(ctx, control.Entry{At: time.Now(), Kind: "request", Decision: control.Allowed}); err != nil {
			t.Fatal(err)
		}
		if got := s.Changes(); got != n {
			t.Errorf("an audit row counts as %d changes", got-n)
		}
		if _, err := s.ReplaceIndex(ctx, control.IndexWrite{Env: "prod", Stack: "app", Backend: control.BackendHTTP, Version: 1, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if got := s.Changes(); got == n {
			t.Error("a new state index counts as no change")
		}
	})
}

// A statement that writes goes through a transaction or ExecContext, which
// Changes counts. The one exception is a session's last use.
func TestWritesAreCounted(t *testing.T) {
	t.Parallel()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	write := regexp.MustCompile("db\\.Query(Row)?Context\\(ctx,\\s*[`\"]\\s*(INSERT|UPDATE|DELETE|WITH)[^`\"]{0,40}")
	var found []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range write.FindAllString(string(b), -1) {
			found = append(found, f.Name()+": "+m)
		}
	}
	if len(found) != 1 || !strings.Contains(found[0], "UPDATE sessions SET last_seen_at") {
		t.Errorf("queries outside a transaction that write: %q", found)
	}
}
