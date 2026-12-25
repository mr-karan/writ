package importer

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
)

// checkObjects asks the providers whether they accept the code of each
// object and plan no change for it. It leaves out of the code what a
// provider proves it may, and returns the problems in the order of nodes.
//
// It asks about at most opts.Parallelism objects at a time, and about half
// as many where each takes two calls at once, so a provider never has more
// calls open than while Bulk reads.
//
// Each step ends for every object before the next one starts. Writ withholds
// a provider's text once its process holds a secret, and an answer to a plan
// can give it one, so a validation beside a plan would show or withhold its
// text by which call ended first.
func checkObjects(ctx context.Context, opts BulkOptions, nodes []*bnode) ([]Problem, error) {
	ss := indexSources(innerNodes(nodes))
	disabled, rest := make([][]Problem, len(nodes)), make([][]Problem, len(nodes))
	restored := make([]bool, len(nodes))
	for _, step := range []struct {
		calls int // the most calls about one object at once
		into  [][]Problem
		ask   func(i int, n *bnode, ask Validator) ([]Problem, error)
	}{
		{1, disabled, func(_ int, n *bnode, _ Validator) ([]Problem, error) {
			if n.writeOnly {
				return nil, nil
			}
			return omitDisabled(ctx, n.node)
		}},
		{1, rest, func(_ int, n *bnode, ask Validator) ([]Problem, error) {
			if n.writeOnly {
				return nil, nil
			}
			return validate(ctx, ask, n.node, ss)
		}},
		{2, rest, func(i int, n *bnode, _ Validator) (ps []Problem, _ error) {
			ps, restored[i] = prove(ctx, n.node, n.writeOnly)
			return ps, nil
		}},
		{1, rest, func(i int, n *bnode, ask Validator) ([]Problem, error) {
			if !restored[i] {
				return nil, nil
			}
			return validate(ctx, ask, n.node, ss)
		}},
		{1, rest, func(_ int, n *bnode, ask Validator) ([]Problem, error) {
			if n.writeOnly {
				return nil, nil
			}
			return planConfig(ctx, ask, n.node)
		}},
		// A failed plan is only a note, and a provider that stopped fails
		// every plan. It fails this call too, which fails the import.
		{1, rest, func(_ int, n *bnode, ask Validator) ([]Problem, error) {
			if !n.planFailed {
				return nil, nil
			}
			_, err := ask(ctx, n.schema.Wire, n.config)
			return nil, n.subject().Error(err, n.redactor())
		}},
	} {
		err := each(ctx, opts.Parallelism/step.calls, len(nodes), func(i int) error {
			n := nodes[i]
			ps, err := step.ask(i, n, opts.Reader.Validator(n.typ, n.via))
			step.into[i] = append(step.into[i], ps...)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return slices.Concat(slices.Concat(disabled...), slices.Concat(rest...)), nil
}

// each calls fn for 0 to n-1 in order, at most parallelism at a time. The
// first error stops the calls that have not started, and each waits for the
// others. Every lower number has started by then, so the error it returns,
// the one of the lowest number, does not depend on which call ended first.
func each(ctx context.Context, parallelism, n int, fn func(i int) error) error {
	errs := make([]error, n)
	var next atomic.Int64
	var failed atomic.Bool
	var wg sync.WaitGroup
	for range min(max(parallelism, 1), n) {
		wg.Go(func() {
			for ctx.Err() == nil && !failed.Load() {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if errs[i] = fn(i); errs[i] != nil {
					failed.Store(true)
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
