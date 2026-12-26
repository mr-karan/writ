//go:build linux

package tofu

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/sys/unix"

	"github.com/mr-karan/writ/internal/runas"
)

// These tests run this test binary in tofu's place, to make tofu misbehave
// in ways the real binary does only by chance. It runs inside the run's
// filesystem view, as tofu does, which holds no shell and no tool, so the
// fakes are Go. A fake is a symbolic link to the binary whose name,
// fake-tofu-BEHAVIOUR, says what it does. Every fake answers `tofu version`
// as OpenTofu Version unless its behaviour is about that answer.
const fakePrefix = "fake-tofu-"

func init() {
	behaviour, ok := strings.CutPrefix(filepath.Base(os.Args[0]), fakePrefix)
	if !ok {
		return
	}
	// Not os.Exit: under the race detector it sleeps a second, and a plan
	// starts five fakes.
	syscall.Exit(fakeTofuMain(behaviour, os.Args[1:]))
}

func fakeTofuMain(behaviour string, args []string) int {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	if behaviour == "git" {
		// A git whose exec path is the fake's own directory.
		if cmd != "--exec-path" {
			return 2
		}
		fmt.Println(filepath.Dir(os.Args[0]))
		return 0
	}
	if cmd == "version" {
		switch behaviour {
		case "loud-version":
			fmt.Printf("%100000s", "x")
			return 0
		case "slow-version":
			time.Sleep(time.Hour)
		case "terraform":
			fmt.Println("Terraform v" + Version + " token-7f3a")
			return 0
		case "leave-version":
			if err := startSleeper(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		fmt.Println("OpenTofu v" + Version)
		return 0
	}
	var err error
	switch behaviour {
	case "sleep":
		time.Sleep(time.Hour)
	case "proc":
		// How /proc is mounted, and what a write to a file of it that a
		// process may write to its own does.
		werr := os.WriteFile("/proc/self/comm", []byte("written\n"), 0)
		fmt.Println("write:", werr)
		var info []byte
		if info, err = os.ReadFile("/proc/self/mountinfo"); err == nil {
			for line := range strings.Lines(string(info)) {
				if f := strings.Fields(line); len(f) > 5 && f[4] == "/proc" {
					fmt.Println("mount:", f[5])
				}
			}
		}
	case "ok", "leave-version", "loud-version", "slow-version", "terraform":
	case "marks":
		// What `pwd -P` and $HOME are, which the test reads from the
		// plan's and the show's output.
		wd, werr := syscall.Getwd()
		fmt.Println(wd, os.Getenv("HOME"), werr)
		if cmd == "plan" {
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		}
	case "leave":
		// init leaves a process behind that holds none of tofu's pipes,
		// as a provider tofu fails to stop does.
		if cmd != "init" {
			return 1
		}
		err = startSleeper()
	case "loud":
		fmt.Printf("%4096s", "x")
	case "alloc":
		// More memory than TestRunLimits allows, every page touched.
		mem := make([]byte, 256<<20)
		for i := 0; i < len(mem); i += 4096 {
			mem[i] = 1
		}
		fmt.Println("allocated", len(mem))
	case "forkbomb":
		// Processes until the kernel refuses one.
		for err == nil {
			err = startSleeper()
		}
	case "hold":
		// Processes until the kernel refuses one, held for six seconds.
		for err == nil {
			err = startSleeper()
		}
		time.Sleep(6 * time.Second)
		return 1
	case "spin":
		// Four threads busy for two seconds, then the CPU time they took.
		start := time.Now()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for time.Since(start) < 2*time.Second {
				}
			})
		}
		wg.Wait()
		var ru syscall.Rusage
		if err = syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
			cpu := time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
			fmt.Printf("cpu %.2f wall %.2f\n", cpu.Seconds(), time.Since(start).Seconds())
		}
		if err == nil {
			return 1
		}
	case "scratch", "scratch-exit":
		// 64 MiB written into the stack's directory; scratch then waits.
		var f *os.File
		if f, err = os.Create("fill.bin"); err == nil {
			chunk := bytes.Repeat([]byte{1}, 1<<20)
			for i := 0; i < 64 && err == nil; i++ {
				_, err = f.Write(chunk)
			}
			err = errors.Join(err, f.Close())
		}
		if err == nil && behaviour == "scratch" {
			time.Sleep(time.Hour)
		}
	case "cgroup":
		var cg []byte
		if cg, err = os.ReadFile("/proc/self/cgroup"); err == nil {
			fmt.Print(string(cg))
		}
		if cmd == "plan" {
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		}
	case "seccomp":
		fmt.Print(seccompProbe())
		return 1
	case "apply-event":
		// apply reports a change, and on SIGINT, as tofu does, it reports
		// the state it saved and exits.
		if cmd == "apply" {
			stop := make(chan os.Signal, 1)
			signal.Notify(stop, os.Interrupt)
			fmt.Println(applyEvent)
			select {
			case <-stop:
				fmt.Println(stoppedEvent)
				return 1
			case <-time.After(time.Hour):
			}
		}
	case "quick-apply", "late-apply":
		// apply reports its change after a second, unless a SIGINT ends it.
		// The first SIGINTs to late-apply are lost, as the kernel drops them
		// before tofu has a handler; it writes a line when it has started.
		if cmd == "apply" {
			if behaviour == "late-apply" {
				signal.Ignore(os.Interrupt)
				fmt.Println("started")
				time.Sleep(200 * time.Millisecond)
			}
			stop := make(chan os.Signal, 1)
			signal.Notify(stop, os.Interrupt)
			select {
			case <-stop:
				return 1
			case <-time.After(time.Second):
				fmt.Println(applyEvent)
			}
		}
	case "deaf-apply":
		// apply reports a change and never catches SIGINT.
		if cmd == "apply" {
			signal.Ignore(os.Interrupt)
			fmt.Println(applyEvent)
			time.Sleep(time.Hour)
		}
	case "deaf-init":
		// No SIGINT ends init.
		if cmd == "init" {
			signal.Ignore(os.Interrupt)
			time.Sleep(time.Hour)
		}
	case "loud-apply":
		// apply writes more than TestApplyKillsWhatItMayNotInterrupt
		// allows, and no SIGINT ends it.
		if cmd == "apply" {
			signal.Ignore(os.Interrupt)
			fmt.Printf("%4096s", "x")
			time.Sleep(time.Hour)
		}
	case "full-apply":
		// apply fills more of the stack's directory than that test allows,
		// and no SIGINT ends it.
		if cmd == "apply" {
			signal.Ignore(os.Interrupt)
			if err = os.WriteFile("fill.bin", bytes.Repeat([]byte{1}, 32<<20), 0o600); err == nil {
				time.Sleep(time.Hour)
			}
		}
	case "fifo-dir":
		if cmd == "init" {
			if err = os.Rename("../files", "../files.old"); err == nil {
				err = syscall.Mkfifo("../files", 0o600)
			}
		}
	case "fifo-swap":
		// The stack's directory holds d, a directory, and p, a FIFO, which
		// the fake swaps until it is killed, so writ's measure meets a FIFO
		// where it listed a directory.
		if cmd != "plan" {
			break
		}
		if err = os.Mkdir("d", 0o700); err == nil {
			err = syscall.Mkfifo("p", 0o600)
		}
		for err == nil {
			err = unix.Renameat2(unix.AT_FDCWD, "d", unix.AT_FDCWD, "p", unix.RENAME_EXCHANGE)
		}
	case "nap":
		// A step longer than one of writ's measures, which plans nothing.
		time.Sleep(2 * time.Second)
		if cmd == "plan" {
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		}
	case "scratch-zombie":
		// 64 MiB written into a removed file that a thread holds open, after
		// the main thread exits alone, as SYS_EXIT ends one thread where
		// exit_group ends them all. /proc/PID/fd then reads the dead main
		// thread's descriptors, of which it has none. Fakes run from init,
		// on the main thread.
		held := make(chan error)
		go func() {
			f, err := os.Create("fill.bin")
			if err == nil {
				err = os.Remove("fill.bin")
			}
			chunk := bytes.Repeat([]byte{1}, 1<<20)
			for i := 0; i < 64 && err == nil; i++ {
				_, err = f.Write(chunk)
			}
			held <- err
			time.Sleep(time.Hour)
			runtime.KeepAlive(f)
		}()
		if err = <-held; err == nil {
			syscall.RawSyscall(syscall.SYS_EXIT, 0, 0, 0)
		}
	case "scratch-unlinked", "scratch-mapped", "scratch-undumpable":
		// 64 MiB written into a file of the stack's directory that the fake
		// removed first and holds open, or, for scratch-mapped, holds only
		// through a shared mapping; then it waits. scratch-undumpable first
		// makes itself not dumpable, which gives its /proc/PID/fd to root
		// of its user namespace.
		if behaviour == "scratch-undumpable" {
			err = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
		}
		var f *os.File
		if err == nil {
			f, err = os.Create("fill.bin")
		}
		if err == nil {
			err = os.Remove("fill.bin")
		}
		chunk := bytes.Repeat([]byte{1}, 1<<20)
		switch {
		case err != nil:
		case behaviour != "scratch-mapped":
			for i := 0; i < 64 && err == nil; i++ {
				_, err = f.Write(chunk)
			}
		default:
			var mem []byte
			if err = f.Truncate(64 << 20); err == nil {
				mem, err = syscall.Mmap(int(f.Fd()), 0, 64<<20, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
			}
			if err == nil {
				err = f.Close()
				for i := 0; i < len(mem); i += len(chunk) {
					copy(mem[i:], chunk)
				}
			}
		}
		if err == nil {
			time.Sleep(time.Hour)
		}
	case "scratch-inodes":
		// 8192 empty files, which hold no data but an inode each.
		for i := 0; i < 8192 && err == nil; i++ {
			var f *os.File
			if f, err = os.Create(fmt.Sprintf("empty-%d", i)); err == nil {
				err = f.Close()
			}
		}
	case "sysv-shm":
		// A System V shared memory segment of sysvShmKey: write makes it
		// and leaves sysvShmMark in it, and read prints what a segment of
		// that key holds, if there is one.
		flags := 0
		if cmd == "write" {
			flags = unix.IPC_CREAT | 0o600
		}
		var id int
		if id, err = unix.SysvShmGet(sysvShmKey, 1<<20, flags); err == nil {
			var mem []byte
			if mem, err = unix.SysvShmAttach(id, 0, 0); err == nil {
				if cmd == "write" {
					copy(mem, sysvShmMark)
				}
				fmt.Printf("segment holds %q\n", bytes.TrimRight(mem[:64], "\x00"))
				err = unix.SysvShmDetach(mem)
			}
		}
		if cmd == "read" && errors.Is(err, unix.ENOENT) {
			fmt.Println("no segment")
			err = nil
		}
	case "fifo-plan":
		switch cmd {
		case "plan":
			if err = os.Remove(planFile); err == nil || errors.Is(err, os.ErrNotExist) {
				err = syscall.Mkfifo(planFile, 0o600)
			}
		case "show":
			fmt.Println("{}")
		}
	case "no-text":
		// The show that prints the plan for a person fails, and says a
		// secret as it does.
		switch {
		case cmd == "plan":
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		case cmd == "show" && args[1] == "-json":
			fmt.Println("{}")
		case cmd == "show":
			fmt.Println("half a text with token-7f3a")
			fmt.Fprintln(os.Stderr, "token-7f3a")
			return 1
		}
	case "slow-text":
		// The show that prints the plan for a person never ends.
		switch {
		case cmd == "plan":
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		case cmd == "show" && args[1] == "-json":
			fmt.Println("{}")
		case cmd == "show":
			time.Sleep(time.Hour)
		}
	case "swap-plan":
		// show, as a provider it starts may, writes over the saved plan it
		// was given and over the one in the stack's directory. Each step
		// prints the saved plan it read.
		switch {
		case cmd == "plan":
			err = os.WriteFile(planFile, []byte("reviewed"), 0o600)
		case cmd == "show" && len(args) == 3, cmd == "apply":
			saved := args[len(args)-1]
			var data []byte
			if data, err = os.ReadFile(saved); err == nil {
				fmt.Printf("%s read %s\n", cmd, data)
				if cmd == "show" {
					_ = os.WriteFile(saved, []byte("swapped"), 0o600)
					_ = os.WriteFile(planFile, []byte("swapped"), 0o600)
				}
			}
		}
	case "fds":
		// What of the host the step's descriptors and network reach, for
		// TestRunNetworkHidesTheHost.
		fmt.Print(fdProbe())
		if cmd == "plan" {
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		}
	case "net":
		// What the step's network lets it reach, for TestRunNetwork. An
		// init with PROBE_INIT_FAIL set fails, so Fill returns what it saw.
		fmt.Print(netProbe())
		switch {
		case cmd == "plan":
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		case cmd == "init" && os.Getenv("PROBE_INIT_FAIL") != "":
			return 1
		}
	case "creds":
		// init fails if it sees the run's credential or lacks the
		// backend's address; the other steps print what they saw.
		cred, addr := os.Getenv("CRED"), os.Getenv("TF_HTTP_ADDRESS")
		if cmd == "init" {
			if cred != "" || addr == "" {
				fmt.Fprintf(os.Stderr, "init saw CRED=%q TF_HTTP_ADDRESS=%q\n", cred, addr)
				return 1
			}
			break
		}
		fmt.Println(cmd, cred, addr)
		if cmd == "plan" {
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		}
	case "args":
		// plan prints the arguments it was run with.
		if cmd == "plan" {
			fmt.Println(strings.Join(args, " "))
			err = os.WriteFile(planFile, []byte("saved"), 0o600)
		}
	case "fill":
		// The fake records the configuration it was asked to init, and
		// writes into the cache as a service with UMask=0077 would.
		if cmd != "init" {
			return 3
		}
		var main []byte
		if main, err = os.ReadFile("main.tf"); err == nil {
			syscall.Umask(0o077)
			seen := append(main, strings.Join(args, " ")+"\n"...)
			err = os.WriteFile(filepath.Join(os.Getenv("TF_PLUGIN_CACHE_DIR"), "seen"), seen, 0o666)
		}
	case "fill-record", "fill-bump", "fill-install":
		// The fake logs each init's flags, and an init that may write the
		// lock file records a hash of each provider that has none, as
		// tofu does. fill-bump writes another version too, which tofu
		// does not. fill-install puts each provider's package in the cache,
		// and fails while the cache holds a file named fail, and in a run's
		// own init, as tofu does on a damaged package.
		if cmd != "init" {
			return 3
		}
		if err = appendFile(filepath.Join(os.Getenv("TF_PLUGIN_CACHE_DIR"), "seen"), strings.Join(args, " ")+"\n"); err != nil {
			break
		}
		if behaviour == "fill-install" {
			if _, failing := os.Stat(filepath.Join(os.Getenv("TF_PLUGIN_CACHE_DIR"), "fail")); failing == nil || !slices.Contains(args, "-backend=false") {
				return 1
			}
			if err = installPackages(os.Getenv("TF_PLUGIN_CACHE_DIR")); err != nil {
				break
			}
		}
		if slices.Contains(args, "-lockfile=readonly") {
			break
		}
		var lock []byte
		var ps []Provider
		if lock, err = os.ReadFile(LockFile); err == nil {
			ps, err = LockedProviders(lock)
		}
		for i := range ps {
			if len(ps[i].Hashes) == 0 {
				ps[i].Hashes = []string{"zh:" + strings.Repeat("a", 64)}
			}
			if behaviour == "fill-bump" {
				ps[i].Version = "9.9.9"
			}
		}
		if err == nil {
			if lock, err = formatLock(ps); err == nil {
				err = os.WriteFile(LockFile, lock, 0o600)
			}
		}
	default:
		fmt.Fprintln(os.Stderr, "no fake behaviour", behaviour)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// installPackages writes a package into cache for each provider of the lock
// file that has none there.
func installPackages(cache string) error {
	lock, err := os.ReadFile(LockFile)
	if err != nil {
		return err
	}
	ps, err := LockedProviders(lock)
	if err != nil {
		return err
	}
	for _, p := range ps {
		exe := filepath.Join(packageDir(cache, p), "terraform-provider-x")
		if _, err := os.Stat(exe); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(exe, []byte(p.Source), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func appendFile(name, text string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

const (
	applyEvent   = `{"type":"apply_start","hook":{"resource":{"addr":"random_pet.p"}}}`
	stoppedEvent = `{"type":"diagnostic","diagnostic":{"severity":"error","summary":"execution halted"}}`
)

// startSleeper starts a copy of this fake, named fake-tofu-sleep in the
// fake's directory, which sleeps.
func startSleeper() error {
	cmd := exec.Command("/proc/self/exe", "sleep")
	cmd.Args[0] = filepath.Join(filepath.Dir(os.Args[0]), fakePrefix+"sleep")
	return cmd.Start()
}

// fakeTofu returns the path of a fake with behaviour, in a directory of
// its own, so the processes it starts can be told apart by that path.
func fakeTofu(t *testing.T, behaviour string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return fakeTofuLink(t, self, behaviour)
}

func fakeTofuLink(t *testing.T, self, behaviour string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), fakePrefix+behaviour)
	if err := os.Symlink(self, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func fakeRunner(t *testing.T, bin string, timeout time.Duration, max int) *Runner {
	t.Helper()
	return newRunner(t, bin, t.TempDir(), t.TempDir(), timeout, max)
}

func newRunner(t *testing.T, bin, cache, scratch string, timeout time.Duration, max int) *Runner {
	t.Helper()
	return newRunnerOpts(t, Options{Binary: bin, PluginCache: cache, ScratchRoot: scratch, Timeout: timeout, ApplyTimeout: timeout, MaxOutput: max})
}

func newRunnerOpts(t *testing.T, o Options) *Runner {
	t.Helper()
	r, err := New(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func fakeStack() Stack {
	return Stack{Files: fstest.MapFS{"main.tf": {Data: []byte("")}}, Dir: "."}
}

// requireNoneLeft fails t unless, within a few seconds, no live process
// was started from bin's directory, as every process a fake starts is. It
// kills any it finds either way.
func requireNoneLeft(t *testing.T, bin string) {
	t.Helper()
	dir := filepath.Dir(bin) + "/"
	deadline := time.Now().Add(5 * time.Second)
	for {
		var left []int
		ents, _ := os.ReadDir("/proc")
		for _, e := range ents {
			pid, err := strconv.Atoi(e.Name())
			if err != nil {
				continue
			}
			argv, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
			st, serr := runas.ProcStatus(pid)
			if err == nil && serr == nil && !strings.HasPrefix(st["State"], "Z") && bytes.HasPrefix(argv, []byte(dir)) {
				left = append(left, pid)
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, pid := range left {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			t.Fatalf("processes %v that the fake started outlived it", left)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestScratchRootMustBeSafe(t *testing.T) {
	bin := fakeTofu(t, "ok")
	for _, c := range []struct {
		name         string
		parent, root os.FileMode
		ok           bool
	}{
		{"writable by its owner only", 0o700, 0o700, true},
		{"writable by all with the sticky bit, as /tmp", 0o755, os.ModeSticky | 0o777, true},
		{"writable by all without the sticky bit", 0o755, 0o777, false},
		{"writable by its group", 0o755, 0o770, false},
		{"under a directory all may write without the sticky bit", 0o777, 0o700, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "root")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(root, c.root); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(parent, c.parent); err != nil {
				t.Fatal(err)
			}
			r, err := New(context.Background(), Options{Binary: bin, PluginCache: t.TempDir(), ScratchRoot: root, Timeout: time.Minute, ApplyTimeout: time.Minute, MaxOutput: 1 << 20})
			if c.ok && err != nil {
				t.Fatalf("New refused a safe scratch root: %v", err)
			}
			if err == nil {
				r.Close()
			}
			if !c.ok && (err == nil || !strings.Contains(err.Error(), "scratch root")) {
				t.Fatalf("New with a scratch root other users can change: %v, want a refusal", err)
			}
		})
	}
}

func TestScratchRootMovedAfterNew(t *testing.T) {
	bin := fakeTofu(t, "marks")
	parent := t.TempDir()
	root, moved := filepath.Join(parent, "root"), filepath.Join(parent, "moved")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	r := newRunner(t, bin, t.TempDir(), root, time.Minute, 1<<20)
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := r.Plan(context.Background(), fakeStack())
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(moved)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{string(p.Log), string(p.JSON)} {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "<nil>" {
			t.Fatalf("the fake reported %q, want its directory and HOME", line)
		}
		for _, p := range f[:2] {
			if !strings.HasPrefix(p, want+string(filepath.Separator)) {
				t.Errorf("tofu ran with directory %s, want one inside %s, the scratch root New opened before it moved", p, want)
			}
		}
	}
	if ents, err := os.ReadDir(root); err != nil || len(ents) > 0 {
		t.Errorf("the directory put in the scratch root's place holds %v, %v; want nothing", ents, err)
	}
}

func TestRunUserMayNotBeWrit(t *testing.T) {
	for _, c := range []struct {
		name string
		uid  uint32
	}{
		{"uid 0", 0},
		{"writ's uid", uint32(os.Getuid())},
	} {
		t.Run(c.name, func(t *testing.T) {
			scratch := t.TempDir()
			r := newRunner(t, fakeTofu(t, "ok"), t.TempDir(), scratch, time.Minute, 1<<20)
			s := fakeStack()
			s.User = &User{UID: c.uid, GID: uint32(os.Getgid())}
			_, err := r.Plan(context.Background(), s)
			if err == nil || !strings.Contains(err.Error(), "refuse to run as") {
				t.Errorf("plan as %s: %v, want a refusal", s.User, err)
			}
			if ents, err := os.ReadDir(scratch); err != nil || len(ents) > 0 {
				t.Errorf("the refused run made %v, %v in the scratch root", ents, err)
			}
		})
	}
}

func TestDescendantsDieWithTofu(t *testing.T) {
	bin := fakeTofu(t, "leave")
	r := fakeRunner(t, bin, time.Minute, 1<<20)
	if _, err := r.Plan(context.Background(), fakeStack()); err == nil {
		t.Fatal("plan: no error, want the plan step's exit code")
	}
	requireNoneLeft(t, bin)
}

func TestOutputOverTheLimitAlwaysFails(t *testing.T) {
	// Every step writes past the limit and exits 0 at once. Which the run
	// sees first varies from run to run.
	r := fakeRunner(t, fakeTofu(t, "loud"), time.Minute, 256)
	const runs, workers = 200, 4
	errs := make([]error, runs)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := w; i < runs; i += workers {
				_, errs[i] = r.Plan(context.Background(), fakeStack())
			}
		})
	}
	wg.Wait()
	missed := slices.DeleteFunc(errs, func(err error) bool { return errors.Is(err, ErrOutputLimit) })
	if len(missed) > 0 {
		t.Fatalf("%d of %d plans over the output limit returned another result; the first: %v", len(missed), runs, missed[0])
	}
}

func TestVersionProbeIsBounded(t *testing.T) {
	newWith := func(ctx context.Context, bin string) error {
		r, err := New(ctx, Options{Binary: bin, PluginCache: t.TempDir(), ScratchRoot: t.TempDir(), Timeout: time.Minute, ApplyTimeout: time.Minute, MaxOutput: 1 << 20})
		if err == nil {
			r.Close()
		}
		return err
	}

	t.Run("output over the limit", func(t *testing.T) {
		err := newWith(context.Background(), fakeTofu(t, "loud-version"))
		if !errors.Is(err, ErrOutputLimit) {
			t.Fatalf("New: %v, want ErrOutputLimit", err)
		}
	})

	t.Run("a timeout keeps the context's error", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		start := time.Now()
		err := newWith(ctx, fakeTofu(t, "slow-version"))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("New: %v, want context.DeadlineExceeded", err)
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("New returned %s after a 1s timeout", d)
		}
	})

	t.Run("a process it leaves is killed", func(t *testing.T) {
		bin := fakeTofu(t, "leave-version")
		if err := newWith(context.Background(), bin); err != nil {
			t.Fatal(err)
		}
		requireNoneLeft(t, bin)
	})

	t.Run("the error leaves out the binary's output", func(t *testing.T) {
		err := newWith(context.Background(), fakeTofu(t, "terraform"))
		if !errors.Is(err, ErrVersion) || strings.Contains(err.Error(), "token-7f3a") {
			t.Fatalf("New: %v, want ErrVersion without the binary's output", err)
		}
	})
}

// At its timeout an apply is interrupted, not killed, so tofu writes the
// state of the changes it made, and its events are kept.
func TestApplyTimeoutInterrupts(t *testing.T) {
	t.Parallel()
	bin := fakeTofu(t, "apply-event")
	// The timeout must fall in apply, after init and show have started a
	// process each, which takes seconds under the race detector.
	r := newRunnerOpts(t, Options{Binary: bin, PluginCache: t.TempDir(), ScratchRoot: t.TempDir(), Timeout: time.Hour, ApplyTimeout: 10 * time.Second, MaxOutput: 1 << 20})
	res, err := r.Apply(context.Background(), fakeStack(), []byte("saved plan"))
	log := res.Log
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("apply: %v, want a timeout", err)
	}
	if !bytes.Contains(log, []byte(applyEvent)) || !bytes.Contains(log, []byte(stoppedEvent)) {
		t.Fatalf("the timed-out apply returned this event stream:\n%s\nwant the event tofu wrote before the timeout and the one it wrote on SIGINT", log)
	}
}

// onEvent is an apply's follower that calls itself at each write.
type onEvent func()

func (onEvent) Plan([]byte) {}

func (f onEvent) Write(b []byte) (int, error) { f(); return len(b), nil }

// When its context ends, as when writ serve stops, an apply is
// interrupted as at its timeout.
func TestApplyCancelInterrupts(t *testing.T) {
	r := fakeRunner(t, fakeTofu(t, "apply-event"), time.Hour, 1<<20)
	stopped := errors.New("writ serve stopped")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	s := fakeStack()
	s.Progress = onEvent(func() { cancel(stopped) })
	res, err := r.Apply(ctx, s, []byte("saved plan"))
	if !errors.Is(err, stopped) {
		t.Fatalf("apply: %v, want the cancel's cause", err)
	}
	if !bytes.Contains(res.Log, []byte(stoppedEvent)) {
		t.Fatalf("the cancelled apply returned this event stream:\n%s\nwant the event tofu wrote on SIGINT", res.Log)
	}
}

// onPlan is an apply's follower that calls itself just before apply starts.
type onPlan func()

func (f onPlan) Plan([]byte) { f() }

func (onPlan) Write(b []byte) (int, error) { return len(b), nil }

// A cancel in the first milliseconds of the apply step, before tofu catches
// SIGINT, stops the apply too. The kernel drops a SIGINT sent then.
func TestApplyCancelBeforeTofuCatchesIt(t *testing.T) {
	apply := func(fake string, follow func(cancel func()) Progress) {
		t.Helper()
		r := fakeRunner(t, fakeTofu(t, fake), time.Hour, 1<<20)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		s := fakeStack()
		s.Progress = follow(cancel)
		res, err := r.Apply(ctx, s, []byte("saved plan"))
		if err == nil || bytes.Contains(res.Log, []byte(applyEvent)) {
			t.Errorf("the cancelled %s ran to its end: %v", fake, err)
		}
	}
	apply("late-apply", func(cancel func()) Progress { return onEvent(cancel) })
	// These fall in the start of the view's helper and of tofu.
	for _, after := range []time.Duration{100 * time.Microsecond, time.Millisecond, 5 * time.Millisecond} {
		apply("quick-apply", func(cancel func()) Progress {
			return onPlan(func() { time.AfterFunc(after, cancel) })
		})
	}
}

// Only a cancel or a timeout of the apply step interrupts it. One that
// passes a limit of writ's own, and an init when the context ends, are
// killed at once, and one that does not catch SIGINT soon after.
func TestApplyKillsWhatItMayNotInterrupt(t *testing.T) {
	is := func(want error) func(error) bool { return func(err error) bool { return errors.Is(err, want) } }
	for _, tc := range []struct {
		fake string
		// after is when the apply's context ends.
		after time.Duration
		want  func(error) bool
	}{
		{"loud-apply", time.Hour, is(ErrOutputLimit)},
		{"full-apply", time.Hour, func(err error) bool {
			se, ok := errors.AsType[*StepError](err)
			return ok && se.Step == "apply" && strings.Contains(se.Limit, "limits.run_scratch")
		}},
		{"deaf-apply", time.Hour, is(context.Canceled)},
		{"deaf-init", 2 * time.Second, is(context.DeadlineExceeded)},
	} {
		t.Run(tc.fake, func(t *testing.T) {
			r := newRunnerOpts(t, Options{Binary: fakeTofu(t, tc.fake), PluginCache: t.TempDir(), ScratchRoot: t.TempDir(),
				Timeout: time.Hour, ApplyTimeout: time.Hour, MaxOutput: 256, Limits: Limits{Scratch: 16 << 20}})
			ctx, cancel := context.WithTimeout(context.Background(), tc.after)
			defer cancel()
			s := fakeStack()
			// Only deaf-apply reports an event.
			s.Progress = onEvent(cancel)
			ended := make(chan error, 1)
			go func() {
				_, err := r.Apply(ctx, s, []byte("saved plan"))
				ended <- err
			}()
			select {
			case err := <-ended:
				if !tc.want(err) {
					t.Fatalf("apply: %v", err)
				}
			case <-time.After(time.Minute):
				t.Fatal("the step still ran after a minute")
			}
		})
	}
}

// progress records what an apply's follower gets.
type progress struct {
	plan []byte
	log  bytes.Buffer
	// early is set when an event came before the plan's show.
	planned, early bool
}

func (p *progress) Plan(show []byte) { p.plan, p.planned = show, true }

func (p *progress) Write(b []byte) (int, error) {
	p.early = p.early || !p.planned
	return p.log.Write(b)
}

// An apply's follower gets the show of the saved plan before the apply
// starts, then what the apply writes as it writes it, and nothing init
// or a show wrote.
func TestApplyProgress(t *testing.T) {
	r := fakeRunner(t, fakeTofu(t, "creds"), time.Minute, 1<<20)
	s := fakeStack()
	s.Env = []string{"TF_HTTP_ADDRESS=http://127.0.0.1/v1/tfstate/app"}
	var p progress
	s.Progress = &p
	a, err := r.Apply(context.Background(), s, []byte("saved plan"))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Plan) == 0 || string(p.plan) != string(a.Plan) {
		t.Errorf("the follower got the plan %q, and the apply returned %q", p.plan, a.Plan)
	}
	if len(a.Log) == 0 || p.log.String() != string(a.Log) || p.early {
		t.Errorf("the follower got the events %q, before the plan: %v, and the apply returned %q", p.log.String(), p.early, a.Log)
	}
}

// A stack with NoRefresh plans with -refresh=false, and one without
// plans with a refresh.
func TestPlanNoRefresh(t *testing.T) {
	for _, noRefresh := range []bool{false, true} {
		t.Run(strconv.FormatBool(noRefresh), func(t *testing.T) {
			r := fakeRunner(t, fakeTofu(t, "args"), time.Minute, 1<<20)
			s := fakeStack()
			s.NoRefresh = noRefresh
			p, err := r.Plan(context.Background(), s)
			if se, ok := errors.AsType[*StepError](err); ok {
				t.Fatalf("%v: %s", err, se.Stderr)
			} else if err != nil {
				t.Fatal(err)
			}
			args := strings.Fields(string(p.Log))
			if !slices.Contains(args, "-out="+planFile) || slices.Contains(args, "-refresh=false") != noRefresh {
				t.Fatalf("plan ran with %q; want -refresh=false: %v", args, noRefresh)
			}
		})
	}
}

// The run's credentials reach plan, its show -json, and apply, and never
// init, which runs every module source and provider download of the
// commit, nor the show that prints a plan's text, nor the show of the
// saved plan an apply runs, which need none.
func TestInitGetsNoCredentials(t *testing.T) {
	r := fakeRunner(t, fakeTofu(t, "creds"), time.Minute, 1<<20)
	const addr = "http://127.0.0.1/v1/tfstate/app"
	s := fakeStack()
	s.Env = []string{"TF_HTTP_ADDRESS=" + addr}
	s.Creds = []string{"CRED=role-secret"}
	p, err := r.Plan(context.Background(), s)
	if se, ok := errors.AsType[*StepError](err); ok {
		t.Fatalf("%v: %s", err, se.Stderr)
	} else if err != nil {
		t.Fatal(err)
	}
	a, err := r.Apply(context.Background(), s, []byte("saved plan"))
	if se, ok := errors.AsType[*StepError](err); ok {
		t.Fatalf("%v: %s", err, se.Stderr)
	} else if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ got, want string }{
		{string(p.Log), "plan role-secret " + addr},
		{string(p.JSON), "show role-secret " + addr},
		{string(p.Text), "show  " + addr},
		{string(a.Plan), "show  " + addr},
		{string(a.Log), "apply role-secret " + addr},
	} {
		if c.got != c.want+"\n" {
			t.Errorf("a step saw %q, want %q", c.got, c.want+"\n")
		}
	}
}

// planWithin runs r.Plan and fails t if it does not return within d, which
// a blocked open of a FIFO would make it do.
func planWithin(t *testing.T, r *Runner, d time.Duration) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := r.Plan(context.Background(), fakeStack())
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		t.Fatalf("Plan did not return within %s: an open of a FIFO the run left blocked it", d)
		return nil
	}
}

