package ui

import (
	"slices"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

func TestIdleEnvTabs(t *testing.T) {
	t.Parallel()
	busy := server.OverviewEnv{Name: "prod", Stacks: 2}
	planned := server.OverviewEnv{Name: "new", Plans: server.LiveCounts{Ready: 1}}
	failed := server.OverviewEnv{Name: "broken", Failed: 1}
	empty := server.OverviewEnv{Name: "qa"}
	tests := []struct {
		name string
		envs []server.OverviewEnv
		env  string
		want []string
	}{
		{"idle left out", []server.OverviewEnv{busy, empty, planned, failed}, "", []string{"prod", "new", "broken"}},
		{"every env idle shows all", []server.OverviewEnv{empty, {Name: "main"}}, "", []string{"qa", "main"}},
		{"the page's own env stays", []server.OverviewEnv{busy, empty}, "qa", []string{"prod", "qa"}},
		{"all envs adds nothing", []server.OverviewEnv{busy, empty}, allEnvs, []string{"prod"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fetch{u: &UI{}}
			got := withEnv(f.envsOf(&server.OverviewDoc{Envs: tt.envs}), tt.env)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
