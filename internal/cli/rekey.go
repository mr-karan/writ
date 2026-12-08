package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/mr-karan/writ/internal/server"
)

type RekeyOptions struct {
	Config string
	Env    string
	DryRun bool
}

func (a *App) Rekey(ctx context.Context, o RekeyOptions) error {
	if o.Config == "" {
		return usagef("serve rekey needs --config FILE")
	}
	src, err := os.ReadFile(o.Config)
	if err != nil {
		return usagef("read the config: %v", err)
	}
	cfg, diags := server.ParseRekeyConfig(o.Config, src)
	w := a.humanOutput()
	if diags.HasErrors() {
		printDiags(w, diags)
		return ErrFailed
	}
	printed := false
	err = server.Rekey(ctx, cfg, o.Env, o.DryRun, func(r server.RekeyResult) {
		printed = true
		fmt.Fprintf(w, "env %s, %s: %d already current, %d resealed, %d raced, %d opened by no key, %d failed",
			r.Env, r.Kind, r.Current, r.Resealed, r.Raced, r.Unopened, r.Failed)
		if o.DryRun {
			fmt.Fprintf(w, ", %d would reseal", r.WouldReseal)
		}
		fmt.Fprintln(w)
	})
	if err == nil && !printed {
		fmt.Fprintln(w, "no sealed data")
	}
	return err
}
