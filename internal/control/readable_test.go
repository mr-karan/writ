package control_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// readableStacks are the stacks of the readable estate: names a literal,
// a glob of one part, a ** at either end, and a character class each
// match some of and miss others.
var readableStacks = []string{"web", "web2", "apps/api", "apps/api/v2", "apps", "data/pg", "data/eu/pg", "data", "net.core", "netXcore"}

// readableRows seeds n plans over three environments and every stack,
// a third of them ready, several a millisecond so ref breaks ties.
func readableRows(n int) []keepRow {
	var rows []keepRow
	for i := range n {
		r := keepRow{
			ref:    fmt.Sprintf("P%03d", i),
			env:    []string{"prod", "staging", "dev"}[i%3],
			stack:  readableStacks[i%len(readableStacks)],
			status: []string{"ready", "applied", "failed"}[i/3%3],
			at:     int64(1 + i/4),
		}
		rows = append(rows, r)
	}
	return rows
}

// readableScopes are the scopes the tests read under: what a caller with
// grants in some environments, or on some stacks, may read.
var readableScopes = map[string]*control.Readable{
	"prod only":      {Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}}},
	"one stack":      {Envs: []control.ReadableEnv{{Env: "staging", Stacks: []string{"web"}}}},
	"globs":          {Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"apps/*", "**/pg"}}, {Env: "dev", Stacks: []string{"data/**", "web?"}}}},
	"literal dot":    {Envs: []control.ReadableEnv{{Env: "dev", Stacks: []string{"net.core"}}, {Env: "prod", Stacks: []string{"net.core"}}, {Env: "staging", Stacks: []string{"net.core"}}}},
	"class":          {Envs: []control.ReadableEnv{{Env: "staging", Stacks: []string{"we[b]"}}, {Env: "prod", Stacks: []string{"apps"}}}},
	"every env":      {Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}, {Env: "staging", Stacks: []string{"**"}}, {Env: "dev", Stacks: []string{"**"}}}},
	"no environment": {},
	"env of no rows": {Envs: []control.ReadableEnv{{Env: "qa", Stacks: []string{"**"}}}},
}

// gives is the rule a Readable stands for, by authz.MatchStack.
func gives(r *control.Readable, env, stack string) bool {
	return slices.ContainsFunc(r.Envs, func(e control.ReadableEnv) bool {
		return e.Env == env && slices.ContainsFunc(e.Stacks, func(p string) bool { return authz.MatchStack(p, stack) })
	})
}

// exactSQL reports whether SQL alone matches r, with no character class.
func exactSQL(r *control.Readable) bool {
	for _, e := range r.Envs {
		for _, p := range e.Stacks {
			if strings.Contains(p, "[") {
				return false
			}
		}
	}
	return true
}

// TestPlansReadable pages plans of every environment and of one under
// each scope, and holds the pages to a model that keeps only the plans
// the scope gives. Where SQL matches the scope exactly, it pages with no
// keep at all, so a plan of an environment or stack the scope does not
// give can come back only if the SQL let it through.
func TestPlansReadable(t *testing.T) {
	// Not parallel: it sets a bound every store of the package reads.
	rows := readableRows(150)
	control.SetListBounds(t, 1, 5000)
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		seedKeepPlans(t, s, loc, rows)
		for name, scope := range readableScopes {
			var keep func(env, stack string) bool
			if !exactSQL(scope) {
				keep = func(env, stack string) bool { return gives(scope, env, stack) }
			}
			for _, env := range []string{"", "prod"} {
				for _, status := range []string{"", "ready", "failed"} {
					for _, limit := range []int{1, 4, 200} {
						want := modelPlans(rows, env, "", status, func(e, st string) bool { return gives(scope, e, st) })
						var got []string
						f := control.PlanFilter{Env: env, Status: status, Limit: limit, Readable: scope, Keep: keep}
						for range len(want) + 2 {
							page, next, err := s.Plans(ctx, f, t0)
							if err != nil {
								t.Fatal(err)
							}
							if len(page) > limit {
								t.Fatalf("%s env %q status %q limit %d: a page of %d", name, env, status, limit, len(page))
							}
							for _, p := range page {
								if !gives(scope, p.Env, p.Stack) {
									t.Fatalf("%s env %q status %q: listed %s of %s@%s, which the scope does not give", name, env, status, p.Ref, p.Stack, p.Env)
								}
							}
							got = append(got, refsOf(page)...)
							if next == "" {
								break
							}
							f.Cursor = next
						}
						if !slices.Equal(got, want) {
							t.Fatalf("%s env %q status %q limit %d: %v, want %v", name, env, status, limit, got, want)
						}
					}
				}
			}
		}
	})
}

// TestPlansScanBound pages plans when a call may read only a few, under a
// scope with a character class, which SQL matches as every stack of its
// environment so the keep drops plans after SQL: a page may come short
// with a cursor, and the pages together still list each matching plan
// once, in order.
func TestPlansScanBound(t *testing.T) {
	// Not parallel: it sets a bound every store of the package reads.
	rows := readableRows(90)
	control.SetListBounds(t, 1, 3)
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		seedKeepPlans(t, s, loc, rows)
		scope := readableScopes["class"]
		keep := func(env, stack string) bool { return gives(scope, env, stack) }
		for _, status := range []string{"", "ready"} {
			want := modelPlans(rows, "", "", status, keep)
			var got []string
			short := false
			f := control.PlanFilter{Status: status, Limit: 2, Readable: scope, Keep: keep}
			for range 200 {
				page, next, err := s.Plans(ctx, f, t0)
				if err != nil {
					t.Fatal(err)
				}
				short = short || len(page) < 2 && next != ""
				got = append(got, refsOf(page)...)
				if next == "" {
					break
				}
				f.Cursor = next
			}
			if !slices.Equal(got, want) {
				t.Fatalf("status %q: %v, want %v", status, got, want)
			}
			if !short {
				t.Fatalf("status %q: no page came short of the limit with a cursor, so the bound never held", status)
			}
		}
	})
}

