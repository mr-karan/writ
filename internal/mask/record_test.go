//go:build maskrecord

package mask

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRecordFixtures runs testdata/stack through OpenTofu and writes the raw
// output that the other tests mask: two plans, the plan and apply event
// streams, and the state after the first apply. It reads providers from a
// filesystem mirror, so after the providers are cached it runs with no
// network: `unshare -rn go test -tags maskrecord -run TestRecordFixtures ./internal/mask`.
func TestRecordFixtures(t *testing.T) {
	run := recorder(t, "stack", "main.tf", "first.tfvars", "second.tfvars")
	run("init", "-input=false")
	write(t, "plan-events.jsonl", run("plan", "-input=false", "-lock=false", "-json", "-var-file=first.tfvars", "-out=first.plan"))
	write(t, "plan.json", run("show", "-json", "first.plan"))
	write(t, "apply-events.jsonl", run("apply", "-input=false", "-json", "first.plan"))
	write(t, "state.json", run("show", "-json"))
	run("plan", "-input=false", "-lock=false", "-var-file=second.tfvars", "-out=second.plan")
	write(t, "update-plan.json", run("show", "-json", "second.plan"))
}

// TestRecordAddressFixture plans testdata/address, whose addresses carry
// secrets in their index keys and keys that need HCL's escapes. It uses
// only the built-in terraform_data, so it needs no provider.
func TestRecordAddressFixture(t *testing.T) {
	run := recorder(t, "address", "main.tf", "child/main.tf", "keys.tfvars")
	run("init", "-input=false")
	run("plan", "-input=false", "-lock=false", "-var-file=keys.tfvars", "-out=keys.plan")
	write(t, "address-plan.json", run("show", "-json", "keys.plan"))
}

// recorder copies the files of testdata/<stack> into a temp dir and returns
// a function that runs tofu there, with providers from a filesystem mirror.
func recorder(t *testing.T, stack string, files ...string) func(args ...string) []byte {
	t.Helper()
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal("tofu is not on PATH")
	}
	mirror := os.Getenv("TF_PLUGIN_CACHE_DIR")
	if mirror == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			t.Fatal(err)
		}
		mirror = filepath.Join(base, "writ-e2e", "tofu-plugins")
	}
	dir := t.TempDir()
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join("testdata", stack, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rc := filepath.Join(dir, "tofurc")
	cfg := "provider_installation {\n  filesystem_mirror {\n    path = \"" + mirror + "\"\n  }\n}\n"
	if err := os.WriteFile(rc, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TF_CLI_CONFIG_FILE=" + rc, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1"}
	return func(args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, tofu, args...)
		cmd.Dir, cmd.Env = dir, env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("tofu %s: %v\n%s\n%s", strings.Join(args, " "), err, stdout.Bytes(), stderr.Bytes())
		}
		return stdout.Bytes()
	}
}

