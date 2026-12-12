package tofu

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// Run in a container with its default seccomp profile to exercise denial.
func TestDevNamespaceFallback(t *testing.T) {
	scratch, err := os.MkdirTemp("", "dev.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(scratch)
	opts := Options{Binary: fakeTofu(t, "marks"), PluginCache: t.TempDir(), ScratchRoot: scratch, Timeout: time.Minute, ApplyTimeout: time.Minute, MaxOutput: 1 << 20}
	ctx := context.Background()
	r, err := New(ctx, opts)
	if err == nil {
		r.Close()
		t.Skip("host permits namespaces")
	}
	if !errors.Is(err, ErrNamespaces) {
		t.Fatal(err)
	}
	t.Logf("team runner refused: %v", err)
	opts.Dev = true
	r, err = New(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Enforcement().NamespaceOff == "" || r.Enforcement().Seccomp {
		t.Fatalf("missing fallback enforcement: %+v", r.Enforcement())
	}
	p, err := r.Plan(ctx, fakeStack())
	if err != nil {
		t.Fatal(err)
	}
	if string(p.File) != "saved" {
		t.Fatalf("saved plan = %q", p.File)
	}
	if _, err := r.Apply(ctx, fakeStack(), p.File); err != nil {
		t.Fatal(err)
	}
}
