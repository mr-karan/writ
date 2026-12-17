package server_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge/forgetest"
)

// githubToken is the GitHub forge's read token. No answer, log line, or
// audit row may hold it.
const githubToken = "github_pat_SERVERTEST_read_0123456789"

// githubFixture is a control plane with the forge github, a stand-in on
// loopback, besides the forge gitlab, and the pinned repository web, the
// GitHub repository acme/web. It returns once web is read.
func githubFixture(t *testing.T) (*fixture, *forgetest.GitHub) {
	t.Helper()
	gh := forgetest.NewGitHub(t, githubToken)
	gh.AddProject(777001, "acme/web", "main")
	gh.Commit(777001, "main", infraFiles())
	tokenFile := filepath.Join(t.TempDir(), "github_read")
	if err := os.WriteFile(tokenFile, []byte(githubToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, withForge(t, fmt.Sprintf(`poll_every = "1h"
forge "github" {
  kind = "github"
  url = %q
  read_token_file = %q
}
repo {
  name = "web"
  forge = "github"
  project = "acme/web"
  path = "infra"
  prefix = "web/"
}
`, gh.URL, tokenFile)))
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		f.srv.Poll()
		if rp, err := f.store.Repo(context.Background(), "web"); err == nil && rp.Head != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pinned GitHub repository was not read")
		}
	}
	return f, gh
}

// TestGitHubRepository checks that a GitHub repository is read, by its
// numeric id after it is found by its path, and stored with kind github.
func TestGitHubRepository(t *testing.T) {
	t.Parallel()
	f, gh := githubFixture(t)
	rp, err := f.store.Repo(context.Background(), "web")
	if err != nil || rp.Kind != control.GitHub || rp.ProjectID != "777001" || rp.Project != "acme/web" || rp.ForgeURL != gh.URL || rp.WebURL != gh.URL+"/acme/web" {
		t.Fatalf("repository %+v, %v", rp, err)
	}
	c, err := f.store.Commit(context.Background(), "web", rp.Head)
	if err != nil || len(c.Tree) != 6 {
		t.Fatalf("commit %+v, %v", c, err)
	}
	// The API and the UI's data show it as any other repository.
	if r := f.do("GET", "/v1/repos/web", f.token(nil), nil); r.status != http.StatusOK || !strings.Contains(string(r.body), `"kind":"github"`) || strings.Contains(string(r.body), githubToken) {
		t.Fatalf("GET /v1/repos/web: %d %s", r.status, r.body)
	}
}
