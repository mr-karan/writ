package control_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// requests are the request ids of rows of kind "t", in order, so a test
// sees only the rows it wrote and not those its fixtures wrote.
func requests(rows []control.Entry) string {
	var out []string
	for _, e := range rows {
		if e.Kind == "t" {
			out = append(out, e.Request)
		}
	}
	return strings.Join(out, " ")
}

func TestAuditRowsFilters(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		id := l.plan("network", t0, control.Ready)
		p, err := s.Plan(ctx, id, t0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.begin(id, "RUN1", "", t0); err != nil {
			t.Fatal(err)
		}
		rows := []control.Entry{
			{Request: "a", Env: "prod", Stacks: []string{"network"}, Plan: p.Ref, Person: "gitlab/user/1", Op: "plan"},
			{Request: "b", Env: "prod", Stacks: []string{"network"}, Plan: id, Person: "gitlab/user/2", Op: "approve"},
			{Request: "c", Env: "prod", Stacks: []string{"network"}, Plan: id, Run: "RUN1", Person: "gitlab/user/1", Op: "apply"},
			{Request: "d", Env: "prod", Stacks: []string{"network"}, Run: "RUN1", Op: "state-write"},
			{Request: "e", Env: "prod", Stacks: []string{"app", "network"}, Person: "gitlab/user/2", Op: "read"},
			{Request: "f", Env: "staging", Stacks: []string{"network"}, Person: "gitlab/user/1", Op: "read"},
			{Request: "g", Op: "admin"},
		}
		for i, e := range rows {
			e.At, e.Kind, e.Decision = t0.Add(time.Duration(i)*time.Minute), "t", control.Allowed
			if err := s.Audit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		for _, tc := range []struct {
			name string
			f    control.AuditFilter
			want string
		}{
			{"every row, newest first", control.AuditFilter{}, "g f e d c b a"},
			{"a plan by its id: its ref, its id, and its run", control.AuditFilter{Plan: id}, "d c b a"},
			{"a plan by its ref", control.AuditFilter{Plan: p.Ref}, "d c b a"},
			{"a plan writ serve no longer keeps", control.AuditFilter{Plan: "0123456789abcdef0123456789abcdef"}, ""},
			{"a run", control.AuditFilter{Run: "RUN1"}, "d c"},
			{"an environment", control.AuditFilter{Env: "staging"}, "f"},
			{"a stack in an environment", control.AuditFilter{Env: "prod", Stack: "app"}, "e"},
			{"a stack named with another", control.AuditFilter{Env: "prod", Stack: "network"}, "e d c b a"},
			{"a person", control.AuditFilter{Person: "gitlab/user/2"}, "e b"},
			{"an operation", control.AuditFilter{Op: "read"}, "f e"},
			{"since is inclusive", control.AuditFilter{Since: t0.Add(5 * time.Minute)}, "g f"},
			{"until is exclusive", control.AuditFilter{Until: t0.Add(2 * time.Minute)}, "b a"},
			{"since and until", control.AuditFilter{Since: t0.Add(time.Minute), Until: t0.Add(3 * time.Minute)}, "c b"},
			{"filters combine", control.AuditFilter{Env: "prod", Person: "gitlab/user/1"}, "c a"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.f.Limit = 100
				got, next, err := s.AuditRows(ctx, tc.f)
				if err != nil {
					t.Fatal(err)
				}
				if requests(got) != tc.want || next != "" {
					t.Fatalf("rows %q next %q, want %q", requests(got), next, tc.want)
				}
			})
		}
		got, _, err := s.AuditRows(ctx, control.AuditFilter{Run: "RUN1", Limit: 1})
		if err != nil || len(got) != 1 {
			t.Fatalf("one row: %+v %v", got, err)
		}
		if e := got[0]; e.Request != "d" || !e.At.Equal(t0.Add(3*time.Minute)) || e.Op != "state-write" || e.Env != "prod" || strings.Join(e.Stacks, ",") != "network" || e.Decision != control.Allowed {
			t.Fatalf("the row read back: %+v", e)
		}
	})
}

