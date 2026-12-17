package control_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// A migration stores nothing unless the serial it pulled is still the
// newest read of its stack@env on S3, has a secret set, no apply of the
// stack@env runs, and the stack@env has no state on the http backend and
// was not migrated. One that commits stores state version 1 with its set,
// the index, the mark, and the audit row, and the timer's list of stacks
// on S3 leaves the stack@env out.
func TestMigrateState(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		at := t0.Add(time.Hour)
		// put records serial of stack's state on S3, with a set when run
		// wrote it, and returns the read's place.
		put := func(stack string, serial int64, run string) int64 {
			t.Helper()
			var set []byte
			if run != "" {
				set = []byte("sealed set")
			}
			seq, err := s.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: stack, Lineage: "L", Serial: serial, From: serial - 1, RunID: run, SeenAt: at}, set)
			if err != nil {
				t.Fatal(err)
			}
			return seq
		}
		migration := func(stack string, serial, seq int64) control.StateMigrate {
			e := l.entry("adopt")
			e.Kind, e.Env, e.Stacks = "state-migrate", "prod", []string{stack}
			return control.StateMigrate{Env: "prod", Stack: stack, Lineage: "L", Serial: serial, Seq: seq, SHA256: "abc", Sealed: []byte("sealed state"), Set: []byte("sealed set"),
				Rows: []control.IndexRow{{Address: "random_pet.p", Type: "random_pet", Provider: "registry.opentofu.org/hashicorp/random", ID: "p-1"}}, Person: "gitlab/user/3003", At: at, Audit: e}
		}

		for i, tc := range []struct {
			name  string
			setup func(stack string) control.StateMigrate
			want  error
		}{
			{"a serial no apply wrote and no one adopted", func(stack string) control.StateMigrate {
				return migration(stack, 3, put(stack, 3, ""))
			}, control.ErrUnadopted},
			{"a read after the migration's", func(stack string) control.StateMigrate {
				seq := put(stack, 3, "RUN1")
				put(stack, 3, "")
				return migration(stack, 3, seq)
			}, control.ErrNotNewest},
			{"a newer serial", func(stack string) control.StateMigrate {
				put(stack, 3, "RUN1")
				return migration(stack, 3, put(stack, 4, "RUN2"))
			}, control.ErrNotNewest},
			{"a state version on the http backend", func(stack string) control.StateMigrate {
				m := migration(stack, 3, put(stack, 3, "RUN1"))
				if _, err := controltest.Raw(t, loc).ExecContext(ctx, `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed)
					VALUES ('prod', ?, 1, 1, 'H', 'x', 'RUN0', 0, ?)`, stack, []byte("s")); err != nil {
					t.Fatal(err)
				}
				return m
			}, control.ErrHTTPState},
			{"an apply that runs", func(stack string) control.StateMigrate {
				m := migration(stack, 3, put(stack, 3, "RUN1"))
				if _, err := l.begin(l.plan(stack, at, control.Ready), "RUN-"+stack, "", at); err != nil {
					t.Fatal(err)
				}
				return m
			}, control.ErrApplyRuns},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stack := fmt.Sprintf("stack%d", i)
				err := s.MigrateState(ctx, tc.setup(stack))
				if !errors.Is(err, tc.want) {
					t.Fatalf("got %v, want %v", err, tc.want)
				}
				if _, err := s.StateMigrationOf(ctx, "prod", stack); !errors.Is(err, control.ErrNotFound) {
					t.Fatalf("a refused migration marked the stack: %v", err)
				}
				if rows := controltest.Audit(t, loc, controltest.AuditFilter{Stack: stack}); slices.ContainsFunc(rows, func(e control.Entry) bool { return e.Kind == "state-migrate" }) {
					t.Fatalf("a refused migration wrote its audit row: %+v", rows)
				}
				if _, err := s.Index(ctx, "prod", stack); !errors.Is(err, control.ErrNotFound) {
					t.Fatalf("a refused migration indexed the stack: %v", err)
				}
			})
		}

		seq := put("app", 5, "RUN9")
		inS3 := func() bool {
			t.Helper()
			stacks, err := s.S3Stacks(ctx, 100)
			if err != nil {
				t.Fatal(err)
			}
			return slices.ContainsFunc(stacks, func(st control.S3Stack) bool { return st.Stack == "app" })
		}
		if !inS3() {
			t.Fatal("the timer does not list app@prod on S3 before the migration")
		}
		if h, err := s.StateHomeOf(ctx, "prod", "app"); err != nil || h.Migrated != nil || h.HTTP || h.S3Serial != 5 {
			t.Fatalf("app@prod before the migration: %+v %v", h, err)
		}
		if err := s.MigrateState(ctx, migration("app", 5, seq)); err != nil {
			t.Fatal(err)
		}
		h, err := s.StateHomeOf(ctx, "prod", "app")
		if err != nil || h.Migrated == nil || !h.HTTP || h.Migrated.Serial != 5 || h.Migrated.Lineage != "L" || h.Migrated.Person != "gitlab/user/3003" || !h.Migrated.At.Equal(at) {
			t.Fatalf("app@prod after the migration: %+v %v", h, err)
		}
		if v, err := s.LatestState(ctx, "prod", "app"); err != nil || v.Version != control.MigratedVersion || v.Serial != 5 || v.Lineage != "L" || v.SHA256 != "abc" || string(v.Sealed) != "sealed state" {
			t.Fatalf("the migrated state version: %+v %v", v, err)
		}
		if v, err := s.LatestStateHead(ctx, "prod", "app"); err != nil || v.Version != control.MigratedVersion || v.Serial != 5 || v.Lineage != "L" || v.SHA256 != "abc" || v.Sealed != nil {
			t.Fatalf("the head of the migrated state version: %+v %v", v, err)
		}
		if _, err := s.LatestStateHead(ctx, "prod", "nothing"); !errors.Is(err, control.ErrNotFound) {
			t.Fatalf("the head of a stack with no state version: %v", err)
		}
		if set, err := s.IndexSecrets(ctx, "prod", "app", control.MigratedVersion); err != nil || string(set) != "sealed set" {
			t.Fatalf("the migrated secret set: %q %v", set, err)
		}
		if ix, err := s.Index(ctx, "prod", "app"); err != nil || ix.Backend != control.BackendHTTP || ix.Version != 1 || len(ix.Rows) != 1 || ix.Rows[0].ID != "p-1" {
			t.Fatalf("the index after the migration: %+v %v", ix, err)
		}
		if rows := controltest.Audit(t, loc, controltest.AuditFilter{Stack: "app"}); !slices.ContainsFunc(rows, func(e control.Entry) bool { return e.Kind == "state-migrate" }) {
			t.Fatalf("the migration's audit row is missing: %+v", rows)
		}
		if inS3() {
			t.Fatal("the timer still lists app@prod on S3 after the migration")
		}
		if err := s.MigrateState(ctx, migration("app", 5, seq)); !errors.Is(err, control.ErrMigrated) {
			t.Fatalf("a second migration: %v, want %v", err, control.ErrMigrated)
		}
	})
}
