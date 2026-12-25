package server

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
)

// A look refreshes no more than maxIndexRefresh stacks on S3, and those
// that wait take no place from those that are due. A look that the timer
// starts a moment early still finds the stacks due then.
func TestIndexLooksDue(t *testing.T) {
	t.Parallel()
	stacks := make([]control.S3Stack, maxIndexRefresh+10)
	for i := range stacks {
		stacks[i] = control.S3Stack{Env: "prod", Stack: fmt.Sprintf("s%02d", i), RunID: "RUN", Lineage: "L", Serial: 1}
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	looks := newIndexLooks()
	first := looks.due(stacks, at)
	if !slices.Equal(first, stacks[:maxIndexRefresh]) {
		t.Fatalf("the first look refreshes %v", first)
	}
	for range 2 {
		for _, st := range first {
			looks.refreshed(st, at, true)
		}
	}
	next := at.Add(indexEvery)
	if got := looks.due(stacks, next); !slices.Equal(got, stacks[maxIndexRefresh:]) {
		t.Errorf("the next look refreshes %v, want the stacks the first left", got)
	}
	if got := looks.due(first, next.Add(indexEvery-time.Second)); !slices.Equal(got, first) {
		t.Errorf("a look a second before the wait ends refreshes %d stacks, want %d", len(got), len(first))
	}
	// An empty state may be read for the last time, so it never waits.
	empty := stacks[0]
	empty.Empty = true
	for range 3 {
		looks.refreshed(empty, at, true)
	}
	if got := looks.due([]control.S3Stack{empty}, next); len(got) != 1 {
		t.Error("the next look leaves out an empty state")
	}
}
