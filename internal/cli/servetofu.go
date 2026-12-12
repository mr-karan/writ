package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"

	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/runner"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

// maxTofuOutput bounds each step's stdout and stderr, and the saved plan,
// of an OpenTofu run.
const maxTofuOutput = 64 << 20

// tofuProgram finds a program the tofu block names, its binary or git: a
// path as it is, and a name on PATH.
func tofuProgram(name string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	return exec.LookPath(name)
}

// newTofuRunner starts the OpenTofu runner of the config's tofu block. It
// makes the plugin cache, which only writ may write, and the scratch
// directory, which a run as a provider uid makes its directory in, so it
// is shared with the sticky bit, as /tmp is.
func newTofuRunner(ctx context.Context, cfg *server.Config) (*tofu.Runner, error) {
	t := cfg.Tofu
	bin, err := tofuProgram(t.Binary)
	if err != nil {
		return nil, fmt.Errorf("tofu.binary: %w", err)
	}
	var git string
	if t.Git != "" {
		if git, err = tofuProgram(t.Git); err != nil {
			return nil, fmt.Errorf("tofu.git: %w", err)
		}
	}
	scratch := os.FileMode(0o700)
	if cfg.ProviderUIDs != nil {
		scratch = os.ModeSticky | 0o777
	}
	for _, d := range []struct {
		path string
		mode os.FileMode
	}{{t.PluginCache, 0o755}, {t.ScratchDir, scratch}} {
		if err := os.MkdirAll(d.path, 0o700); err != nil {
			return nil, err
		}
		if err := os.Chmod(d.path, d.mode); err != nil {
			return nil, err
		}
	}
	return tofu.New(ctx, tofu.Options{Dev: cfg.Dev, Binary: bin, Git: git, PluginCache: t.PluginCache, ScratchRoot: t.ScratchDir, Timeout: cfg.Limits.PlanTimeout, ApplyTimeout: cfg.Limits.ApplyTimeout, MaxOutput: maxTofuOutput, Limits: runLimits(cfg)})
}

// runLimits are the config's limits of each OpenTofu step. The dev
// control plane's config sets none.
func runLimits(cfg *server.Config) tofu.Limits {
	l := cfg.Limits
	return tofu.Limits{Memory: l.RunMemory, Pids: l.RunPids, CPUs: l.RunCPUs, Scratch: l.RunScratch}
}

type tofuService struct {
	runner     runner.Tofu
	close      func()
	diagnostic *server.Diagnostic
}

// serveTofu keeps a dev runner's startup failure available to health,
// repository discovery, and plans. Team servers fail startup instead.
func serveTofu(ctx context.Context, cfg *server.Config, log *slog.Logger) (tofuService, error) {
	service := tofuService{close: func() {}}
	if cfg.Tofu == nil {
		return service, nil
	}
	r, err := newTofuRunner(ctx, cfg)
	if err != nil {
		if !cfg.Dev {
			return service, fmt.Errorf("tofu: %w", err)
		}
		message := fmt.Sprintf("OpenTofu is unavailable: %v; fix the cause and restart writ serve --dev", err)
		log.Warn("stacks of .tf files are refused", "why", message)
		service.diagnostic = &server.Diagnostic{Severity: "error", Class: string(diag.Usage), Message: message}
		return service, nil
	}
	service.runner, service.close = r, func() { r.Close() }
	e := r.Enforcement()
	if e.NamespaceOff != "" {
		message := "writ serve --dev runs OpenTofu as your user without filesystem, process, or network isolation because " + e.NamespaceOff
		log.Warn(message)
		service.diagnostic = &server.Diagnostic{Severity: "warning", Class: string(diag.Usage), Message: message}
	}
	if e.CgroupOff != "" {
		log.Warn("run limits: OpenTofu steps run without limits.run_memory, run_pids, and run_cpus", "why", e.CgroupOff)
	}
	if e.SwapOff != "" {
		log.Warn("run limits: OpenTofu steps may swap past limits.run_memory", "why", e.SwapOff)
	}
	if !e.Seccomp {
		log.Warn("run limits: OpenTofu processes run without writ's seccomp filter", "why", e.SeccompOff)
	}
	return service, nil
}