// Pages follow each other with no row twice or missing, rows of the same
// millisecond included, and rows Keep drops take no place.
func TestAuditRowsPages(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		names := "abcdefghij"
		for i, r := range names {
			// Two rows share each millisecond, so the order within one
			// comes from the row's id.
			e := control.Entry{At: t0.Add(time.Duration(i/2) * time.Millisecond), Request: string(r), Kind: "t", Decision: control.Allowed, Env: "prod", Stacks: []string{"a"}}
			if i%3 == 0 {
				e.Stacks = []string{"hidden"}
			}
			if err := s.Audit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		pages := func(keep func(control.Entry) bool) []string {
			t.Helper()
			var out []string
			cursor := ""
			for range 20 {
				got, next, err := s.AuditRows(ctx, control.AuditFilter{Limit: 3, Cursor: cursor, Keep: keep})
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, requests(got))
				if next == "" {
					return out
				}
				cursor = next
			}
			t.Fatal("the pages never end")
			return nil
		}
		if got := strings.Join(pages(nil), "|"); got != "j i h|g f e|d c b|a" {
			t.Fatalf("pages %q", got)
		}
		visible := func(e control.Entry) bool { return e.Stacks[0] != "hidden" }
		if got := strings.Join(pages(visible), "|"); got != "i h f|e c b" {
			t.Fatalf("pages of the rows Keep keeps %q", got)
		}
		if _, _, err := s.AuditRows(ctx, control.AuditFilter{Limit: 2, Cursor: "garbage"}); !errors.Is(err, control.ErrBadCursor) {
			t.Fatalf("bad cursor: %v", err)
		}
	})
}

// A filter with no limit reads a page of AuditLimit rows, with and
// without Keep, and a cursor to the rest.
func TestAuditRowsDefaultLimit(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		for i := range control.AuditLimit + 1 {
			e := control.Entry{At: t0.Add(time.Duration(i) * time.Millisecond), Request: fmt.Sprint(i), Kind: "t", Decision: control.Allowed}
			if err := s.Audit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		keepAll := func(control.Entry) bool { return true }
		for name, keep := range map[string]func(control.Entry) bool{"without Keep": nil, "with Keep": keepAll} {
			t.Run(name, func(t *testing.T) {
				for _, limit := range []int{0, -1} {
					got, next, err := s.AuditRows(ctx, control.AuditFilter{Limit: limit, Keep: keep})
					if err != nil || len(got) != control.AuditLimit || next == "" {
						t.Fatalf("limit %d: %d rows, next %q, %v; want %d rows and a cursor", limit, len(got), next, err, control.AuditLimit)
					}
					rest, next, err := s.AuditRows(ctx, control.AuditFilter{Limit: limit, Keep: keep, Cursor: next})
					if err != nil || requests(rest) != "0" || next != "" {
						t.Fatalf("limit %d, second page: %q, next %q, %v", limit, requests(rest), next, err)
					}
				}
			})
		}
	})
}

// A caller that may see none of the rows reads at most AuditScan of them
// for one page, and gets a cursor past them.
func TestAuditRowsScanIsBounded(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		db := controltest.Raw(t, loc)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := range control.AuditScan + 1 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO audit (at, request, kind, decision) VALUES (?, ?, 'n', 'none')", t0.UnixMilli()+int64(i), "r"); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		seen := 0
		keep := func(control.Entry) bool { seen++; return false }
		got, next, err := s.AuditRows(ctx, control.AuditFilter{Limit: 50, Keep: keep})
		if err != nil || len(got) != 0 || next == "" || seen != control.AuditScan {
			t.Fatalf("first page: %d rows, next %q, %d rows read, %v", len(got), next, seen, err)
		}
		seen = 0
		got, next, err = s.AuditRows(ctx, control.AuditFilter{Limit: 50, Keep: keep, Cursor: next})
		if err != nil || len(got) != 0 || next != "" || seen != 1 {
			t.Fatalf("second page: %d rows, next %q, %d rows read, %v", len(got), next, seen, err)
		}
	})
}

// A row that names more stacks than one statement writes, one of them
// twice, is found under each of them, the first and the last included.
func TestAuditRowOfManyStacks(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		stacks := []string{"stack-0000"}
		for i := range 1201 {
			stacks = append(stacks, fmt.Sprintf("stack-%04d", i))
		}
		for i, e := range []control.Entry{{Request: "many", Stacks: stacks}, {Request: "one", Stacks: []string{"stack-0700"}}, {Request: "none"}} {
			e.At, e.Kind, e.Decision = t0.Add(time.Duration(i)*time.Minute), "t", control.Allowed
			if err := s.Audit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		for stack, want := range map[string]string{"stack-0000": "many", "stack-0499": "many", "stack-0500": "many", "stack-0700": "one many", "stack-1200": "many", "stack-1201": ""} {
			rows, _, err := s.AuditRows(ctx, control.AuditFilter{Stack: stack, Limit: 10})
			if err != nil || requests(rows) != want {
				t.Errorf("rows of %s: %q, %v, want %q", stack, requests(rows), err, want)
			}
		}
		rows, _, err := s.AuditRows(ctx, control.AuditFilter{Limit: 10})
		if err != nil || len(rows) < 3 {
			t.Fatalf("%d rows, %v", len(rows), err)
		}
		for _, e := range rows {
			if e.Request == "many" && !slices.Equal(e.Stacks, stacks) {
				t.Errorf("the row lists %d stacks, want the %d it was written with", len(e.Stacks), len(stacks))
			}
		}
	})
}
