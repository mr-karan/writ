package tofu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestUnconfinedStepWithLongScratchRoot(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "timeout"} {
		t.Run(outcome, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, strings.Repeat("long", 30))
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			opened, err := openScratchRoot(root)
			if err != nil {
				t.Fatal(err)
			}
			defer opened.Close()
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			r := &Runner{root: opened, unconfined: true, opts: Options{Binary: binary, MaxOutput: 1 << 20}}
			sc, err := r.makeScratch([]string{"."}, nil, ".", []string{"WRIT_TMP_HELPER=" + outcome}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer sc.remove()
			moved := root + "-moved"
			if err := os.Rename(root, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			out, err := r.step(ctx, sc, false, "probe", "-test.run=^TestUnconfinedStepHelper$")
			switch outcome {
			case "success":
				if err != nil {
					t.Fatal(err)
				}
			case "failure":
				var stepErr *StepError
				if !errors.As(err, &stepErr) || stepErr.Code != 7 {
					t.Fatalf("step = %v, want exit 7", err)
				}
			case "timeout":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("step = %v, want deadline exceeded", err)
				}
			}
			var paths struct{ Home, Tmp, Work string }
			if err := json.Unmarshal(out, &paths); err != nil {
				t.Fatalf("helper output %q: %v", out, err)
			}
			want, err := filepath.EvalSymlinks(filepath.Join(moved, sc.name))
			if err != nil {
				t.Fatal(err)
			}
			if paths.Home != filepath.Join(want, "home") || paths.Work != filepath.Join(want, "files") {
				t.Fatalf("step paths = %+v, want HOME and work under %s", paths, want)
			}
			if _, err := os.Stat(paths.Tmp); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("temporary directory %s remains after %s: %v", paths.Tmp, outcome, err)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("replacement scratch root contains %v: %v", entries, err)
			}
		})
	}
}

func TestUnconfinedStepHelper(t *testing.T) {
	outcome := os.Getenv("WRIT_TMP_HELPER")
	if outcome == "" {
		return
	}
	tmp := os.Getenv("TMPDIR")
	info, err := os.Stat(tmp)
	if err != nil || info.Mode().Perm() != 0o700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		fmt.Fprintf(os.Stderr, "unsafe temporary directory %s: %v\n", tmp, err)
		os.Exit(1)
	}
	listener, err := net.Listen("unix", filepath.Join(tmp, "plugin4294967295"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer listener.Close()
	work, err := os.Getwd()
	if err != nil {
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(struct{ Home, Tmp, Work string }{os.Getenv("HOME"), tmp, work})
	switch outcome {
	case "failure":
		os.Exit(7)
	case "timeout":
		time.Sleep(time.Hour)
	}
	os.Exit(0)
}

func TestUnconfinedRefusesIsolationRequirements(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    command
	}{
		{"user", command{user: &User{UID: 12345, GID: 12345}}},
		{"network", command{net: &Net{}}},
		{"cgroup", command{cgroup: &stepCgroup{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.c
			c.binary, c.unconfined = "/no-such-tofu", true
			_, _, err := c.run(context.Background())
			if err == nil || !strings.Contains(err.Error(), "cannot run another user, a private network, or cgroup limits") {
				t.Fatalf("run = %v", err)
			}
		})
	}
}
