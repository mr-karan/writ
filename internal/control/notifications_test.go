package control_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

func TestNotificationStatus(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := context.Background()
		loc := e.New(t)
		s, err := control.Open(ctx, control.Options{Location: loc})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()

		t1 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		t2 := t1.Add(5 * time.Minute)
		t3 := t2.Add(5 * time.Minute)

		if err := s.RecordNotification(ctx, control.NotificationResult{Name: "ops-slack", Event: "drift", OK: true, At: t1}); err != nil {
			t.Fatalf("record ok: %v", err)
		}
		if err := s.RecordNotification(ctx, control.NotificationResult{Name: "ops-slack", Event: "apply-failed", Failed: 1, Err: "http status 502", At: t2}); err != nil {
			t.Fatalf("record fail: %v", err)
		}
		if err := s.RecordNotification(ctx, control.NotificationResult{Name: "pager", Event: "outside-write", Failed: 1, Err: "request timed out", At: t2}); err != nil {
			t.Fatalf("record pager fail: %v", err)
		}

		got, err := s.NotificationStatuses(ctx)
		if err != nil {
			t.Fatalf("NotificationStatuses: %v", err)
		}
		st := got["ops-slack"]
		if st.Name != "ops-slack" || st.Delivered != 1 || st.Failed != 1 || st.LastEvent != "apply-failed" ||
			!st.LastOKAt.Equal(t1) || !st.LastErrorAt.Equal(t2) || st.LastError != "http status 502" {
			t.Fatalf("ops-slack status = %+v", st)
		}
		pg := got["pager"]
		if pg.Delivered != 0 || pg.Failed != 1 || !pg.LastOKAt.IsZero() || !pg.LastErrorAt.Equal(t2) || pg.LastError != "request timed out" {
			t.Fatalf("pager status = %+v", pg)
		}

		// Subsequent success clears last_error while preserving counts.
		if err := s.RecordNotification(ctx, control.NotificationResult{Name: "pager", Event: "drift", Failed: 3, Err: "queue full: dropped 3 events", At: t3}); err != nil {
			t.Fatalf("record drops: %v", err)
		}
		if err := s.RecordNotification(ctx, control.NotificationResult{Name: "ops-slack", Event: "applied", OK: true, At: t3}); err != nil {
			t.Fatalf("record recovery: %v", err)
		}
		got, err = s.NotificationStatuses(ctx)
		if err != nil {
			t.Fatalf("NotificationStatuses after recovery: %v", err)
		}
		st = got["ops-slack"]
		if st.Delivered != 2 || st.Failed != 1 || st.LastEvent != "applied" || !st.LastOKAt.Equal(t3) || !st.LastErrorAt.IsZero() || st.LastError != "" {
			t.Fatalf("ops-slack after recovery = %+v", st)
		}
		if pg := got["pager"]; pg.Failed != 4 || pg.LastError != "queue full: dropped 3 events" {
			t.Fatalf("pager after drops = %+v", pg)
		}

		if e.Name != "postgres" {
			return
		}
		peeked, err := control.PeekNotificationStatuses(ctx, loc)
		if err != nil {
			t.Fatalf("peek: %v", err)
		}
		if p := peeked["ops-slack"]; p.Delivered != 2 || p.Failed != 1 || !p.LastOKAt.Equal(t3) {
			t.Fatalf("peeked ops-slack = %+v", p)
		}
		if p := peeked["pager"]; p.Failed != 4 || p.LastError != "queue full: dropped 3 events" {
			t.Fatalf("peeked pager = %+v", p)
		}
	})
}

func TestFinishDriftReturnsPreviousDriftStatus(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := context.Background()
		s, err := control.Open(ctx, control.Options{Location: e.New(t)})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()

		t0 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		const legacyError = "tofu plan exited with code 1"
		const reason = "provider denied access"
		const detailedError = reason + ", RequestID: request-first"
		steps := []struct {
			ref            string
			status         control.DriftStatus
			detail, reason string
			prev           control.PreviousDrift
		}{
			{ref: "DRIFT1", status: control.DriftFailed, detail: legacyError},
			{ref: "DRIFT2", status: control.DriftFailed, prev: control.PreviousDrift{Status: control.DriftFailed, Reason: legacyError}},
			{ref: "DRIFT3", status: control.DriftClean},
			{ref: "DRIFT4", status: control.DriftDrifted, prev: control.PreviousDrift{Status: control.DriftClean}},
			{ref: "DRIFT5", status: control.DriftFailed, detail: detailedError, reason: reason, prev: control.PreviousDrift{Status: control.DriftDrifted}},
			{ref: "DRIFT6", status: control.DriftFailed, prev: control.PreviousDrift{Status: control.DriftFailed, Reason: reason}},
			{ref: "DRIFT7", status: control.DriftDrifted, prev: control.PreviousDrift{Status: control.DriftDrifted}},
			{ref: "DRIFT8", status: control.DriftClean, prev: control.PreviousDrift{Status: control.DriftDrifted}},
			{ref: "DRIFT9", status: control.DriftFailed, prev: control.PreviousDrift{Status: control.DriftClean}},
			{ref: "DRIFT10", status: control.DriftClean, prev: control.PreviousDrift{Status: control.DriftClean}},
		}
		for i, st := range steps {
			at := t0.Add(time.Duration(i) * time.Minute)
			if err := s.BeginDrift(ctx, st.ref, "prod", "network", at); err != nil {
				t.Fatalf("BeginDrift %s: %v", st.ref, err)
			}
			stored, prev, err := s.FinishDrift(ctx, control.DriftCheck{
				Ref:    st.ref,
				Env:    "prod",
				Stack:  "network",
				Status: st.status,
				MadeAt: at.Add(10 * time.Second),
				Error:  st.detail,
				Reason: st.reason,
			})
			if err != nil {
				t.Fatalf("FinishDrift %s: %v", st.ref, err)
			}
			if !stored {
				t.Fatalf("step %s not stored", st.ref)
			}
			if prev != st.prev {
				t.Errorf("step %s (%s): prev = %+v, want %+v", st.ref, st.status, prev, st.prev)
			}
			c, err := s.DriftCheck(ctx, st.ref)
			if err != nil || c.Error != st.detail || c.Reason != st.reason {
				t.Errorf("step %s stored error %q, reason %q, err %v", st.ref, c.Error, c.Reason, err)
			}
		}
	})
}

