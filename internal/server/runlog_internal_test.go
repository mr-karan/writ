package server

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// A read that waits gathers the lines of logPause into one answer, so an
// apply of many quick resources does not cost its reader a request a
// line. The pause never holds a read past its wait or the run's end.
func TestRunLogReadGathersLines(t *testing.T) {
	t.Parallel()
	const never = time.Hour
	for _, tc := range []struct {
		name string
		// writes are when OpenTofu writes each line, and done is when the
		// run ends, both counted from the read.
		writes     []time.Duration
		done, wait time.Duration
		lines      int
		took       time.Duration
	}{
		{"lines there before the read", []time.Duration{0, logPause / 5, logPause / 2, 2 * logPause}, never, time.Minute, 3, logPause},
		{"lines that arrive while it waits", []time.Duration{time.Second, time.Second + logPause/2, time.Second + 2*logPause}, never, time.Minute, 2, time.Second + logPause},
		{"the run ends in the pause", []time.Duration{0, logPause / 5}, logPause / 2, time.Minute, 2, logPause / 2},
		{"the run ends with no line", nil, time.Second, time.Minute, 0, time.Second},
		{"the wait passes with no line", nil, never, time.Second, 0, time.Second},
		{"the wait passes in the pause", []time.Duration{0}, never, logPause / 2, 1, logPause / 2},
		{"no wait", []time.Duration{0}, never, 0, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log, done := newRunLog(), make(chan struct{})
				for _, at := range tc.writes {
					if at == 0 {
						log.add(TofuApplyEvent{})
						continue
					}
					time.AfterFunc(at, func() { log.add(TofuApplyEvent{}) })
				}
				time.AfterFunc(tc.done, func() { close(done) })
				start := time.Now()
				events, total := log.hold(context.Background(), done, 0, tc.wait)
				if took := time.Since(start); len(events) != tc.lines || total != tc.lines || took != tc.took {
					t.Errorf("%d lines of %d after %s, want %d after %s", len(events), total, took, tc.lines, tc.took)
				}
			})
		})
	}
}
