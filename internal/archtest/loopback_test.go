package archtest

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// TestSuiteReachesOnlyLoopback holds loopback.sh, which just check runs
// every test binary through, to what it promises: no interface but
// loopback, no route to any other host, and a root and a temporary
// directory that belong to the caller.
func TestSuiteReachesOnlyLoopback(t *testing.T) {
	if os.Getenv("WRIT_TEST_LOOPBACK") == "" {
		t.Skip("not run through internal/archtest/loopback.sh, as just check runs every test")
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range ifaces {
		if i.Flags&net.FlagLoopback == 0 {
			t.Errorf("the interface %s is not loopback", i.Name)
		}
	}
	// 192.0.2.1 is of the range kept for documentation: no host has it.
	conn, err := net.DialTimeout("tcp", "192.0.2.1:443", 2*time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("a connection to 192.0.2.1 opened")
	}
	if !errors.Is(err, syscall.ENETUNREACH) {
		t.Errorf("dialing 192.0.2.1: %v, want no route to it", err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("loopback is down: %v", err)
	}
	l.Close()
	for _, dir := range []string{"/", os.TempDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if owner := info.Sys().(*syscall.Stat_t).Uid; owner != uint32(os.Getuid()) {
			t.Errorf("%s belongs to uid %d, not to the caller: internal/tofu refuses a scratch root under it", dir, owner)
		}
	}
}
