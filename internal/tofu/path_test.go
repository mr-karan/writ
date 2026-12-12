package tofu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryPathAfterRename(t *testing.T) {
	parent := t.TempDir()
	before, after := filepath.Join(parent, "before"), filepath.Join(parent, "after")
	if err := os.Mkdir(before, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(before)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.Rename(before, after); err != nil {
		t.Fatal(err)
	}
	got, err := directoryPath(f)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(after)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("open directory is at %q, want %q", got, want)
	}
}
