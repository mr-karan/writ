//go:build linux

package tofu

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLockedProviders(t *testing.T) {
	lock, err := os.ReadFile("testdata/lock.hcl")
	if err != nil {
		t.Fatal(err)
	}
	got, err := LockedProviders(lock)
	if err != nil {
		t.Fatal(err)
	}
	want := []Provider{
		{Source: "registry.opentofu.org/hashicorp/local", Version: "2.9.1"},
		{Source: "registry.opentofu.org/hashicorp/random", Version: "3.9.1"},
		{Source: "registry.opentofu.org/hashicorp/tls", Version: "4.4.2"},
	}
	for i := range got {
		if !slices.ContainsFunc(got[i].Hashes, func(h string) bool { return strings.HasPrefix(h, "zh:") && len(h) == 67 }) {
			t.Errorf("%s: hashes %v, want the zh: hashes of its archives", got[i].Source, got[i].Hashes)
		}
		got[i].Hashes = nil
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LockedProviders = %v, want %v", got, want)
	}
	for name, bad := range map[string]string{
		"a source that would break out of a string": `provider "registry.opentofu.org/x/y\" }\nresource \"z" { version = "1.0.0" }`,
		"a version that is an expression":           `provider "registry.opentofu.org/x/y" { version = "1.0.0\"} p = {" }`,
		"no version":                                `provider "registry.opentofu.org/x/y" {}`,
		"two labels":                                `provider "registry.opentofu.org/x/y" "z" { version = "1.0.0" }`,
		"a hash that is an expression":              "provider \"registry.opentofu.org/x/y\" {\n  version = \"1.0.0\"\n  hashes = [var.h]\n}",
	} {
		if _, err := LockedProviders([]byte(bad)); err == nil {
			t.Errorf("%s: LockedProviders accepted %q", name, bad)
		}
	}
}

func TestFill(t *testing.T) {
	cache := t.TempDir()
	bin := fakeTofu(t, "fill")
	r := newRunner(t, bin, cache, t.TempDir(), time.Minute, 1<<20)
	old := filepath.Join(cache, "registry.opentofu.org")
	if err := os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(old, 0o777); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(old, "terraform-provider-x")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.ReadFile("testdata/lock.hcl")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Fill(context.Background(), lock, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(lock) {
		t.Fatalf("Fill returned a lock with hashes for every provider changed:\n%s", got)
	}
	b, err := os.ReadFile(filepath.Join(cache, "seen"))
	if err != nil {
		t.Fatal(err)
	}
	want := `terraform {
  required_providers {
    p0 = { source = "registry.opentofu.org/hashicorp/local", version = "2.9.1" }
    p1 = { source = "registry.opentofu.org/hashicorp/random", version = "3.9.1" }
    p2 = { source = "registry.opentofu.org/hashicorp/tls", version = "4.4.2" }
  }
}
init -input=false -lockfile=readonly -backend=false -no-color
`
	if string(b) != want {
		t.Fatalf("tofu was asked to init:\n%s\nwant:\n%s", b, want)
	}
	for p, mode := range map[string]os.FileMode{
		cache:                        0o755,
		old:                          0o755,
		exe:                          0o755,
		filepath.Join(cache, "seen"): 0o644,
	} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != mode {
			t.Errorf("%s has mode %v after Fill, want %v", strings.TrimPrefix(p, cache), st.Mode().Perm(), mode)
		}
	}
}

