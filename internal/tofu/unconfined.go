package tofu

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/mr-karan/writ/internal/runas"
)

// startUnconfined is the single-user dev runner used outside Linux and
// when Linux refuses namespaces. It never runs another uid or a private network.
func startUnconfined(cmd *exec.Cmd, c command) (func(), error) {
	if c.user != nil || c.net != nil || c.cgroup != nil {
		return nil, errors.New("tofu: the dev runner without namespaces cannot run another user, a private network, or cgroup limits")
	}
	if c.view.run != nil {
		cmd.Dir = filepath.Join(c.view.dir, c.view.work)
	}
	cmd.SysProcAttr = runas.SysProcAttr(nil)
	cmd.SysProcAttr.Setpgid = true
	return func() {}, runas.Start(cmd)
}

// The portable limit is macOS's sun_path, including its closing NUL.
const (
	maxSocketPath = 104
	pluginSocket  = "/plugin4294967295"
	// stepTmpName is the longest name os.MkdirTemp gives a step's
	// directory: the prefix and a decimal uint32.
	stepTmpName = "/writ-tofu-4294967295"
)

// unconfinedTmp makes a step's own TMPDIR, where its providers put their
// Unix sockets: in writ's TMPDIR when a socket path there fits, else in
// /tmp, since macOS often sets TMPDIR to a long path.
func unconfinedTmp() (string, func(), error) {
	var refused []string
	for _, parent := range []string{os.TempDir(), "/tmp"} {
		dir, err := tmpParent(parent)
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		return stepTmp(dir)
	}
	return "", nil, fmt.Errorf("find a temporary directory for the step's provider sockets: %s", strings.Join(refused, "; "))
}

// tmpParent resolves parent and returns it if it is a directory owned by
// root or writ's user, writable only by its owner or with the sticky bit,
// with room for a step's directory and a provider's socket.
func tmpParent(parent string) (string, error) {
	dir, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	owner := info.Sys().(*syscall.Stat_t).Uid
	if !info.IsDir() || owner != 0 && owner != uint32(os.Geteuid()) || info.Mode().Perm()&0o022 != 0 && info.Mode()&os.ModeSticky == 0 {
		return "", fmt.Errorf("%s is unsafe: it must be a directory owned by root or writ's user, writable only by its owner or with the sticky bit", dir)
	}
	if n := len(dir) + len(stepTmpName) + len(pluginSocket); n >= maxSocketPath {
		return "", fmt.Errorf("%s is too long: a provider's socket in it would take %d bytes of a Unix socket's limit of %d", dir, n, maxSocketPath-1)
	}
	return dir, nil
}

// stepTmp makes a private directory in parent and returns it and what
// removes it.
func stepTmp(parent string) (string, func(), error) {
	tmp, err := os.MkdirTemp(parent, "writ-tofu-")
	if err != nil {
		return "", nil, fmt.Errorf("make the step's temporary directory in %s: %w", parent, err)
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	// Check the same ownership and sticky-bit rules as the scratch root
	// before a provider can put anything in this directory.
	root, err := openScratchRoot(tmp)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("check the step's temporary directory: %w", err)
	}
	root.Close()
	return tmp, cleanup, nil
}
