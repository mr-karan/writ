package importer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mr-karan/writ/internal/addr"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/provider"
	"github.com/mr-karan/writ/internal/schema"
	"github.com/mr-karan/writ/internal/types"
	"github.com/mr-karan/writ/internal/value"
)

var queueSchema = &schema.Resource{
	Name: types.Name{Provider: "test", Type: "Queue"}, Wire: "test_queue", LegacySDK: true,
	Block: schema.Block{Attributes: []schema.Attribute{
		{Name: "name", Type: types.TString, Required: true},
		{Name: "mode", Type: types.TString, Optional: true},
		{Name: "prefix", Type: types.TString, Optional: true, Computed: true},
	}},
}

// queues is a provider of test_queue objects whose calls take time. The
// name of an object, its id, says what the provider does with it: "strict"
// rejects a prefix, "default" plans a mode for a config without one, and
// "refused" fails every plan. A call about the object fails names fails with
// that text, and a call about an object with a lower number takes longer.
type queues struct {
	fails map[string]string

	mu      sync.Mutex
	open    map[string]int // calls in flight by kind
	peak    int
	calls   map[string]int
	mixed   bool // a validation ran beside a plan
	stopAt  int  // the plan at which the provider exits, 0 for none
	stopped bool
}

func (q *queues) call(ctx context.Context, kind, id string) error {
	q.mu.Lock()
	q.calls[kind]++
	q.open[kind]++
	q.peak = max(q.peak, q.open["read"]+q.open["validate"]+q.open["plan"])
	q.mixed = q.mixed || q.open["validate"] > 0 && q.open["plan"] > 0
	q.stopped = q.stopped || q.stopAt > 0 && q.calls["plan"] == q.stopAt
	stopped := q.stopped
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.open[kind]--
		q.mu.Unlock()
	}()
	if stopped {
		return errors.New("the provider exited")
	}
	var n int
	fmt.Sscanf(id[strings.LastIndexByte(id, '-')+1:], "%d", &n)
	select {
	case <-time.After(time.Second + time.Duration(100-n)*time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}
	if text := q.fails[id]; text != "" && kind == "validate" {
		return errors.New(text)
	}
	return nil
}

func (q *queues) Read(ctx context.Context, _ types.Name, _ addr.Addr, id string) (Found, diag.List, error) {
	err := q.call(ctx, "read", id)
	return Found{Schema: queueSchema, State: value.ObjectVal(map[string]value.Value{
		"name": value.StringVal(id), "mode": value.StringVal(""), "prefix": value.StringVal("queue-"),
	})}, nil, err
}

func (q *queues) Validator(types.Name, addr.Addr) Validator {
	return func(ctx context.Context, _ string, config value.Value) ([]provider.Diag, error) {
		name := config.Get("name").AsString()
		if err := q.call(ctx, "validate", name); err != nil {
			return nil, err
		}
		if strings.HasPrefix(name, "strict") && !isNull(config.Get("prefix")) {
			return []provider.Diag{{Error: true, Path: value.Path{}.Attr("prefix"), Summary: name + " takes no prefix"}}, nil
		}
		return nil, nil
	}
}

func (q *queues) Planner(_ types.Name, _ addr.Addr, found Found) Planner {
	return func(ctx context.Context, config value.Value) (Plan, error) {
		name := config.Get("name").AsString()
		if err := q.call(ctx, "plan", name); err != nil {
			return Plan{}, err
		}
		switch {
		case strings.HasPrefix(name, "refused"):
			return Plan{}, errors.New("no plan")
		case strings.HasPrefix(name, "default") && isNull(config.Get("mode")):
			return Plan{Value: withField(found.State, "mode", value.StringVal("fifo"))}, nil
		}
		return Plan{Value: found.State}, nil
	}
}

func importQueues(ctx context.Context, q *queues, parallelism int, ids ...string) (*BulkResult, error) {
	q.open, q.calls = map[string]int{}, map[string]int{}
	return Bulk(ctx, BulkOptions{
		Selections: []Selection{{Type: queueSchema.Name, IDs: ids}}, Reader: q, Parallelism: parallelism, File: "imported.tf",
	})
}

func queueIDs(n int, kinds ...string) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("%s-%d", kinds[i%len(kinds)], i)
	}
	return ids
}

// TestBulkChecksInParallel requires that the provider calls after the reads
// run at once, at most as many as the reads, and that neither the code nor a
// problem depends on it.
func TestBulkChecksInParallel(t *testing.T) {
	ids := queueIDs(24, "plain", "strict", "default", "refused")
	type run struct {
		code     string
		problems []Problem
		took     time.Duration
		calls    int
	}
	var runs []run
	for _, par := range []int{1, 4} {
		synctest.Test(t, func(t *testing.T) {
			q, start := &queues{}, time.Now()
			res, err := importQueues(t.Context(), q, par, ids...)
			if err != nil {
				t.Fatal(err)
			}
			if par > 1 && q.peak != par {
				t.Errorf("parallelism %d: %d provider calls at once", par, q.peak)
			}
			if q.mixed {
				t.Error("a validation ran beside a plan, so what a problem says can depend on which ends first")
			}
			runs = append(runs, run{string(res.Code), res.Problems, time.Since(start), q.calls["validate"] + q.calls["plan"]})
		})
	}
	one, four := runs[0], runs[1]
	if one.code != four.code || !slices.Equal(one.problems, four.problems) {
		t.Errorf("the calls at once changed the result:\n%s\n%v\n---\n%s\n%v", one.code, one.problems, four.code, four.problems)
	}
	if len(one.problems) != 18 || one.calls != four.calls {
		t.Errorf("%d problems with %d and %d calls, want 18 problems and one count of calls", len(one.problems), one.calls, four.calls)
	}
	if four.took > one.took/2 {
		t.Errorf("four calls at once took %s, one at a time %s", four.took, one.took)
	}
}

// TestBulkCheckErrorIsTheFirstObjects requires the error of the first
// object that fails, also when a later one fails sooner, and no new call
// after an error.
func TestBulkCheckErrorIsTheFirstObjects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := &queues{fails: map[string]string{"plain-5": "first", "plain-6": "second"}}
		_, err := importQueues(t.Context(), q, 4, queueIDs(24, "plain")...)
		if err == nil || !strings.Contains(err.Error(), "first") {
			t.Errorf("err = %v, want the error of plain-5", err)
		}
		if q.calls["validate"] > 12 || q.calls["plan"] != 0 {
			t.Errorf("the import went on after the error: %v", q.calls)
		}
	})
}

// TestBulkStopsWhileItPlans requires that an import fails when its provider
// exits, or it is interrupted, during the last plan of the last object. Both
// fail the plan, which alone is only a note.
func TestBulkStopsWhileItPlans(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if _, err := importQueues(t.Context(), &queues{stopAt: 3}, 4, "default-0"); err == nil || !strings.Contains(err.Error(), "the provider exited") {
			t.Errorf("provider exits: err = %v", err)
		}
		// A read, a validation, two plans at once, a validation, and then
		// the third plan, each 1.1 s.
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		q := &queues{}
		if _, err := importQueues(ctx, q, 4, "default-0"); !errors.Is(err, context.DeadlineExceeded) || q.calls["plan"] != 3 {
			t.Errorf("interrupted: err = %v after %v", err, q.calls)
		}
	})
}
