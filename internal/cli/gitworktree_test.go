package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitRun runs git in dir with a fixed identity and no global config.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRepo makes a repository at dir with one commit of stack/main.tf,
// and returns the commit.
func gitRepo(t *testing.T, dir, text string) string {
	t.Helper()
	write(t, filepath.Join(dir, "stack", "main.tf"), text)
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-qm", "first")
	return gitRun(t, dir, "rev-parse", "HEAD")
}

// When git refuses a work tree, the reason names what git said, such as a
// work tree another user owns.
func TestOpenGitTreeSaysWhatGitSaid(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "git"), "#!/bin/sh\n"+
		"echo \"fatal: detected dubious ownership in repository at '/srv/infra'\" >&2\n"+
		"echo 'To add an exception for this directory, call:' >&2\n"+
		"echo >&2\n"+
		"printf '\\tgit config --global --add safe.directory /srv/infra\\n' >&2\n"+
		"exit 128\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	_, why := openGitTree(t.Context(), "/srv/infra/network")
	want := "/srv/infra/network is not in a Git work tree that git will read: fatal: detected dubious ownership in repository at '/srv/infra' " +
		"To add an exception for this directory, call: git config --global --add safe.directory /srv/infra"
	if why != want {
		t.Fatalf("why %q, want %q", why, want)
	}
}
