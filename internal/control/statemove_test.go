package control_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/sqldb"
)

func moveStateUnchanged(l *lifecycle, from, to string) (control.StateMoveResult, error) {
	return l.s.MoveState(l.t.Context(), control.StateMove{Env: "prod", From: from, To: to, Audit: l.entry("adopt"),
		Reseal: func(_ int64, state, set []byte) ([]byte, []byte, error) { return state, set, nil }})
}

func TestMoveStateRefusesS3Destination(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		if _, err := s.PutSerial(t.Context(), control.StateSerial{Env: "prod", Stack: "net", Lineage: "s3-lineage",
			Serial: 7, From: 6, RunID: "s3-apply", SeenAt: t0}, []byte("set")); err != nil {
			t.Fatal(err)
		}
		if _, err := moveStateUnchanged(l, "app", "net"); !errors.Is(err, control.ErrS3State) {
			t.Errorf("moving HTTP state onto live S3 state: %v", err)
		}
		h, err := s.StateHomeOf(t.Context(), "prod", "net")
		if err != nil || h.HTTP || h.S3Serial != 7 || h.Migrated != nil || h.MovedTo != "" {
			t.Errorf("destination after refusal: %+v, %v", h, err)
		}
		if v, err := s.LatestState(t.Context(), "prod", "app"); err != nil || v.Serial != 1 {
			t.Errorf("source after refusal: %+v, %v", v, err)
		}
	})
}

func TestRefusedStateMoveLeavesS3StackUsable(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := t.Context()
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		if _, err := s.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: "net", Lineage: "s3-lineage",
			Serial: 7, From: 6, RunID: "s3-apply", SeenAt: t0}, []byte("set")); err != nil {
			t.Fatal(err)
		}
		_, _ = moveStateUnchanged(l, "app", "net")
		_, _ = moveStateUnchanged(l, "net", "app")
		want := []control.S3Stack{{Env: "prod", Stack: "net", RunID: "s3-apply", Lineage: "s3-lineage", Serial: 7, HasSet: true}}
		if stacks, err := s.S3Stacks(ctx); err != nil || !slices.Equal(stacks, want) {
			t.Errorf("S3 refresh targets: %v, %v", stacks, err)
		}
		if err := s.CreatePlan(ctx, newPlan("REFNET", l.cfg, "prod", "net", t0), control.TokenUse{}, l.entry("plan")); err != nil {
			t.Errorf("plan of the S3 stack: %v", err)
		}
	})
}

func TestMoveStateRefusesUndoFromStackWithLiveS3State(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := t.Context()
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		if _, err := moveStateUnchanged(l, "app", "net"); err != nil {
			t.Fatal(err)
		}
		// An older server could record a serial after HTTP state moved in.
		if _, err := s.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: "net", Lineage: "s3-lineage",
			Serial: 7, From: 6, RunID: "s3-apply", SeenAt: t0}, []byte("set")); err != nil {
			t.Fatal(err)
		}
		if _, err := moveStateUnchanged(l, "net", "app"); !errors.Is(err, control.ErrS3MoveSource) {
			t.Errorf("undo from a stack with live S3 state: %v", err)
		}
		if err := s.CheckStateMoved(ctx, "prod", "net"); err != nil {
			t.Errorf("refused undo marked the S3 stack as moved away: %v", err)
		}
		if v, err := s.LatestState(ctx, "prod", "net"); err != nil || v.Serial != 1 {
			t.Errorf("refused undo changed the HTTP state: %+v, %v", v, err)
		}
	})
}

func migrateMoveSource(t *testing.T, l *lifecycle) {
	t.Helper()
	ctx := t.Context()
	seq, err := l.s.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: "app", Lineage: "lineage", Serial: 4,
		From: 3, RunID: "s3-apply", SeenAt: t0}, []byte("set"))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.s.MigrateState(ctx, control.StateMigrate{Env: "prod", Stack: "app", Lineage: "lineage", Serial: 4, Seq: seq,
		SHA256: "s", Sealed: []byte("v1"), Set: []byte("set"), At: t0, Audit: l.entry("adopt")}); err != nil {
		t.Fatal(err)
	}
}

