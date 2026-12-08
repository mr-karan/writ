package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/control/pgtest"
	"github.com/mr-karan/writ/internal/tfstate"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

const rekeyTeam = `
url = "http://127.0.0.1:7340"
issuer "ci" {
  kind = "gitlab-ci"
  identity = "example"
  url = "https://example.invalid"
}
team "operators" {
  issuer = "ci"
  match = { project_id = ["42"] }
}
grant {
  teams = ["operators"]
  stacks = ["*"]
  envs = ["*"]
  can = ["plan"]
}
env "prod" {}
env "staging" {}
`

func TestServeCheckStateKeys(t *testing.T) {
	text := `database = "postgres://writ@/writ"` + "\n" + strings.Replace(rekeyTeam, `env "staging" {}`, `env "staging" { key = "staging.key" }`, 1)
	const rotation = "state_key = \"shared.key\"\nprevious_state_keys = [\"previous.key\"]\n"
	for _, tc := range []struct {
		name, prefix string
		keys         []string
		code         int
		missing      string
	}{
		{"fallback and override", rotation, []string{"previous.key", "staging.key"}, 1, "shared.key"},
		{"missing override", rotation, []string{"previous.key", "shared.key"}, 1, "staging.key"},
		{"files exist", rotation, []string{"previous.key", "shared.key", "staging.key"}, 0, ""},
		{"missing config", "", nil, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, "writ.hcl")
			for _, key := range tc.keys {
				if err := os.WriteFile(filepath.Join(dir, key), make([]byte, tfstate.KeySize), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(config, []byte(tc.prefix+text), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			if code := run([]string{"serve", "--config", config, "--check"}, &out, &stderr); code != tc.code {
				t.Fatalf("exit %d, want %d\n%s%s", code, tc.code, out.String(), stderr.String())
			}
			if tc.missing != "" {
				path := filepath.Join(dir, tc.missing)
				if !strings.Contains(stderr.String(), "current state key "+fmt.Sprintf("%q", path)) {
					t.Fatalf("missing state key %q was not reported: %s", path, stderr.String())
				}
				return
			}
			want := []string{"env prod needs a state key"}
			if tc.code == 0 {
				want = []string{
					fmt.Sprintf("env prod seals with state_key %q", filepath.Join(dir, "shared.key")),
					fmt.Sprintf("env staging seals with key %q", filepath.Join(dir, "staging.key")),
					"previous_state_keys is set (1)",
				}
			}
			for _, line := range want {
				if !strings.Contains(out.String(), line) {
					t.Fatalf("missing %q in %s", line, out.String())
				}
			}
		})
	}
}

func TestServeRekey(t *testing.T) {
	t.Setenv("WRIT_ENV", "prod")
	controltest.Each(t, func(t *testing.T, engine controltest.Engine) {
		ctx := t.Context()
		store, loc := controltest.Open(t, engine)
		raw := controltest.Raw(t, loc)
		dir := t.TempDir()
		keyFile := func(name string, b byte) *tfstate.Key {
			t.Helper()
			secret := bytes.Repeat([]byte{b}, tfstate.KeySize)
			if err := os.WriteFile(filepath.Join(dir, name+".key"), secret, 0o600); err != nil {
				t.Fatal(err)
			}
			key, err := tfstate.NewKey(secret)
			if err != nil {
				t.Fatal(err)
			}
			return key
		}
		current := keyFile("current", 1)
		prod := keyFile("prod", 2)
		staging := keyFile("staging", 3)
		missing := keyFile("missing", 4)
		config := filepath.Join(dir, "writ.hcl")
		configure := func(previous ...string) {
			t.Helper()
			text := fmt.Sprintf("database = %q\nstate_key = \"current.key\"\n", loc)
			if len(previous) > 0 {
				var paths []string
				for _, name := range previous {
					paths = append(paths, fmt.Sprintf("%q", name+".key"))
				}
				text += "previous_state_keys = [" + strings.Join(paths, ", ") + "]\n"
			}
			if engine.Name == "postgres" {
				text += rekeyTeam
			}
			if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		configure("prod", "staging")

		const stack = "app"
		plain, changed := []byte("original state"), []byte("state from a concurrent writer")
		secrets := []string{"secret set"}
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := raw.ExecContext(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		addState := func(env string, version int64, key *tfstate.Key, set []byte) []byte {
			t.Helper()
			sealed := key.SealState(plain, env, stack, version)
			exec(`INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed, index_secrets)
				VALUES (?, ?, ?, ?, 'lineage', '', '', 0, ?, ?)`, env, stack, version, version, sealed, set)
			return sealed
		}
		first := addState("prod", 1, prod, prod.SealIndexSecrets(secrets, "prod", stack, 1))
		addState("prod", 2, prod, nil)
		for version := int64(1); version <= 18; version++ {
			addState("staging", version, staging, nil)
		}
		unknown := addState("staging", 19, missing, nil)
		addState("staging", 20, current, nil)

		for _, lineage := range []string{"one", "two"} {
			exec(`INSERT INTO state_serials (env, stack, lineage, serial, run_id, from_serial, seen_at, read_seq, index_secrets)
				VALUES ('staging', ?, ?, 7, '', 7, 0, 1, ?)`, stack, lineage, staging.SealIndexSecrets(secrets, "staging", stack, 7))
		}
		configID, err := store.RecordConfig(ctx, "", "http://127.0.0.1:7340", "test", &authz.Policy{}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		addPlan := func(id, env, status string, tofuState any, saved []byte) {
			t.Helper()
			exec(`INSERT INTO plans (ref, id, status, env, stack, author_issuer, author_subject, author_person, author_display, author, teams, origin,
				requested_at, source_digest, config_id, tofu_state, saved)
				VALUES (?, ?, ?, ?, ?, '', '', '', '', '{}', '[]', '{}', 0, '', ?, ?, ?)`, id, id, status, env, stack, configID, tofuState, saved)
		}
		saved := []byte("saved plan")
		addPlan("ready", "prod", "pending", 0, prod.SealPlan(saved, "ready", "prod", stack))
		addPlan("failed", "staging", "failed", 0, staging.SealPlan(saved, "failed", "staging", stack))
		legacy := []byte("archived Writ-language plan")
		addPlan("legacy", "prod", "expired", nil, legacy)

		invoke := func(label string, wantCode int, flags ...string) string {
			t.Helper()
			var out, stderr bytes.Buffer
			code := run(append([]string{"serve", "rekey", "--config", config}, flags...), &out, &stderr)
			t.Logf("%s (exit %d)\n%s%s", label, code, out.String(), stderr.String())
			if code != wantCode {
				t.Fatalf("exit %d, want %d", code, wantCode)
			}
			return out.String()
		}
		contains := func(out, want string) {
			t.Helper()
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q", want)
			}
		}
		checkStateBytes := func(env string, version int64, want []byte) {
			t.Helper()
			got, err := store.SealedState(ctx, env, stack, version)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("unexpected ciphertext for %s version %d, err %v", env, version, err)
			}
		}
		out := invoke("selected environment dry run", 0, "--dry-run", "--env", "prod")
		contains(out, "env prod, HTTP state: 0 already current, 0 resealed, 0 raced, 0 opened by no key, 0 failed, 2 would reseal")
		if strings.Contains(out, "env staging") {
			t.Fatal("rekey reported an environment outside --env")
		}
		checkStateBytes("prod", 1, first)
		out = invoke("dry run with missing key", 1, "--dry-run")
		contains(out, "env staging, HTTP state: 1 already current, 0 resealed, 0 raced, 1 opened by no key, 0 failed, 18 would reseal")
		checkStateBytes("staging", 19, unknown)

		// Versions 1 and 2 are read in the same batch. A writer changes
		// version 2 after that read and before rekey reaches its CAS.
		newer := current.SealState(changed, "prod", stack, 2)
		if engine.Name == "postgres" {
			exec(fmt.Sprintf(`CREATE FUNCTION change_second_version() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN
					UPDATE tfstate_versions SET sealed = decode('%x', 'hex')
						WHERE env = 'prod' AND stack = 'app' AND version = 2;
					RETURN NULL;
				END;
			$$`, newer))
			exec(`CREATE TRIGGER concurrent_writer AFTER UPDATE OF sealed ON tfstate_versions
				FOR EACH ROW WHEN (NEW.env = 'prod' AND NEW.version = 1)
				EXECUTE FUNCTION change_second_version()`)
		} else {
			exec(fmt.Sprintf(`CREATE TRIGGER concurrent_writer AFTER UPDATE OF sealed ON tfstate_versions
				WHEN NEW.env = 'prod' AND NEW.version = 1 BEGIN
					UPDATE tfstate_versions SET sealed = X'%x' WHERE env = 'prod' AND stack = 'app' AND version = 2;
				END`, newer))
		}
		out = invoke("rekey with missing key", 1)
		contains(out, "env prod, HTTP state: 0 already current, 1 resealed, 1 raced, 0 opened by no key, 0 failed")
		contains(out, "env staging, HTTP state: 1 already current, 18 resealed, 0 raced, 1 opened by no key, 0 failed")
		checkStateBytes("staging", 19, unknown)
		checkStateBytes("prod", 2, newer)

		configure("prod", "staging", "missing")
		out = invoke("retry with all keys", 0)
		contains(out, "env staging, HTTP state: 19 already current, 1 resealed, 0 raced, 0 opened by no key, 0 failed")
		configure()
		out = invoke("verification pass with only the current key", 0)
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			contains(line, "0 resealed, 0 raced, 0 opened by no key, 0 failed")
		}
		contains(out, "env staging, HTTP state: 20 already current")
		contains(out, "env prod, HTTP secret sets: 1 already current")
		contains(out, "env staging, S3 secret sets: 2 already current")
		for _, p := range []struct{ id, env string }{{"ready", "prod"}, {"failed", "staging"}} {
			blob, err := store.SavedPlan(ctx, p.id)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := current.OpenPlan(blob, p.id, p.env, stack); err != nil || !bytes.Equal(got, saved) {
				t.Fatalf("saved plan %s changed or was unreadable, err %v", p.id, err)
			}
		}
		for _, lineage := range []string{"one", "two"} {
			blob, err := store.SerialSecrets(ctx, "staging", stack, lineage, 7)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := current.OpenIndexSecrets(blob, "staging", stack, 7); err != nil || !slices.Equal(got, secrets) {
				t.Fatalf("secret set for lineage %s changed or was unreadable, err %v", lineage, err)
			}
		}
		if got, err := store.SavedPlan(ctx, "legacy"); err != nil || !bytes.Equal(got, legacy) {
			t.Fatalf("archived plan changed, err %v", err)
		}
	})
}
