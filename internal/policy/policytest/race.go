//go:build race

package policytest

import (
	"os"
	"syscall"
)

// childName is package policy's name of an evaluation process.
const childName = "writ-policy-eval"

// The race detector sleeps a second in every process that exits, unless
// GORACE says otherwise, and package policy gives an evaluation process a
// fixed environment that has none. So the process starts itself again with
// it. Go initializes this package before policy, whose init evaluates and
// exits: both are ready in the order of their paths, and policy waits for
// OPA, whose path sorts after this one.
func init() {
	if len(os.Args) == 1 && os.Args[0] == childName && os.Getenv("GORACE") == "" {
		// On a failure the evaluation runs in this process, a second slower.
		_ = syscall.Exec("/proc/self/exe", os.Args, append(os.Environ(), "GORACE=atexit_sleep_ms=0"))
	}
}