func TestMoveStateReusePreservesS3Guard(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		migrateMoveSource(t, l)
		if _, err := moveStateUnchanged(l, "app", "web"); err != nil {
			t.Fatal(err)
		}
		writeState(t, l, "other", "second", 1)
		if _, err := moveStateUnchanged(l, "other", "app"); err != nil {
			t.Fatal(err)
		}
		h, err := s.StateHomeOf(t.Context(), "prod", "app")
		if err != nil || !h.HTTP || h.S3Serial != 4 || h.Migrated == nil || h.Migrated.Serial != 4 || h.MovedTo != "" {
			t.Errorf("reused destination lost its S3 guard: %+v, %v", h, err)
		}
		if stacks, err := s.S3Stacks(t.Context()); err != nil || len(stacks) != 0 {
			t.Errorf("S3 refresh targets: %v, %v", stacks, err)
		}
	})
}

func TestMoveStateUndoMigrated(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		migrateMoveSource(t, l)
		for _, names := range [][2]string{{"app", "web"}, {"web", "app"}} {
			if _, err := moveStateUnchanged(l, names[0], names[1]); err != nil {
				t.Fatalf("move %v: %v", names, err)
			}
		}
		for _, want := range []struct {
			stack, movedTo string
			http           bool
			s3Serial       int64
		}{{"app", "", true, 4}, {"web", "app", false, 0}} {
			h, err := s.StateHomeOf(t.Context(), "prod", want.stack)
			if err != nil || h.HTTP != want.http || h.MovedTo != want.movedTo || h.S3Serial != want.s3Serial ||
				h.Migrated == nil || h.Migrated.Serial != 4 {
				t.Errorf("state home of %s after undo: %+v, %v", want.stack, h, err)
			}
		}
	})
}

func TestMoveStateFollowsLatestName(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		for _, names := range [][2]string{{"app", "web"}, {"web", "service"}} {
			if _, err := moveStateUnchanged(l, names[0], names[1]); err != nil {
				t.Fatalf("move %v: %v", names, err)
			}
		}
		for _, old := range []string{"app", "web"} {
			err := s.CheckStateMoved(t.Context(), "prod", old)
			var moved *control.MovedStateError
			if !errors.As(err, &moved) || moved.To != "service" {
				t.Errorf("redirect from %s: %v", old, err)
			}
		}
		_, err := moveStateUnchanged(l, "app", "unused")
		var moved *control.MovedStateError
		if !errors.As(err, &moved) || moved.To != "service" {
			t.Errorf("repeated move from app: %v", err)
		}
	})
}

func TestMoveStateRefusesPlanAndApplyUnderOldName(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		plan := l.plan("app", t0, control.Ready)
		if _, err := moveStateUnchanged(l, "app", "web"); err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		for _, tt := range []struct {
			name string
			run  func() error
		}{
			{"plan", func() error {
				return s.CreatePlan(ctx, newPlan("REFAPP", l.cfg, "prod", "app", t0), control.TokenUse{}, l.entry("plan"))
			}},
			{"apply", func() error {
				_, err := l.begin(plan, "RUNAPP", "", t0)
				return err
			}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				err := tt.run()
				var moved *control.MovedStateError
				if !errors.As(err, &moved) || moved.To != "web" {
					t.Errorf("work under the old name: %v", err)
				}
			})
		}
	})
}

func TestMoveStateHistory(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := t.Context()
		l := newLifecycle(t, s)
		seq, err := s.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: "app", Lineage: "lineage", Serial: 4, From: 3, RunID: "initial", SeenAt: t0}, []byte("sealed set"))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.MigrateState(ctx, control.StateMigrate{Env: "prod", Stack: "app", Lineage: "lineage", Serial: 4, Seq: seq,
			SHA256: "state 4", Sealed: []byte("first version"), Set: []byte("first set"), At: t0, Audit: l.entry("adopt")}); err != nil {
			t.Fatal(err)
		}
		writeState(t, l, "app", "second", 5)
		if _, err := s.PutIndexSecrets(ctx, "prod", "app", "second", func(int64) []byte { return []byte("second set") }); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ReplaceIndex(ctx, control.IndexWrite{Env: "prod", Stack: "app", Backend: control.BackendHTTP, Version: 2, At: t0, Rows: []control.IndexRow{{Address: "terraform_data.app"}}}); err != nil {
			t.Fatal(err)
		}

		from, to := "app", "service"
		for range 2 {
			var versions []int64
			move := control.StateMove{Env: "prod", From: from, To: to, Audit: l.entry("adopt"),
				Reseal: func(version int64, state, set []byte) ([]byte, []byte, error) {
					versions = append(versions, version)
					if version == 1 && string(set) != "first set" || version == 2 && string(set) != "second set" {
						return nil, nil, fmt.Errorf("unexpected set for version %d", version)
					}
					return state, set, nil
				}}
			got, err := s.MoveState(ctx, move)
			if err != nil || got != (control.StateMoveResult{Version: 2, Serial: 5, Lineage: "lineage"}) || fmt.Sprint(versions) != "[1 2]" {
				t.Fatalf("move %+v, versions %v: %v", got, versions, err)
			}
			if old, err := s.LatestState(ctx, "prod", from); !errors.Is(err, control.ErrNotFound) {
				t.Fatalf("old state %+v: %v", old, err)
			}
			if v, err := s.LatestState(ctx, "prod", to); err != nil || v.Version != 2 || v.Serial != 5 || v.Lineage != "lineage" || v.RunID != "second" {
				t.Fatalf("new state %+v: %v", v, err)
			}
			if m, err := s.StateMigrationOf(ctx, "prod", to); err != nil || m.Serial != 4 || m.Lineage != "lineage" {
				t.Fatalf("migration %+v: %v", m, err)
			}
			if i, err := s.Index(ctx, "prod", to); err != nil || i.Version != 2 || len(i.Rows) != 1 || i.Rows[0].Address != "terraform_data.app" {
				t.Fatalf("index %+v: %v", i, err)
			}
			if err := s.CheckStateMoved(ctx, "prod", to); err != nil {
				t.Fatal(err)
			}
			from, to = to, from
		}
		if rows := controltest.Audit(t, loc, controltest.AuditFilter{Stack: "service"}); len(rows) != 2 || rows[0].Kind != "state-move" || rows[1].Kind != "state-move" {
			t.Fatalf("audit rows %+v", rows)
		}
	})
}

