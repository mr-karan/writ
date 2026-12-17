package ui_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/server"
)

// A resource that another stack manages too is named with that stack on
// the page of a plan that changes it and on the page of its own stack.
func TestSharedResourcePages(t *testing.T) {
	t.Parallel()
	const lb = "arn:aws:elasticloadbalancing:eu-west-1:000000000000:loadbalancer/app/app-alb/5c1e0a7d93b2f4e1"
	x := newTofuUI(t)
	index := func(stack string, rows ...control.IndexRow) {
		t.Helper()
		if ok, err := x.store.ReplaceIndex(context.Background(), control.IndexWrite{Env: server.DevEnv, Stack: stack, Backend: control.BackendHTTP, Version: 1, At: time.Now(), Rows: rows}); !ok || err != nil {
			t.Fatalf("index %s: %t %v", stack, ok, err)
		}
	}
	row := func(addr string) control.IndexRow {
		return control.IndexRow{Address: addr, Type: "aws_lb", ARN: lb, ID: lb}
	}
	index("legacy", row("aws_lb.old"))
	p := x.plan(tofuRecording{plan: "showcase-tags-plan.json"})
	section := func(path string) string {
		t.Helper()
		body, doc := x.page(path)
		if !strings.Contains(body, `id="h-shared"`) {
			t.Fatalf("%s names no shared resource", path)
		}
		if !strings.Contains(body, `href="/ui/stack?env=dev&amp;stack=legacy"`) {
			t.Errorf("%s does not link to the other stack", path)
		}
		return words(up(byID(t, doc, "h-shared"), isTag("section")))
	}
	const want = "1 resource is also managed by another stack"
	if got := section("/ui/plans/" + p.Plan.ID); !strings.Contains(got, want) || !strings.Contains(got, "aws_lb.app also in legacy in dev as aws_lb.old") {
		t.Errorf("the plan page says %q", got)
	}

	var rows []control.IndexRow
	for i := range 25 {
		r := row(fmt.Sprintf("aws_lb.many[%d]", i))
		r.ARN = fmt.Sprintf("%s%02d", lb, i)
		r.ID = r.ARN
		rows = append(rows, r)
	}
	index("legacy", rows...)
	index("app", rows...)
	if got := section("/ui/stack?stack=app&env=dev"); !strings.Contains(got, "25 resources are also managed by another stack") || !strings.Contains(got, "And 5 more.") {
		t.Errorf("the stack page says %q", got)
	}
	index("legacy")
	if body, _ := x.page("/ui/stack?stack=app&env=dev"); strings.Contains(body, "h-shared") {
		t.Error("the stack page warns after the other stack gave the resources up")
	}
}
