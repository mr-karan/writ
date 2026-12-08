package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/tfstate"
)

type RekeyResult struct {
	Env  string
	Kind control.SealedKind

	Current, Resealed, WouldReseal, Raced, Unopened, Failed int
}

var rekeyKinds = []control.SealedKind{
	control.SealedState, control.SealedPlan, control.SealedStateSet, control.SealedSerialSet,
}

// Rekey checks and optionally replaces all retained ciphertexts for the
// selected environments. It reads existing key files even when writ serve
// would create a missing current key.
func Rekey(ctx context.Context, cfg *Config, env string, dryRun bool, report func(RekeyResult)) error {
	previous, err := readPreviousStateKeys(cfg.PreviousStateKeys)
	if err != nil {
		return err
	}
	store, err := control.OpenForRekey(ctx, cfg.Database, dryRun)
	if err != nil {
		return err
	}
	defer store.Close()

	envs := make(map[string]Env, len(cfg.Envs))
	maps.Copy(envs, cfg.Envs)
	if _, configured := envs[env]; env == "" || !configured {
		stored, err := store.SealedEnvironments(ctx)
		if err != nil {
			return err
		}
		for _, name := range stored {
			if _, ok := envs[name]; !ok {
				envs[name] = Env{Name: name}
			}
		}
	}
	names := slices.Sorted(maps.Keys(envs))
	if env != "" {
		if _, ok := envs[env]; !ok {
			return fmt.Errorf("unknown environment %q", env)
		}
		names = []string{env}
	}
	rings := map[string]*tfstate.Keyring{}
	var failures []error
	for _, name := range names {
		path := cfg.StateKeyPath(envs[name])
		if path == "" {
			failures = append(failures, fmt.Errorf("env %s has sealed data: set key in the env or state_key in the config", name))
			continue
		}
		ring := rings[path]
		if ring == nil {
			key, err := tfstate.ReadKey(path)
			if err != nil {
				failures = append(failures, fmt.Errorf("the state key of env %s: %w", name, err))
				continue
			}
			ring = tfstate.NewKeyring(key, previous...)
			rings[path] = ring
		}
		for _, kind := range rekeyKinds {
			result, err := rekeyKind(ctx, store, ring, name, kind, dryRun)
			report(result)
			if err != nil {
				failures = append(failures, fmt.Errorf("env %s, %s: %w", name, kind, err))
			}
		}
	}
	return errors.Join(failures...)
}

func rekeyKind(ctx context.Context, store *control.Store, ring *tfstate.Keyring, env string, kind control.SealedKind, dryRun bool) (RekeyResult, error) {
	result := RekeyResult{Env: env, Kind: kind}
	var failed, unopened error
	readErr := store.VisitSealed(ctx, kind, env, func(b control.SealedBlob) {
		var replacement []byte
		var current bool
		var err error
		switch kind {
		case control.SealedState:
			replacement, current, err = ring.RekeyState(b.Sealed, b.Env, b.Stack, b.Version, dryRun)
		case control.SealedPlan:
			replacement, current, err = ring.RekeyPlan(b.Sealed, b.PlanID, b.Env, b.Stack, dryRun)
		case control.SealedStateSet, control.SealedSerialSet:
			replacement, current, err = ring.RekeyIndexSecrets(b.Sealed, b.Env, b.Stack, b.Version, dryRun)
		}
		switch {
		case err != nil:
			result.Unopened++
			if unopened == nil {
				unopened = err
			}
		case current:
			result.Current++
		case dryRun:
			result.WouldReseal++
		default:
			swapped, err := store.ReplaceSealed(ctx, kind, b, replacement)
			switch {
			case err != nil:
				result.Failed++
				if failed == nil {
					failed = err
				}
			case swapped:
				result.Resealed++
			default:
				result.Raced++
			}
		}
	})
	return result, errors.Join(readErr, unopened, failed)
}