func TestFillRecordsHashes(t *testing.T) {
	tfLock, err := os.ReadFile("testdata/terraform.lock.hcl")
	if err != nil {
		t.Fatal(err)
	}
	lock, _, err := FromTerraform(tfLock, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	recorded := []string{"zh:" + strings.Repeat("a", 64)}

	t.Run("the hashes init records are returned, and the next Fill reads them from the Runner", func(t *testing.T) {
		cache := t.TempDir()
		r := newRunner(t, fakeTofu(t, "fill-record"), cache, t.TempDir(), time.Minute, 1<<20)
		first, err := r.Fill(ctx, lock, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		ps, err := LockedProviders(first)
		if err != nil {
			t.Fatalf("Fill returned a lock that does not read: %v\n%s", err, first)
		}
		want := []Provider{
			{Source: "registry.opentofu.org/hashicorp/local", Version: "2.9.1", Hashes: recorded},
			{Source: "registry.opentofu.org/hashicorp/random", Version: "3.9.1", Hashes: recorded},
			{Source: "registry.opentofu.org/hashicorp/tls", Version: "4.4.2", Hashes: recorded},
		}
		if !reflect.DeepEqual(ps, want) {
			t.Fatalf("Fill returned a lock that pins %+v, want %+v", ps, want)
		}
		second, err := r.Fill(ctx, lock, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if string(second) != string(first) {
			t.Fatalf("the second Fill returned\n%s\nwant the first's\n%s", second, first)
		}
		seen, err := os.ReadFile(filepath.Join(cache, "seen"))
		if err != nil {
			t.Fatal(err)
		}
		wantSeen := "init -input=false -backend=false -no-color\ninit -input=false -lockfile=readonly -backend=false -no-color\n"
		if string(seen) != wantSeen {
			t.Fatalf("tofu was asked to init with\n%s\nwant\n%s", seen, wantSeen)
		}
	})

	t.Run("an init that changes a version fails Fill and records nothing", func(t *testing.T) {
		cache := t.TempDir()
		r := newRunner(t, fakeTofu(t, "fill-bump"), cache, t.TempDir(), time.Minute, 1<<20)
		if _, err := r.Fill(ctx, lock, nil, nil); err == nil || !strings.Contains(err.Error(), "other providers or versions") {
			t.Fatalf("Fill: %v, want a refusal of the changed version", err)
		}
		if len(r.hashes) != 0 {
			t.Fatalf("Fill kept hashes %v after it failed", r.hashes)
		}
	})
}

// TestFillSkipsWhatItFilled counts the inits a Fill starts, by the flags
// each logs in the cache.
func TestFillSkipsWhatItFilled(t *testing.T) {
	ctx := context.Background()
	lock, err := os.ReadFile("testdata/lock.hcl")
	if err != nil {
		t.Fatal(err)
	}
	tfLock, err := os.ReadFile("testdata/terraform.lock.hcl")
	if err != nil {
		t.Fatal(err)
	}
	unhashed, _, err := FromTerraform(tfLock, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	ps, err := LockedProviders(lock)
	if err != nil {
		t.Fatal(err)
	}
	inits := func(t *testing.T, cache string) int {
		t.Helper()
		seen, err := os.ReadFile(filepath.Join(cache, "seen"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return strings.Count(string(seen), "\n")
	}
	// filled is a Runner that filled its cache with lock.
	filled := func(t *testing.T, lock []byte) (r *Runner, cache string, got []byte) {
		t.Helper()
		cache = t.TempDir()
		r = newRunner(t, fakeTofu(t, "fill-install"), cache, t.TempDir(), time.Minute, 1<<20)
		got, err := r.Fill(ctx, lock, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n := inits(t, cache); n != 1 {
			t.Fatalf("the first Fill started %d inits, want 1", n)
		}
		return r, cache, got
	}

	for name, lock := range map[string][]byte{"with hashes": lock, "with none": unhashed} {
		t.Run("a second Fill of a lock "+name+" starts no tofu", func(t *testing.T) {
			r, cache, first := filled(t, lock)
			second, err := r.Fill(ctx, lock, nil, nil)
			if err != nil || string(second) != string(first) {
				t.Fatalf("the second Fill returned %v\n%s\nwant the first's\n%s", err, second, first)
			}
			if n := inits(t, cache); n != 1 {
				t.Fatalf("two Fills started %d inits, want 1", n)
			}
		})
	}

	exe := func(cache string) string { return filepath.Join(packageDir(cache, ps[1]), "terraform-provider-x") }
	for name, damage := range map[string]func(cache string) error{
		"the whole cache is cleared": func(cache string) error { return os.RemoveAll(filepath.Join(cache, "registry.opentofu.org")) },
		"a package is removed":       func(cache string) error { return os.RemoveAll(packageDir(cache, ps[1])) },
		"a package loses its files":  func(cache string) error { return os.Remove(exe(cache)) },
		"a file is written again":    func(cache string) error { return os.WriteFile(exe(cache), []byte("other"), 0o755) },
		"a file cannot be read":      func(cache string) error { return os.Chmod(exe(cache), 0o700) },
	} {
		t.Run("a Fill after "+name+" starts tofu", func(t *testing.T) {
			r, cache, _ := filled(t, lock)
			if err := damage(cache); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Fill(ctx, lock, nil, nil); err != nil {
				t.Fatal(err)
			}
			if n := inits(t, cache); n != 2 {
				t.Fatalf("the two Fills started %d inits, want 2", n)
			}
			if st, err := os.Stat(exe(cache)); err != nil || st.Mode().Perm() != 0o755 {
				t.Fatalf("the second Fill left the package's file as %v, %v", st, err)
			}
		})
	}

	t.Run("a Fill of other hashes or another environment starts tofu", func(t *testing.T) {
		r, cache, _ := filled(t, lock)
		other := strings.Replace(string(lock), "zh:", "zh:00", 1)
		if _, err := r.Fill(ctx, []byte(other), nil, nil); err != nil {
			t.Fatal(err)
		}
		if n := inits(t, cache); n != 2 {
			t.Fatalf("a Fill of a lock with another hash: %d inits in all, want 2", n)
		}
		if _, err := r.Fill(ctx, lock, nil, []string{"HTTPS_PROXY=http://127.0.0.1:3128"}); err != nil {
			t.Fatal(err)
		}
		if n := inits(t, cache); n != 3 {
			t.Fatalf("a Fill with another environment: %d inits in all, want 3", n)
		}
	})

	t.Run("each part of a Fill's input is in its key", func(t *testing.T) {
		port := func(p int) *Net { return &Net{Ports: map[int]http.Handler{p: http.NotFoundHandler()}} }
		seen := map[fillKey]string{}
		for name, k := range map[string]fillKey{
			"the lock alone":         newFillKey(lock, nil, nil),
			"another lock":           newFillKey(unhashed, nil, nil),
			"a network with no port": newFillKey(lock, &Net{}, nil),
			"a network":              newFillKey(lock, port(3128), nil),
			"another port":           newFillKey(lock, port(3129), nil),
			"an environment":         newFillKey(lock, nil, []string{"A=1", "B=2"}),
			"one variable of both":   newFillKey(lock, nil, []string{"A=1 B=2"}),
		} {
			if was, ok := seen[k]; ok {
				t.Errorf("%s and %s have one key", name, was)
			}
			seen[k] = name
		}
		if again := newFillKey(lock, port(3128), nil); seen[again] != "a network" {
			t.Error("two runs' networks with the same ports have two keys")
		}
	})

	t.Run("a Fill that failed is not remembered", func(t *testing.T) {
		cache := t.TempDir()
		r := newRunner(t, fakeTofu(t, "fill-install"), cache, t.TempDir(), time.Minute, 1<<20)
		// The packages are there, so only the failure can start tofu again.
		for _, p := range ps {
			if err := os.MkdirAll(packageDir(cache, p), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		fail := filepath.Join(cache, "fail")
		if err := os.WriteFile(fail, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		for want := 1; want <= 2; want++ {
			if _, err := r.Fill(ctx, lock, nil, nil); err == nil {
				t.Fatal("Fill succeeded with an init that failed")
			}
			if n := inits(t, cache); n != want {
				t.Fatalf("%d failed Fills started %d inits", want, n)
			}
		}
	})

	t.Run("a Fill after a run whose init failed starts tofu", func(t *testing.T) {
		r, cache, got := filled(t, lock)
		s := fakeStack()
		s.Lock = got
		if _, err := r.Plan(ctx, s); err == nil {
			t.Fatal("the plan's init succeeded")
		}
		before := inits(t, cache)
		if _, err := r.Fill(ctx, lock, nil, nil); err != nil {
			t.Fatal(err)
		}
		if n := inits(t, cache) - before; n != 1 {
			t.Fatalf("the Fill started %d inits, want 1", n)
		}
	})

	t.Run("Fills of one lock that start together share an init", func(t *testing.T) {
		cache := t.TempDir()
		r := newRunner(t, fakeTofu(t, "fill-install"), cache, t.TempDir(), time.Minute, 1<<20)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if _, err := r.Fill(ctx, lock, nil, nil); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n := inits(t, cache); n != 1 {
			t.Fatalf("8 Fills started %d inits, want 1", n)
		}
	})

	limit := errors.New("the start limit passed")
	t.Run("a Fill that would start no tofu fails once its context ended", func(t *testing.T) {
		r, cache, _ := filled(t, lock)
		ended, cancel := context.WithCancelCause(ctx)
		cancel(limit)
		if _, err := r.Fill(ended, lock, nil, nil); !errors.Is(err, limit) {
			t.Fatalf("Fill: %v, want the cause of its context", err)
		}
		if n := inits(t, cache); n != 1 {
			t.Fatalf("the two Fills started %d inits, want 1", n)
		}
	})

	// Each Fill here finds nothing, and waits for the write lock while
	// another Fill, which the test stands in for, does what it needs.
	for name, end := range map[string]bool{"starts no tofu": false, "fails once its context ended": true} {
		t.Run("a Fill that another did while it waited "+name, func(t *testing.T) {
			r, cache, _ := filled(t, lock)
			env := []string{"A=1"}
			waiting, cancel := context.WithCancelCause(ctx)
			defer cancel(nil)
			done := make(chan error, 1)
			r.cache.RLock()
			go func() {
				_, err := r.Fill(waiting, lock, nil, env)
				done <- err
			}()
			// A waiting writer keeps new readers out.
			for r.cache.TryRLock() {
				r.cache.RUnlock()
				time.Sleep(time.Millisecond)
			}
			r.remember(newFillKey(lock, nil, env), ps)
			var want error
			if end {
				want = limit
				cancel(limit)
			}
			r.cache.RUnlock()
			if err := <-done; !errors.Is(err, want) {
				t.Fatalf("Fill: %v, want %v", err, want)
			}
			if n := inits(t, cache); n != 1 {
				t.Fatalf("the two Fills started %d inits, want 1", n)
			}
		})
	}

	t.Run("a Runner remembers a bounded number of Fills", func(t *testing.T) {
		r := &Runner{}
		var last fillKey
		for i := range maxFills + 10 {
			last = newFillKey(fmt.Append(nil, i), nil, nil)
			r.remember(last, nil)
		}
		if len(r.fills) != maxFills || !r.filled(last, nil) {
			t.Fatalf("the Runner keeps %d Fills, want %d with the last among them", len(r.fills), maxFills)
		}
	})
}
