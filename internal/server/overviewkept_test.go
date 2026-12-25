package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// The server reads an overview again only when a write or time may have
// changed it, and never shows a caller an answer older than its request.
func TestOverviewKept(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		clk := &clock{t: time.Now()}
		f := driftFixtureSetup(t, e, &fakeTofu{}, nil, func(o *server.Options) { o.Now = clk.Now })
		get := func(tok string) (server.OverviewDoc, []byte, int64) {
			t.Helper()
			before := f.store.Statements()
			r := f.do("GET", "/v1/overview", tok, nil)
			var doc server.OverviewDoc
			if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
				t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
			}
			return doc, r.body, f.store.Statements() - before
		}
		all, web := f.token(nil), f.token(map[string]any{"project_id": "4343"})

		_, first, read := get(all)
		_, again, kept := get(all)
		if !bytes.Equal(first, again) {
			t.Errorf("the kept overview differs:\n%s\n%s", first, again)
		}
		// What is left is the audit row.
		if kept > 3 || read < kept+10 {
			t.Errorf("the overview took %d statements and then %d, want the second to read nothing", read, kept)
		}
		if doc, _, _ := get(web); len(doc.Stacks) != 0 {
			t.Errorf("another team's overview lists %+v", doc.Stacks)
		}

		waiting, _ := f.planCommit(tofuFiles(), "main")
		doc, _, _ := get(all)
		if len(doc.Pending) != 1 || doc.Pending[0].ID != waiting.Plan.ID {
			t.Fatalf("pending %+v, want the new plan %s", doc.Pending, waiting.Plan.ID)
		}
		if _, _, kept := get(all); kept > 3 {
			t.Errorf("the overview with a plan took %d statements again", kept)
		}
		ends, err := time.Parse(time.RFC3339, waiting.Plan.ExpiresAt)
		if err != nil {
			t.Fatal(err)
		}
		clk.Add(ends.Sub(clk.Now()) - 10*time.Second)
		all = f.token(map[string]any{"iat": clk.Now().Unix(), "nbf": clk.Now().Unix(), "exp": clk.Now().Add(5 * time.Minute).Unix()})
		if doc, _, _ := get(all); len(doc.Pending) != 1 {
			t.Fatalf("pending %+v just before the plan expires", doc.Pending)
		}
		clk.Add(11 * time.Second)
		if doc, _, _ := get(all); len(doc.Pending) != 0 || doc.Envs[0].Plans.Ready != 0 {
			t.Errorf("the overview still shows the expired plan: %+v", doc.Pending)
		}
	})
}

// Callers at once each get an overview that holds the write before them.
func TestOverviewKeptAtOnce(t *testing.T) {
	t.Parallel()
	f := driftFixtureOn(t, controltest.Default(), &fakeTofu{})
	tok := f.token(nil)
	for range 3 {
		waiting, _ := f.planCommit(tofuFiles(), "main")
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				r := f.do("GET", "/v1/overview", tok, nil)
				var doc server.OverviewDoc
				if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
					t.Errorf("GET /v1/overview: %d %s", r.status, r.body)
				} else if len(doc.Pending) != 1 || doc.Pending[0].ID != waiting.Plan.ID {
					t.Errorf("pending %+v, want %s", doc.Pending, waiting.Plan.ID)
				}
			})
		}
		wg.Wait()
	}
}
