package server

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/tfstate"
)

func TestMissingCurrentStateKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(*Config, string)
	}{
		{"shared key", func(cfg *Config, missing string) {
			cfg.StateKey = missing
		}},
		{"environment key during rotation", func(cfg *Config, missing string) {
			cfg.Envs["prod"] = Env{Name: "prod", Key: missing}
			cfg.PreviousStateKeys = []string{filepath.Join(cfg.Data, "previous.key")}
		}},
		{"dev key during rotation", func(cfg *Config, _ string) {
			cfg.Dev = true
			cfg.PreviousStateKeys = []string{filepath.Join(cfg.Data, "previous.key")}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Data: t.TempDir(), Envs: map[string]Env{"prod": {Name: "prod"}}}
			missing := DevKeyPath(cfg.Data, "prod")
			tc.edit(cfg, missing)
			for _, path := range cfg.PreviousStateKeys {
				if err := os.WriteFile(path, make([]byte, tfstate.KeySize), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			previous, err := readPreviousStateKeys(cfg.PreviousStateKeys)
			if err != nil {
				t.Fatal(err)
			}
			s := &Server{cfg: cfg, previousStateKeys: previous, stateKeys: map[string]*tfstate.Keyring{}}

			if _, err := s.stateKey("prod"); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("loading a missing key: %v, want file not found", err)
			}
			if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("refused lookup left a key at %s: %v", missing, err)
			}
		})
	}
}

func TestIsolationFilesIncludeAllStateKeys(t *testing.T) {
	t.Parallel()
	cfg := &Config{
		Data:              "/data",
		StateKey:          "/keys/shared",
		PreviousStateKeys: []string{"/keys/shared", "/keys/prod", "/keys/old"},
		Envs: map[string]Env{"prod": {
			Name:        "prod",
			Key:         "/keys/prod",
			ProviderEnv: map[string]string{"NB_PAT": "/secrets/pat"},
			MergeRequestPlans: &MergeRequestPlans{
				ProviderEnv: map[string]string{"NB_PAT": "/secrets/read_pat"},
				Refresh:     true,
			},
		}},
	}
	got := isolationFiles(cfg)
	for path, want := range map[string]string{
		"/keys/shared":      "state_key",
		"/keys/prod":        "the state key of env prod",
		"/keys/old":         "previous_state_keys",
		"/secrets/pat":      "provider_env NB_PAT of env prod",
		"/secrets/read_pat": "merge_request_plans.provider_env NB_PAT of env prod",
	} {
		if got[path] != want {
			t.Errorf("isolation label for %q = %q, want %q", path, got[path], want)
		}
	}
}

func TestStartupRequiresCurrentStateKeys(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, shared, override, missing string
		rotation, dev                   bool
	}{
		{name: "shared key", shared: "missing.key", missing: "missing.key"},
		{name: "key override", shared: "shared.key", override: "missing.key", missing: "missing.key"},
		{name: "unused shared key", shared: "missing.key", override: "override.key", missing: "missing.key"},
		{name: "previous keys without a shared key", override: "missing.key", rotation: true, missing: "missing.key"},
		{name: "shared key in dev", shared: "missing.key", dev: true, missing: "missing.key"},
		{name: "known dev environment during rotation", rotation: true, dev: true, missing: "keys/prod.key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			missing := filepath.Join(dir, tc.missing)
			keyPath := func(file string) string {
				t.Helper()
				if file == "" {
					return ""
				}
				path := filepath.Join(dir, file)
				if path != missing {
					if err := os.WriteFile(path, make([]byte, tfstate.KeySize), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return path
			}
			cfg := &Config{Dev: tc.dev, Data: dir, StateKey: keyPath(tc.shared)}
			if !tc.dev {
				cfg.Envs = map[string]Env{"prod": {Name: "prod", Key: keyPath(tc.override)}}
			}
			if tc.rotation {
				cfg.PreviousStateKeys = []string{keyPath("previous.key")}
			}

			store, loc := controltest.Open(t, controltest.Default())
			if tc.dev && tc.rotation {
				raw := controltest.Raw(t, loc)
				if _, err := raw.ExecContext(t.Context(), `INSERT INTO tfstate_versions
					(env, stack, version, serial, lineage, sha256, run_id, created_at, sealed)
					VALUES ('prod', 'app', 1, 1, 'lineage', '', '', 0, ?)`, []byte("stored state")); err != nil {
					t.Fatal(err)
				}
			}
			s, err := New(t.Context(), Options{Config: cfg, Store: store, DevUser: "tester", DevToken: strings.Repeat("x", 32)})
			if err == nil {
				s.Close()
				t.Fatal("the server started with a missing current key")
			}
			if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), missing) {
				t.Fatalf("startup error = %v, want missing key %q", err, missing)
			}
			if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("startup left a key at %s: %v", missing, err)
			}
		})
	}
}