func TestFIFOInPlaceOfTheStackDirectory(t *testing.T) {
	bin := fakeTofu(t, "fifo-dir")
	r := fakeRunner(t, bin, 2*time.Second, 1<<20)
	if err := planWithin(t, r, 10*time.Second); err == nil {
		t.Fatal("Plan succeeded with a FIFO in place of the stack directory")
	}
}

func TestFIFOInPlaceOfTheSavedPlan(t *testing.T) {
	bin := fakeTofu(t, "fifo-plan")
	r := fakeRunner(t, bin, 2*time.Second, 1<<20)
	if err := planWithin(t, r, 10*time.Second); err == nil {
		t.Fatal("Plan succeeded with a FIFO for its saved plan")
	}
}

// show starts providers, which run as the run's uid, in the run's view,
// and may write what the run may. The saved plan that Plan returns, and
// the one that Apply's apply reads, must be the bytes show read, whatever
// such a process writes meanwhile.
func TestShowCannotSwapTheSavedPlan(t *testing.T) {
	r := fakeRunner(t, fakeTofu(t, "swap-plan"), 10*time.Second, 1<<20)
	p, err := r.Plan(context.Background(), fakeStack())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if string(p.JSON) != "show read reviewed\n" || string(p.File) != "reviewed" {
		t.Errorf("Plan returned the saved plan %q for a show that printed %q, want the plan show read", p.File, p.JSON)
	}
	// The show that prints the text runs after the first wrote over what
	// it could, and reads the plan the first read.
	if string(p.Text) != "show read reviewed\n" || p.TextErr != nil {
		t.Errorf("Plan's text is %q, %v, want the text of the plan Plan returns", p.Text, p.TextErr)
	}
	a, err := r.Apply(context.Background(), fakeStack(), []byte("reviewed"))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if string(a.Plan) != "show read reviewed\n" || string(a.Log) != "apply read reviewed\n" {
		t.Errorf("Apply's show printed %q and its apply %q, want both to read the plan Apply was given", a.Plan, a.Log)
	}
}

