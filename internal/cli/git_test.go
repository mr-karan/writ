package cli

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A process git starts can hold git's stdout open after git exits or is
// killed. git.output returns soon after git ends, not when that process
// does.
func TestGitReturnsWhileAChildHoldsStdout(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	write(t, filepath.Join(dir, "git"), "#!/bin/sh\nsleep 30 &\necho $! > "+pidFile+"\necho out\nexec sleep 30\n")
	if err := os.Chmod(filepath.Join(dir, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	_, err := gitOutput(ctx, t.TempDir(), "rev-parse", "--show-toplevel")
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("git took %s", took)
	}
	if err == nil {
		t.Fatal("a git that was killed succeeded")
	}
}