// A drifted check that found only code changes reads as unapplied: no
// alert, no drift notification to seed, and no part of a run of drift.
// The stored status stays drifted.
func TestUnappliedDrift(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := context.Background()
		s, loc := controltest.Open(t, e)
		w := indexWrite("network", 1)
		if _, err := s.ReplaceIndex(ctx, w); err != nil {
			t.Fatal(err)
		}
		t0 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		made := func(i int) time.Time { return t0.Add(time.Duration(i)*time.Minute + 10*time.Second) }
		steps := []struct {
			status        control.DriftStatus
			outside, code int
			read          control.DriftStatus
			prev          control.DriftStatus
			since         int // the step whose check began the run of drift, -1 for none
		}{
			{control.DriftDrifted, 0, 2, control.DriftUnapplied, "", -1},
			{control.DriftDrifted, 1, 2, control.DriftDrifted, control.DriftUnapplied, 1},
			{control.DriftDrifted, 1, 0, control.DriftDrifted, control.DriftDrifted, 1},
			{control.DriftDrifted, 0, 1, control.DriftUnapplied, control.DriftDrifted, -1},
			{control.DriftDrifted, 2, 0, control.DriftDrifted, control.DriftUnapplied, 4},
			{control.DriftFailed, 0, 0, control.DriftFailed, control.DriftDrifted, -1},
			{control.DriftDrifted, 0, 1, control.DriftUnapplied, control.DriftDrifted, -1},
		}
		for i, st := range steps {
			ref := fmt.Sprintf("DRIFT%d", i)
			if err := s.BeginDrift(ctx, ref, "prod", "network", t0.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
			stored, prev, err := s.FinishDrift(ctx, control.DriftCheck{Ref: ref, Env: "prod", Stack: "network", Status: st.status, MadeAt: made(i), Outside: st.outside, Code: st.code})
			if err != nil || !stored {
				t.Fatalf("FinishDrift %s: %v, %v", ref, stored, err)
			}
			if prev.Status != st.prev {
				t.Errorf("step %d: prev %q, want %q", i, prev.Status, st.prev)
			}
			c, err := s.DriftCheck(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			var since time.Time
			if st.since >= 0 {
				since = made(st.since).Truncate(time.Millisecond)
			}
			if c.Status != st.read || !c.DriftedSince.Equal(since) {
				t.Errorf("step %d reads %q since %v, want %q since %v", i, c.Status, c.DriftedSince, st.read, since)
			}
			o, err := s.DriftOverview(ctx, 10, func(string, string) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			alert := st.read == control.DriftDrifted || st.read == control.DriftFailed
			if len(o.Targets) != 1 || o.Targets[0].Last != st.read || (len(o.Alerts["prod"]) == 1) != alert {
				t.Errorf("step %d: overview targets %+v, alerts %d; want %q, alert %v", i, o.Targets, len(o.Alerts["prod"]), st.read, alert)
			}
			seed, err := s.DriftNotificationTargets(ctx)
			if err != nil {
				t.Fatal(err)
			}
			// The newest check that planned decides, as a failed check
			// leaves drift found standing.
			want := st.read == control.DriftDrifted || st.status == control.DriftFailed && steps[i-1].read == control.DriftDrifted
			if (len(seed) == 1) != want {
				t.Errorf("step %d: notification targets %v, want drifted %v", i, seed, want)
			}
		}
		var stored string
		if err := controltest.Raw(t, loc).QueryRowContext(ctx, "SELECT status FROM drift_checks WHERE ref = 'DRIFT0'").Scan(&stored); err != nil || stored != "drifted" {
			t.Errorf("DRIFT0 stored as %q, %v; want drifted", stored, err)
		}
	})
}

func TestPeekNotificationStatusesDistinguishesMissingGrant(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	loc := controltest.Postgres.New(t)
	if _, err := control.PeekNotificationStatuses(ctx, loc); !errors.Is(err, control.ErrNotMigrated) {
		t.Fatalf("before migration: %v", err)
	}
	s, err := control.Open(ctx, control.Options{Location: loc})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	db := controltest.Raw(t, loc)
	exec := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	role := "peek_" + strings.ToLower(rand.Text())
	exec("CREATE ROLE " + role + " LOGIN")
	t.Cleanup(func() {
		exec("DROP OWNED BY " + role)
		exec("DROP ROLE " + role)
	})
	exec("GRANT USAGE ON SCHEMA " + control.Schema + " TO " + role)
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.User(role)
	if _, err := control.PeekNotificationStatuses(ctx, u.String()); err == nil || errors.Is(err, control.ErrNotMigrated) {
		t.Fatalf("without SELECT: want a database error, got %v", err)
	}
	exec("GRANT SELECT ON notification_status TO " + role)
	if _, err := control.PeekNotificationStatuses(ctx, u.String()); err != nil {
		t.Fatalf("with SELECT: %v", err)
	}
}
