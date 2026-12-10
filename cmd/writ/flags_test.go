package main

import (
	"flag"
	"strings"
	"testing"
)

// TestCommandFlagsDoNotCollideWithGlobals registers every command listed in
// help, on top of the global flags, as
// run does. A command flag with a global's name panics in the flag package.
func TestCommandFlagsDoNotCollideWithGlobals(t *testing.T) {
	for name := range helpEntries {
		if strings.Contains(name, " ") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("registering %s's flags panicked: %v", name, r)
				}
			}()
			fs := flag.NewFlagSet("writ "+name, flag.ContinueOnError)
			var g globals
			g.register(fs)
			if _, err := command(name, fs); err != nil && name != "version" && name != "help" {
				t.Fatalf("command(%q): %v", name, err)
			}
		})
	}
}

func TestApplyRequiresPlanID(t *testing.T) {
	var out, errOut strings.Builder
	if code := run([]string{"apply", "--remote"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "writ apply --remote PLAN_ID") {
		t.Fatalf("apply --remote exited %d with %q", code, errOut.String())
	}
}
