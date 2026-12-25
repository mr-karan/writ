package control_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// BenchmarkAuditStacks writes the audit row of a request that read 200
// stacks: of no environment, as GET /v1/overview does for every page of
// the control UI, and of one, as GET /v1/drift?env=prod does.
func BenchmarkAuditStacks(b *testing.B) {
	stacks := make([]string, 200)
	for i := range stacks {
		stacks[i] = fmt.Sprintf("stack-%03d", i)
	}
	for _, e := range controltest.Engines() {
		for _, r := range []struct{ name, route, env string }{{"overview", "/v1/overview", ""}, {"drift", "/v1/drift", "prod"}} {
			b.Run(e.Name+"/"+r.name, func(b *testing.B) {
				s, _ := controltest.Open(b, e)
				ctx := context.Background()
				row := control.Entry{At: t0, Kind: "request", Method: "GET", Route: r.route, Status: 200, Op: "read", Env: r.env, Stacks: stacks, Decision: control.Allowed}
				i := 0
				for b.Loop() {
					row.Request = fmt.Sprintf("R%d", i)
					row.At = t0.Add(time.Duration(i) * time.Millisecond)
					i++
					if err := s.Audit(ctx, row); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
