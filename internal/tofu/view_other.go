//go:build !linux

package tofu

import (
	"os"
	"os/exec"
)

// startConfined starts cmd as it is: only Linux gives tofu a private view
// of the filesystem. writ serve --dev runs tofu so elsewhere, and a team's
// writ serve, which runs tofu only as a run's own user, cannot. Nor does
// a run get a network of its own.
func startConfined(cmd *exec.Cmd, c command) (func(), error) {
	return startUnconfined(cmd, c)
}

// interruptConfined sends SIGINT to tofu, which no pid namespace keeps from
// ending at once when it has no handler yet.
func interruptConfined(cmd *exec.Cmd) error { return cmd.Process.Signal(os.Interrupt) }

// sealPlan writes plan into the stack's directory and returns its path.
// Only Linux seals it: a team's writ serve, whose runs have uids of their
// own, runs only there.
func (sc *scratch) sealPlan(plan []byte) (string, error) {
	return planFile, sc.write(planFile, plan)
}

func runTmp() (string, func(), error) { return unconfinedTmp() }
