package control_test

import (
	"context"
	"crypto/rand"
	"testing"

	"github.com/mr-karan/writ/internal/control/controltest"
)

// BenchmarkLatestState reads the newest state version of a stack@env
// whose sealed state is 512 kB: with the state, as a read of the state
// needs it, and its head alone, as a plan, an apply, and a refresh of the
// index need it to learn the version.
func BenchmarkLatestState(b *testing.B) {
	for _, e := range controltest.Engines() {
		b.Run(e.Name, func(b *testing.B) {
			s, loc := controltest.Open(b, e)
			ctx := context.Background()
			sealed := make([]byte, 512<<10)
			rand.Read(sealed)
			if _, err := controltest.Raw(b, loc).ExecContext(ctx, `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed)
				VALUES ('prod', 'network', 1, 4, 'lineage-1', 'sha', 'run', ?, ?)`, t0.UnixMilli(), sealed); err != nil {
				b.Fatal(err)
			}
			b.Run("state", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if v, err := s.LatestState(ctx, "prod", "network"); err != nil || v.Version != 1 || len(v.Sealed) != len(sealed) {
						b.Fatal(v.Version, err)
					}
				}
			})
			b.Run("head", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if v, err := s.LatestStateHead(ctx, "prod", "network"); err != nil || v.Version != 1 {
						b.Fatal(v.Version, err)
					}
				}
			})
		})
	}
}