// A plan whose text OpenTofu fails to print is still a plan: it has its
// saved plan and its JSON, no text, not the half one the step wrote, and
// the step's error in Writ's words, without what tofu wrote.
func TestPlanWithoutItsText(t *testing.T) {
	r := fakeRunner(t, fakeTofu(t, "no-text"), time.Minute, 1<<20)
	p, err := r.Plan(context.Background(), fakeStack())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if string(p.File) != "saved" || string(p.JSON) != "{}\n" {
		t.Errorf("Plan returned the saved plan %q and the JSON %q", p.File, p.JSON)
	}
	if p.Text != nil || p.TextErr == nil || strings.Contains(p.TextErr.Error(), "token-7f3a") {
		t.Errorf("Plan's text is %q, %v, want no text and an error that quotes nothing of tofu's", p.Text, p.TextErr)
	}
}

// A plan of a stack with NoText runs show -json and no second show: it
// has no text and no error, though the show that prints the text would
// have failed here. A caller that reads only the JSON starts one process
// fewer.
func TestPlanNoTextRunsNoTextShow(t *testing.T) {
	r := fakeRunner(t, fakeTofu(t, "no-text"), time.Minute, 1<<20)
	s := fakeStack()
	s.NoText = true
	p, err := r.Plan(context.Background(), s)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if string(p.File) != "saved" || string(p.JSON) != "{}\n" || p.Text != nil || p.TextErr != nil {
		t.Errorf("Plan returned the saved plan %q, the JSON %q, the text %q and %v, want no text and no error", p.File, p.JSON, p.Text, p.TextErr)
	}
}

