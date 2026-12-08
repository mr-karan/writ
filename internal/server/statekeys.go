package server

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/tfstate"
)

func (cfg *Config) StateKeyPath(env Env) string {
	if env.Key != "" {
		return env.Key
	}
	return cfg.StateKey
}

func (cfg *Config) canCreateStateKeys() bool {
	return cfg.StateKey == "" && len(cfg.PreviousStateKeys) == 0
}

// CheckStateKeys verifies the key files that must exist before serving.
func (cfg *Config) CheckStateKeys() error {
	_, _, err := cfg.loadStateKeys(nil)
	return err
}

func (cfg *Config) loadStateKeys(devPaths []string) (map[string]*tfstate.Keyring, []*tfstate.Key, error) {
	previous, err := readPreviousStateKeys(cfg.PreviousStateKeys)
	if err != nil {
		return nil, nil, err
	}
	rings := make(map[string]*tfstate.Keyring)
	if cfg.canCreateStateKeys() {
		return rings, previous, nil
	}
	paths := devPaths
	if cfg.StateKey != "" {
		paths = append(paths, cfg.StateKey)
	}
	for _, env := range cfg.Envs {
		paths = append(paths, cfg.StateKeyPath(env))
	}
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		key, err := tfstate.ReadKey(path)
		if err != nil {
			return nil, nil, fmt.Errorf("current state key %q: %w", path, err)
		}
		rings[path] = tfstate.NewKeyring(key, previous...)
	}
	return rings, previous, nil
}

func readPreviousStateKeys(paths []string) ([]*tfstate.Key, error) {
	var keys []*tfstate.Key
	for _, path := range paths {
		key, err := tfstate.ReadKey(path)
		if err != nil {
			return nil, fmt.Errorf("previous_state_keys: %w", err)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// ParseRekeyConfig accepts the server config or a file that just specifies
// the database and its keys. The latter can point to a dev SQLite database.
func ParseRekeyConfig(file string, src []byte) (*Config, diag.List) {
	b, diags := parseHCL(file, src)
	if diags.HasErrors() {
		return nil, diags
	}
	d := &decoder{dir: filepath.Dir(file), src: src, diags: diags}
	var cfg *Config
	if _, ok := b.Attributes["url"]; ok {
		cfg = d.config(b)
	} else {
		cfg = &Config{Envs: map[string]Env{}}
		top, many := d.body(b, "the rekey config", shape{
			attrs: []string{"database", "state_key", "previous_state_keys"},
			named: []string{"env"},
		})
		d.stateKeys(top, cfg)
		d.envs(many["env"], cfg)
		if f, ok := top["database"]; ok {
			location := d.str(f.value, "database")
			if strings.Contains(location, "://") {
				cfg.Database = location
				if err := control.CheckURL(location); err != nil {
					d.errorf(f.value, "database: %v", err)
				}
			} else {
				cfg.Database = d.path(f.value, "database")
			}
		} else {
			d.errorf(b, "the rekey config needs database")
		}
		if cfg.StateKey == "" && len(cfg.Envs) == 0 {
			d.errorf(b, "the rekey config needs state_key or an env with key")
		}
	}
	if d.diags.HasErrors() {
		return nil, d.diags
	}
	return cfg, d.diags
}
