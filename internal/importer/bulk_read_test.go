package importer

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mr-karan/writ/internal/addr"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/types"
)

// journal is queues that records which types it read at once.
type journal struct {
	*queues
	reading map[types.Name]int
	beside  map[string]bool // two types, in order, with reads at once
}

func (j *journal) Read(ctx context.Context, typ types.Name, via addr.Addr, id string) (Found, diag.List, error) {
	j.mu.Lock()
	for other, n := range j.reading {
		if n > 0 && other != typ {
			j.beside[min(other.Type, typ.Type)+" "+max(other.Type, typ.Type)] = true
		}
	}
	j.reading[typ]++
	j.mu.Unlock()
	defer func() {
		j.mu.Lock()
		j.reading[typ]--
		j.mu.Unlock()
	}()
	return j.queues.Read(ctx, typ, via, id)
}

func readSelections(t *testing.T, sels []Selection) (*journal, time.Duration, error) {
	t.Helper()
	j := &journal{queues: &queues{open: map[string]int{}, calls: map[string]int{}}, reading: map[types.Name]int{}, beside: map[string]bool{}}
	start := time.Now()
	_, err := readAll(t.Context(), BulkOptions{Selections: sels, Reader: j, Parallelism: 4, MaxObjects: 100}, &BulkResult{})
	return j, time.Since(start), err
}

// TestBulkReadsShortSelectionsTogether requires that selections of one
// object take as long as one selection of all the objects.
func TestBulkReadsShortSelectionsTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sels []Selection
		for i := range 12 {
			sels = append(sels, Selection{Type: types.Name{Provider: "test", Type: fmt.Sprintf("Queue%d", i)}, IDs: []string{fmt.Sprintf("plain-%d", i)}})
		}
		j, took, err := readSelections(t, sels)
		if err != nil {
			t.Fatal(err)
		}
		if j.peak != 4 || took > 4*time.Second {
			t.Errorf("12 selections took %s with %d reads at once, want three rounds of 4 reads", took, j.peak)
		}
	})
}

// TestBulkReadsWait requires that a selection that derives its ids waits for
// the objects it reads, and that objects that can hold a secret are read
// beside no others.
func TestBulkReadsWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		name := func(s string) types.Name { return types.Name{Provider: "test", Type: s} }
		id, err := ParseTemplate("{parent.name}-1")
		if err != nil {
			t.Fatal(err)
		}
		j, _, err := readSelections(t, []Selection{
			{Type: name("Queue"), IDs: []string{"plain-0"}},
			{Type: name("Topic"), IDs: []string{"topic-0"}},
			{Type: name("Policy"), From: name("Queue"), ID: id},
			{Type: name("Rule"), From: name("Topic"), ID: id},
			{Type: name("Password"), IDs: []string{"secret-0"}, Secret: true},
			{Type: name("Alarm"), IDs: []string{"alarm-0"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := map[string]bool{"Queue Topic": true, "Policy Rule": true}; fmt.Sprint(j.beside) != fmt.Sprint(want) || j.calls["read"] != 6 {
			t.Errorf("%d reads, at once %v, want 6 and %v", j.calls["read"], j.beside, want)
		}
	})
}

// TestBulkReadErrorsKeepTheirOrder requires the error of the first
// selection that has one, as when each is read in turn.
func TestBulkReadErrorsKeepTheirOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := types.Name{Provider: "test", Type: "Queue"}
		_, _, err := readSelections(t, []Selection{
			{Type: queue, IDs: []string{"plain-0", "plain-1"}},
			{Type: queue, IDs: []string{"plain-0"}},
		})
		if dup, ok := errors.AsType[*DuplicateError](err); !ok || dup.Read || dup.Again != "objects[1].ids[0]" {
			t.Errorf("err = %v, want the repeated id", err)
		}
		// The second selection is wrong before any read, and the first only
		// once its objects are read.
		same := &sameQueue{}
		_, err = readAll(t.Context(), BulkOptions{Reader: same, Parallelism: 4, MaxObjects: 100, Selections: []Selection{
			{Type: queue, IDs: []string{"a", "b"}},
			{Type: queue, IDs: []string{"a"}},
		}}, &BulkResult{})
		if dup, ok := errors.AsType[*DuplicateError](err); !ok || !dup.Read || dup.Again != "objects[0].ids[1]" {
			t.Errorf("err = %v, want the two ids of one object", err)
		}
	})
}

// sameQueue reads one object for every id.
type sameQueue struct{ Reader }

func (sameQueue) Read(ctx context.Context, typ types.Name, via addr.Addr, _ string) (Found, diag.List, error) {
	return (&queues{open: map[string]int{}, calls: map[string]int{}}).Read(ctx, typ, via, "plain-0")
}