func TestMoveStateSerializesWithStateWrite(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := t.Context()
		raw := controltest.Raw(t, loc)
		contend := func(attempt func() error, release func()) error {
			t.Helper()
			if !sqldb.IsPostgres(loc) {
				// SQLite waits at BEGIN IMMEDIATE. Keep the first transaction
				// open through the busy timeout to prove the second tried to write.
				if err := attempt(); err == nil || !strings.Contains(err.Error(), "SQLITE_BUSY") {
					t.Fatalf("contending write returned %v, want SQLITE_BUSY", err)
				}
				release()
				return attempt()
			}
			done := make(chan error, 1)
			go func() { done <- attempt() }()
			wait, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for {
				var blocked bool
				err := raw.QueryRowContext(wait, `SELECT EXISTS (
					SELECT 1 FROM pg_stat_activity WHERE datname = current_database()
					AND wait_event_type = 'Lock' AND query LIKE 'INSERT INTO stack_turns%')`).Scan(&blocked)
				if err != nil {
					t.Fatal(err)
				}
				if blocked {
					release()
					return <-done
				}
				select {
				case err := <-done:
					t.Fatalf("contending write finished before waiting for its turn: %v", err)
				case <-wait.Done():
					t.Fatal("contending write never waited for its turn")
				case <-tick.C:
				}
			}
		}
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		auth := control.StateAuth{Hash: []byte("write-token"), RunID: "writing", Now: t0}
		if err := s.AddStateToken(ctx, auth.Hash, control.StateToken{RunID: auth.RunID, Env: "prod", Stack: "app", Scope: control.StateApply, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
			t.Fatal(err)
		}
		move := control.StateMove{Env: "prod", From: "app", To: "service", Audit: l.entry("adopt"),
			Reseal: func(_ int64, state, set []byte) ([]byte, []byte, error) { return state, set, nil }}
		lock := control.StateLock{ID: "writer-lock", RunID: auth.RunID, Info: "{}", At: t0}
		if _, err := s.LockState(ctx, auth, "prod", "app", lock, lockRow); err != nil {
			t.Fatal(err)
		}
		writeStarted, releaseWrite := make(chan struct{}), make(chan struct{})
		finishWrite := sync.OnceFunc(func() { close(releaseWrite) })
		defer finishWrite()
		writeDone := make(chan error, 1)
		go func() {
			writeDone <- s.PutState(ctx, control.StatePut{Env: "prod", Stack: "app", Auth: auth, LockID: lock.ID, Keep: 5,
				Version: control.StateVersion{Serial: 2, Lineage: "lineage", RunID: auth.RunID, At: t0},
				Seal: func(int64) []byte {
					close(writeStarted)
					<-releaseWrite
					return []byte("sealed")
				}, Audit: lockRow})
		}()
		select {
		case <-writeStarted:
		case err := <-writeDone:
			t.Fatalf("write stopped before sealing: %v", err)
		}
		if err := contend(func() error {
			_, err := s.MoveState(ctx, move)
			return err
		}, finishWrite); !errors.Is(err, control.ErrStateLocked) {
			t.Fatalf("move while the writer held the lock: %v", err)
		}
		if err := <-writeDone; err != nil {
			t.Fatal(err)
		}
		if err := s.EndStateRun(ctx, auth.RunID); err != nil {
			t.Fatal(err)
		}

		if err := s.AddStateToken(ctx, auth.Hash, control.StateToken{RunID: auth.RunID, Env: "prod", Stack: "app", Scope: control.StateApply, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
			t.Fatal(err)
		}
		moveStarted, releaseMove := make(chan struct{}), make(chan struct{})
		finishMove := sync.OnceFunc(func() { close(releaseMove) })
		defer finishMove()
		move.Reseal = func(version int64, state, set []byte) ([]byte, []byte, error) {
			if version == 1 {
				close(moveStarted)
				<-releaseMove
			}
			return state, set, nil
		}
		moveDone := make(chan error, 1)
		go func() {
			_, err := s.MoveState(ctx, move)
			moveDone <- err
		}()
		select {
		case <-moveStarted:
		case err := <-moveDone:
			t.Fatalf("move stopped before resealing: %v", err)
		}
		if err := contend(func() error {
			_, err := s.LockState(ctx, auth, "prod", "app", lock, lockRow)
			return err
		}, finishMove); !errors.Is(err, control.ErrStateRunEnded) {
			t.Fatalf("writer got a lock after the move: %v", err)
		}
		if err := <-moveDone; err != nil {
			t.Fatal(err)
		}
		if v, err := s.LatestState(ctx, "prod", "service"); err != nil || v.Version != 2 || v.Serial != 2 {
			t.Fatalf("move omitted the preceding write: %+v, %v", v, err)
		}
	})
}