// The show that prints a plan's text has a short time of its own, so one
// that hangs costs the plan its text and not the plan's whole timeout.
func TestPlanTextStepHasItsOwnTimeout(t *testing.T) {
	floor := textShowFloor
	textShowFloor = 2 * time.Second
	t.Cleanup(func() { textShowFloor = floor })
	bin := fakeTofu(t, "slow-text")
	r := fakeRunner(t, bin, 10*time.Minute, 1<<20)
	began := time.Now()
	p, err := r.Plan(context.Background(), fakeStack())
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if took := time.Since(began); took > time.Minute {
		t.Errorf("the plan took %s, the time of a show that never ends", took)
	}
	if string(p.File) != "saved" || string(p.JSON) != "{}\n" || p.Text != nil || !errors.Is(p.TextErr, errTextShowTimeout) {
		t.Errorf("Plan returned the saved plan %q, the JSON %q, the text %q, and %v", p.File, p.JSON, p.Text, p.TextErr)
	}
	requireNoneLeft(t, bin)
}

// A git without the https transport, as a git built without curl is, is
// refused when the runner starts, not at a run's first git module.
func TestGitNeedsItsHTTPSTransport(t *testing.T) {
	git := fakeTofu(t, "git")
	if err := os.WriteFile(filepath.Join(filepath.Dir(git), "git"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := New(context.Background(), Options{Binary: fakeTofu(t, "ok"), Git: git, PluginCache: t.TempDir(), ScratchRoot: t.TempDir(), Timeout: time.Minute, ApplyTimeout: time.Minute, MaxOutput: 1 << 20})
	if err == nil || !strings.Contains(err.Error(), "has no git-remote-http,") {
		t.Fatalf("New with a git that has no git-remote-http: %v, want a refusal that names it", err)
	}
}

// tofu and its providers may read /proc, never write it: a write there
// changes the kernel's view of the run's processes.
func TestProcIsReadOnly(t *testing.T) {
	out, stderr, err := command{binary: fakeTofu(t, "proc"), args: []string{"plan"}, max: 1 << 20}.run(context.Background())
	if err != nil {
		t.Fatalf("run: %v\n%s", err, stderr)
	}
	if want := "write: open /proc/self/comm: read-only file system\n"; !strings.Contains(string(out), want) {
		t.Errorf("the run's write to /proc/self/comm reported\n%s\nwant %q", out, want)
	}
	mounts := regexp.MustCompile(`(?m)^mount: (\S+)$`).FindAllStringSubmatch(string(out), -1)
	if len(mounts) != 1 || !slices.Contains(strings.Split(mounts[0][1], ","), "ro") {
		t.Errorf("the run's /proc mounts are %q, want one, read-only", mounts)
	}
}

// The System V segment that the fake sysv-shm makes, and what it writes
// in it.
const (
	sysvShmKey  = 0x77726974
	sysvShmMark = "left by an earlier run"
)

// A step's System V shared memory dies with the step. Each step has an IPC
// namespace of its own, so a later run can't attach to a segment an
// earlier one made by its key, and no segment outlives the step on the
// host, charged to a step's cgroup that is gone but still counts against
// runs.
func TestSysVMemoryDiesWithTheStep(t *testing.T) {
	t.Cleanup(func() {
		for _, id := range hostShm(t, sysvShmKey) {
			_, _ = unix.SysvShmCtl(id, unix.IPC_RMID, nil)
		}
	})
	bin := fakeTofu(t, "sysv-shm")
	out, stderr, err := command{binary: bin, args: []string{"write"}, max: 1 << 20}.run(context.Background())
	if err != nil || !strings.Contains(string(out), sysvShmMark) {
		t.Fatalf("the first run made no segment: %v %s%s", err, out, stderr)
	}
	out, stderr, err = command{binary: bin, args: []string{"read"}, max: 1 << 20}.run(context.Background())
	if err != nil {
		t.Fatalf("the second run: %v %s%s", err, out, stderr)
	}
	if string(out) != "no segment\n" {
		t.Errorf("a later run found the segment an earlier run made: %s", out)
	}
	if ids := hostShm(t, sysvShmKey); len(ids) > 0 {
		t.Errorf("the host holds the segments %v of key %#x after the runs ended", ids, sysvShmKey)
	}
}

// hostShm returns the ids of the System V shared memory segments of key in
// this process's IPC namespace.
func hostShm(t *testing.T, key int) []int {
	t.Helper()
	text, err := os.ReadFile("/proc/sysvipc/shm")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for line := range strings.Lines(string(text)) {
		// key shmid perms size ...
		if f := strings.Fields(line); len(f) > 1 && f[0] == strconv.Itoa(key) {
			id, err := strconv.Atoi(f[1])
			if err != nil {
				t.Fatalf("/proc/sysvipc/shm lists %q", line)
			}
			ids = append(ids, id)
		}
	}
	return ids
}
