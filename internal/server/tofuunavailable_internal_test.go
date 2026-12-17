package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/repo"
)

func TestUnavailableTofuExplainsRepoAndPlan(t *testing.T) {
	t.Parallel()
	const cause = "OpenTofu is unavailable: Linux namespaces are not permitted; allow namespaces and restart writ serve --dev"
	s := &Server{cfg: &Config{Dev: true}, tofuDiagnostic: &Diagnostic{"error", "usage", cause}}
	stacks, err := json.Marshal([]discovered{{Dir: "app"}})
	if err != nil {
		t.Fatal(err)
	}
	doc := s.repoDoc(control.Repo{Name: "demo"}, control.Commit{SHA: "commit", Stacks: stacks})
	if len(doc.Stacks) != 1 || len(doc.Stacks[0].NotServed) != 1 || len(doc.Diagnostics) != 1 || doc.Diagnostics[0].Message != cause {
		t.Fatalf("repo = %+v", doc)
	}
	_, err = s.planTofuSources(context.Background(), "ref", "dev", "app", planInput{}, repo.TofuStack{}, nil)
	if err == nil || !strings.Contains(err.Error(), cause) {
		t.Fatalf("plan = %v", err)
	}
}