// TestRunsReadable lists runs of every environment and of one under each
// scope, and holds each list and its more to a model.
func TestRunsReadable(t *testing.T) {
	// Not parallel: it sets a bound every store of the package reads.
	rows := readableRows(60)
	control.SetListBounds(t, 1, 5000)
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		raw := seedKeepPlans(t, s, loc, rows)
		for i, r := range rows {
			// Two runs a millisecond, so id breaks ties.
			if _, err := raw.ExecContext(ctx, `INSERT INTO runs (id, plan_id, env, stack, status, actor_issuer, actor_subject, actor_person, actor_display, actor, via, approvals, named_by, started_at)
				VALUES (?, ?, ?, ?, 'applied', 'gitlab', 'main', 'p', 'alice', '{}', 'job', '[]', 'plan', ?)`,
				fmt.Sprintf("RUN%03d", i), "id-"+r.ref, r.env, r.stack, t0.UnixMilli()+int64(i/2)); err != nil {
				t.Fatal(err)
			}
		}
		for name, scope := range readableScopes {
			var keep func(control.Run) bool
			if !exactSQL(scope) {
				keep = func(r control.Run) bool { return gives(scope, r.Env, r.Stack) }
			}
			for _, env := range []string{"", "staging"} {
				var want []string
				for i := len(rows) - 1; i >= 0; i-- {
					if (env == "" || rows[i].env == env) && gives(scope, rows[i].env, rows[i].stack) {
						want = append(want, fmt.Sprintf("RUN%03d", i))
					}
				}
				for _, limit := range []int{1, 3, 200} {
					runs, next, err := s.Runs(ctx, control.RunFilter{Env: env, Limit: limit, Readable: scope, Keep: keep})
					if err != nil {
						t.Fatal(err)
					}
					more := next != ""
					var got []string
					for _, r := range runs {
						got = append(got, r.ID)
					}
					end := min(limit, len(want))
					if !slices.Equal(got, want[:end]) || more != (len(want) > limit) {
						t.Errorf("%s env %q limit %d: %v more %v, want %v more %v", name, env, limit, got, more, want[:end], len(want) > limit)
					}
				}
			}
		}
		// Past the scan bound, a list that has not found its limit says
		// more may exist.
		control.SetListBounds(t, 1, 3)
		scope := readableScopes["class"]
		// SQL reads every staging run for the class, and the newest four
		// rows it reads hold one run the scope gives.
		runs, next, err := s.Runs(ctx, control.RunFilter{Limit: 3, Readable: scope, Keep: func(r control.Run) bool { return gives(scope, r.Env, r.Stack) }})
		more := next != ""
		if err != nil || !more || len(runs) != 1 {
			t.Fatalf("runs past the scan bound: %d runs, more %v, %v; want one and more set", len(runs), more, err)
		}
	})
}

// TestPatternRegexpInSQL holds the SQL match of every stack pattern of up
// to three parts to authz.MatchStack over names of up to three parts, on
// each engine: Postgres's ~ and the regexp function SQLite runs.
func TestPatternRegexpInSQL(t *testing.T) {
	t.Parallel()
	parts := []string{"a", "b", "ab", "a.b", "aXb", "a-b", "é"}
	var names, patterns []string
	level := []string{""}
	for range 3 {
		var next []string
		for _, prefix := range level {
			for _, p := range parts {
				next = append(next, strings.TrimPrefix(prefix+"/"+p, "/"))
			}
		}
		names, level = append(names, next...), next
	}
	level = []string{""}
	for range 3 {
		var next []string
		for _, prefix := range level {
			for _, p := range []string{"a", "*", "?", "**", "a*", "*b", "a.b", "é"} {
				next = append(next, strings.TrimPrefix(prefix+"/"+p, "/"))
			}
		}
		patterns, level = append(patterns, next...), next
	}
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		raw := controltest.Raw(t, loc)
		if _, err := raw.ExecContext(ctx, "CREATE TABLE names (stack text NOT NULL)"); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if _, err := raw.ExecContext(ctx, "INSERT INTO names (stack) VALUES (?)", n); err != nil {
				t.Fatal(err)
			}
		}
		for _, pat := range patterns {
			re, ok := authz.PatternRegexp(pat)
			if !ok {
				continue
			}
			rows, err := raw.QueryContext(ctx, "SELECT stack FROM names WHERE "+raw.Matches("stack")+" ORDER BY stack", re)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for rows.Next() {
				var n string
				if err := rows.Scan(&n); err != nil {
					t.Fatal(err)
				}
				got = append(got, n)
			}
			rows.Close()
			var want []string
			for _, n := range names {
				if authz.MatchStack(pat, n) {
					want = append(want, n)
				}
			}
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("%q as %q: SQL matches %v, MatchStack %v", pat, re, got, want)
			}
		}
	})
}
