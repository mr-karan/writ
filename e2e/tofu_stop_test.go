//go:build e2e && e2e_tofu && linux

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTofuStopApply stops writ serve with SIGTERM in the middle of an apply
// that real OpenTofu makes of a stack on the http backend. writ serve waits
// for the changes that were running, and the stack's next plan creates only
// the resources the apply had not created. The resources are RSA keys,
// which take hashicorp/tls long enough to make that the stop falls among
// them.
func TestTofuStopApply(t *testing.T) {
	if os.Getenv(tofuChildEnv) != "" {
		tofuStopChild(t)
		return
	}
	inTofuNamespace(t, "TestTofuStopApply", tofuNamespace)
}

func tofuStopChild(t *testing.T) {
	const keys = 60
	lock := string(tofuLock(t))
	bin, shared := tofuChildRoot(t)
	home := t.TempDir()
	cache := filepath.Join(home, "plugins")
	if err := os.CopyFS(cache, os.DirFS(shared)); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, "dev.hcl")
	if err := os.WriteFile(config, fmt.Appendf(nil, "tofu {\n  binary = %q\n  plugin_cache = %q\n  scratch_dir = %q\n}\n", bin, cache, filepath.Join(home, "runs")), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "infra", "keys")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		".terraform.lock.hcl": lock,
		"main.tf": "terraform {\n  backend \"http\" {}\n" + tofuProviders + fmt.Sprintf(`}

resource "tls_private_key" "key" {
  count     = %d
  algorithm = "RSA"
  rsa_bits  = 4096
}
`, keys),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, filepath.Dir(dir), "init", "-q", "-b", "main")
	gitIn(t, filepath.Dir(dir), "add", ".")
	gitIn(t, filepath.Dir(dir), "commit", "-q", "-m", "a stack of keys")

	env := []string{"XDG_DATA_HOME=" + home}
	srv := startDevAt(t, home, nil, "--config", config)
	s := &stackDir{t: t, dir: dir, env: env}
	(&stackDir{t: t, dir: filepath.Dir(dir), env: env}).run(0, "repo", "add", ".")
	var before tofuPlanDoc
	s.runJSON(0, &before, "plan", "--remote", "--json")
	if before.Plan.Status != "ready" || len(before.Plan.Stacks) != 1 || before.Plan.Stacks[0].Changes != keys {
		t.Fatalf("plan %+v", before.Plan)
	}

	// The client writes the run's log to its stderr as the apply goes.
	var log devOutput
	apply := exec.Command(writBin, "apply", "--remote", before.Plan.ID)
	apply.Dir, apply.Env = dir, append(os.Environ(), env...)
	apply.Stdout, apply.Stderr = &log, &log
	if err := apply.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = apply.Process.Kill(); _ = apply.Wait() }()
	for deadline := time.Now().Add(2 * time.Minute); strings.Count(log.String(), ": create complete") < 3; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the apply created no 3 keys in 2 minutes:\n%s\nserver:\n%s", log.String(), srv.out.String())
		}
	}
	at := time.Now()
	if err := srv.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-srv.exited:
	case <-time.After(3 * time.Minute):
		t.Fatalf("writ serve still ran 3 minutes after SIGTERM:\n%s", srv.out.String())
	}
	t.Logf("writ serve stopped %s after SIGTERM", time.Since(at).Round(time.Millisecond))

	srv = startDevAt(t, home, nil, "--config", config)
	var after tofuPlanDoc
	s.runJSON(0, &after, "plan", "--remote", "--json")
	left := 0
	if len(after.Plan.Stacks) == 1 {
		left = after.Plan.Stacks[0].Changes
	}
	t.Logf("of %d keys, the state holds %d and the next plan creates %d", keys, keys-left, left)
	if after.Plan.Status != "ready" || left == 0 || keys-left < 3 {
		t.Fatalf("the plan after the stop: %+v; want the keys the apply created in the state\nclient:\n%s\nserver:\n%s", after.Plan, log.String(), srv.out.String())
	}
	if !strings.Contains(after.Text, "0 to change, 0 to destroy") {
		t.Fatalf("the plan after the stop changes what the apply created:\n%s", after.Text)
	}
}