func TestMoveStateRollsBackOnResealError(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		writeState(t, l, "app", "second", 2)
		damaged := errors.New("damaged ciphertext")
		_, err := s.MoveState(t.Context(), control.StateMove{Env: "prod", From: "app", To: "service", Audit: l.entry("adopt"),
			Reseal: func(version int64, state, set []byte) ([]byte, []byte, error) {
				if version == 2 {
					return nil, nil, damaged
				}
				return state, set, nil
			}})
		if !errors.Is(err, damaged) {
			t.Fatalf("move: %v", err)
		}
		if _, err := s.SealedState(t.Context(), "prod", "app", 1); err != nil {
			t.Fatalf("rollback lost the first version: %v", err)
		}
		if _, err := s.LatestState(t.Context(), "prod", "service"); !errors.Is(err, control.ErrNotFound) {
			t.Fatalf("rollback left destination state: %v", err)
		}
		if rows := controltest.Audit(t, loc, controltest.AuditFilter{Stack: "service"}); len(rows) != 0 {
			t.Fatalf("rollback wrote an audit row: %+v", rows)
		}
	})
}

func TestMoveStateRefusesActivePlanAndApply(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		writeState(t, l, "app", "first", 1)
		for _, stack := range []string{"app", "service"} {
			t.Run(stack, func(t *testing.T) {
				ctx := t.Context()
				at := t0.Add(time.Hour)
				m := control.StateMove{Env: "prod", From: "app", To: "service", Audit: l.entry("adopt"),
					Reseal: func(_ int64, state, set []byte) ([]byte, []byte, error) { return state, set, nil }}
				check := func(want error) {
					t.Helper()
					_, err := s.MoveState(ctx, m)
					var busy *control.StateMoveBusy
					if !errors.As(err, &busy) || busy.Stack != stack || !errors.Is(err, want) {
						t.Fatalf("move with %s busy returned %v, want %v", stack, err, want)
					}
				}
				ref := "planning-" + stack
				if err := s.CreatePlan(ctx, newPlan(ref, l.cfg, "prod", stack, at), control.TokenUse{}, l.entry("plan")); err != nil {
					t.Fatal(err)
				}
				check(control.ErrPlanRuns)
				if err := s.FinishPlan(ctx, ref, control.PlanResult{Status: control.Failed, MadeAt: at}, l.entry("plan")); err != nil {
					t.Fatal(err)
				}
				run, err := l.begin(l.plan(stack, at, control.Ready), "apply-"+stack, "", at)
				if err != nil {
					t.Fatal(err)
				}
				check(control.ErrApplyRuns)
				if _, err := s.FinishRun(ctx, run.ID, control.RunResult{Status: control.RunFailed, EndedAt: at}, l.entry("apply")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})
}