func write(t *testing.T, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join("testdata", name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRecordTextFixtures writes the plans the text tests mask, each as
// `tofu show -json` and as `tofu show -no-color` of one saved plan:
//
//   - plain: a second stage that changes a map, replaces through a map and
//     through a nested block, changes a heredoc and a JSON text, creates,
//     destroys, and finds a file deleted outside OpenTofu. The mask has
//     nothing to hide in its text.
//   - secrets: every way the text can hold a value the masked plan hides.
//   - matrix: each kind of secret, among them one of several lines and
//     ones that hold a backslash, a quote, HTML's characters, control
//     characters, and what starts a template, long and short, in each
//     place the text prints a value.
//     The refused plans hold what the mask does not let out as text.
//   - sg: an aws_security_group whose set of ingress rules moves one CIDR
//     from one rule to another. The plan reads a state written by hand
//     with -refresh=false, so the provider calls nothing.
//
// It needs OpenTofu 1.13.9 on PATH and reads providers from two filesystem
// mirrors, so it runs with no network:
// `internal/archtest/loopback.sh go test -tags maskrecord -run TestRecordTextFixtures ./internal/mask`.
func TestRecordTextFixtures(t *testing.T) {
	t.Run("plain", func(t *testing.T) {
		run, dir := textRecorder(t, "plain", "main.tf", "first.tfvars", "second.tfvars")
		run("init", "-input=false")
		run("apply", "-input=false", "-auto-approve", "-var-file=first.tfvars")
		if err := os.Remove(filepath.Join(dir, "motd.txt")); err != nil {
			t.Fatal(err)
		}
		run("plan", "-input=false", "-lock=false", "-var-file=second.tfvars", "-out=second.plan")
		write(t, "text/plain.json", run("show", "-json", "second.plan"))
		write(t, "text/plain.txt", run("show", "-no-color", "second.plan"))
	})
	t.Run("secrets", func(t *testing.T) {
		run, _ := textRecorder(t, "secrets", "main.tf", "first.tfvars", "second.tfvars")
		run("init", "-input=false")
		run("apply", "-input=false", "-auto-approve", "-var-file=first.tfvars")
		run("plan", "-input=false", "-lock=false", "-var-file=second.tfvars", "-out=second.plan")
		write(t, "text/secrets.json", run("show", "-json", "second.plan"))
		write(t, "text/secrets.txt", run("show", "-no-color", "second.plan"))
	})
	// matrix has each kind of secret in each place the text prints a
	// value: as creates, and as a second stage that updates, removes
	// instance keys of a resource and of a module, moves, and imports. The
	// other three are plans whose text the mask must refuse.
	matrix := []string{"main.tf", "m/main.tf", "first/moved.tf", "second/moved.tf", "secrets.tfvars", "create.tfvars", "second.tfvars", "short-json.tfvars", "import-multi.tfvars", "import-ctl.tfvars"}
	// stage makes moved.tf the one of a stage: the first declares what the
	// second moves.
	stage := func(t *testing.T, dir, name string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name, "moved.tf"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "moved.tf"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("matrix", func(t *testing.T) {
		run, dir := textRecorder(t, "matrix", matrix...)
		stage(t, dir, "first")
		run("init", "-input=false")
		run("plan", "-input=false", "-lock=false", "-var-file=secrets.tfvars", "-var-file=create.tfvars", "-out=create.plan")
		write(t, "text/matrix-create.json", run("show", "-json", "create.plan"))
		write(t, "text/matrix-create.txt", run("show", "-no-color", "create.plan"))
		run("apply", "-input=false", "-auto-approve", "-var-file=secrets.tfvars", "-var-file=create.tfvars")
		stage(t, dir, "second")
		run("plan", "-input=false", "-lock=false", "-var-file=secrets.tfvars", "-var-file=second.tfvars", "-out=second.plan")
		write(t, "text/matrix.json", run("show", "-json", "second.plan"))
		write(t, "text/matrix.txt", run("show", "-no-color", "second.plan"))
	})
	for _, name := range []string{"short-json", "import-multi", "import-ctl"} {
		t.Run("matrix "+name, func(t *testing.T) {
			run, dir := textRecorder(t, "matrix", matrix...)
			stage(t, dir, "first")
			run("init", "-input=false")
			run("plan", "-input=false", "-lock=false", "-var-file=secrets.tfvars", "-var-file="+name+".tfvars", "-out=refused.plan")
			write(t, "text/refused-"+name+".json", run("show", "-json", "refused.plan"))
			write(t, "text/refused-"+name+".txt", run("show", "-no-color", "refused.plan"))
		})
	}
	t.Run("sg", func(t *testing.T) {
		run, dir := textRecorder(t, "sg", "main.tf", "prior.tfstate.json")
		if err := os.Rename(filepath.Join(dir, "prior.tfstate.json"), filepath.Join(dir, "terraform.tfstate")); err != nil {
			t.Fatal(err)
		}
		run("init", "-input=false")
		run("plan", "-input=false", "-lock=false", "-refresh=false", "-out=sg.plan")
		write(t, "text/sg.json", run("show", "-json", "sg.plan"))
		write(t, "text/sg.txt", run("show", "-no-color", "sg.plan"))
	})
}

// textRecorder copies the files of testdata/text/<stack> into a temp dir
// and returns a function that runs tofu there, and the dir. The providers
// that need no cloud come from the mirror the other recordings use, and
// hashicorp/aws from Writ's provider cache, which just providers fills.
func textRecorder(t *testing.T, stack string, files ...string) (func(args ...string) []byte, string) {
	t.Helper()
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal("tofu is not on PATH")
	}
	base, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	mirror := os.Getenv("TF_PLUGIN_CACHE_DIR")
	if mirror == "" {
		mirror = filepath.Join(base, "writ-e2e", "tofu-plugins")
	}
	cache := os.Getenv("WRIT_CACHE_DIR")
	if cache == "" {
		cache = filepath.Join(base, "writ")
	}
	dir := t.TempDir()
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join("testdata", "text", stack, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const aws = `"registry.opentofu.org/hashicorp/aws"`
	rc := filepath.Join(dir, "tofurc")
	cfg := "provider_installation {\n" +
		"  filesystem_mirror {\n    path    = \"" + mirror + "\"\n    exclude = [" + aws + "]\n  }\n" +
		"  filesystem_mirror {\n    path    = \"" + filepath.Join(cache, "providers") + "\"\n    include = [" + aws + "]\n  }\n}\n"
	if err := os.WriteFile(rc, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TZ=UTC", "TF_CLI_CONFIG_FILE=" + rc, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1"}
	return func(args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, tofu, args...)
		cmd.Dir, cmd.Env = dir, env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("tofu %s: %v\n%s\n%s", strings.Join(args, " "), err, stdout.Bytes(), stderr.Bytes())
		}
		return stdout.Bytes()
	}, dir
}
