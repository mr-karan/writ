package server_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/tfstate"
)

func TestLiveServerReadsPreviousStateKey(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeKey := func(name string, b byte) *tfstate.Key {
		t.Helper()
		raw := bytes.Repeat([]byte{b}, tfstate.KeySize)
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		key, err := tfstate.NewKey(raw)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	current, previous := writeKey("current.key", 1), writeKey("previous.key", 2)
	runner := &fakeTofu{}
	f := tofuApplyFixtureEdit(t, runner, func(text string) string {
		text = strings.Replace(text, `  key = "prod.key"`, "", 1)
		return text + "\nstate_key = " + strconv.Quote(filepath.Join(dir, "current.key")) +
			"\nprevious_state_keys = [" + strconv.Quote(filepath.Join(dir, "previous.key")) + "]\n"
	})

	const env, stack, historical = "prod", "app", "a-secret-known-only-to-the-old-set"
	ctx := t.Context()
	db := controltest.Raw(t, f.loc)
	oldState := []byte(`{"version":4,"serial":0,"lineage":"lineage-1","resources":[]}`)
	if _, err := db.ExecContext(ctx, `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed, index_secrets)
		VALUES (?, ?, 1, 0, 'lineage-1', '', '', 0, ?, ?)`, env, stack,
		previous.SealState(oldState, env, stack, 1),
		previous.SealIndexSecrets([]string{historical}, env, stack, 1)); err != nil {
		t.Fatal(err)
	}

	plan, _ := f.planCommit(tofuFiles(), "main")
	if plan.Plan.Status != "ready" {
		t.Fatalf("planning against the previous key: %+v", plan.Plan)
	}
	runner.mu.Lock()
	readOldState := slices.Contains(runner.during, http.StatusOK)
	runner.mu.Unlock()
	if !readOldState {
		t.Fatal("the OpenTofu HTTP state GET did not open the old state")
	}
	id := plan.Plan.ID
	sealed, err := f.store.SavedPlan(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := current.OpenPlan(sealed, id, env, stack)
	if err != nil {
		t.Fatalf("the current key could not open a new saved plan: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE plans SET saved = ? WHERE id = ?", previous.SealPlan(saved, id, env, stack), id); err != nil {
		t.Fatal(err)
	}

	run := f.tofuRun(f.reviewer(), map[string]any{"plan": id})
	if run.Run.Status != "applied" {
		t.Fatalf("applying the old saved plan: %+v\n%s", run.Run, run.Text)
	}
	applied := runner.appliedSoFar()
	if len(applied) != 1 || !bytes.Equal(applied[0].saved, saved) {
		t.Fatal("apply did not receive the saved plan sealed with the previous key")
	}
	state, err := f.store.LatestState(ctx, env, stack)
	if err != nil || state.Version != 2 {
		t.Fatalf("new state version = %d, err %v", state.Version, err)
	}
	if plain, err := current.OpenState(state.Sealed, env, stack, state.Version); err != nil || !bytes.Contains(plain, []byte(`"serial":1`)) {
		t.Fatalf("the current key could not open the new state, err %v", err)
	}
	if _, err := previous.OpenState(state.Sealed, env, stack, state.Version); err == nil {
		t.Fatal("the previous key opened the new state")
	}
	set, err := f.store.IndexSecrets(ctx, env, stack, state.Version)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := current.OpenIndexSecrets(set, env, stack, state.Version)
	if err != nil || !slices.Contains(secrets, historical) {
		t.Fatalf("the new secret set did not carry forward the old secret, err %v", err)
	}
}
