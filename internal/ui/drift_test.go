package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
)

// A drift check's page shows its head (drift timer, interval, stack@env,
// commit, when, outcome), its changes (outside OpenTofu and in the code),
// or its error and adopt command when it failed. The Drift tab's kept
// checks and the overview's alerts link it, and /ui/plans/{its plan id}
// redirects to it.
func TestDriftCheckDetailPage(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t, func(cfg *server.Config) { cfg.DriftEvery = 6 * time.Hour })
	x.driftCheck(second)

	status, body := x.srv.Call(nilReq(), devSession(t, x.srv), "/v1/drift?env=dev&stack=app")
	var doc server.DriftDoc
	if status != http.StatusOK || json.Unmarshal(body, &doc) != nil || len(doc.Stacks) != 1 || doc.Stacks[0].Check == nil {
		t.Fatalf("GET /v1/drift: %d %s", status, body)
	}
	c := doc.Stacks[0].Check
	if c.Ref == "" || c.Plan == "" {
		t.Fatalf("drift check lacks ref or plan: %+v", c)
	}

	// Drift tab and overview alerts both link to /ui/drift/{ref}.
	driftTabHTML, driftTab := x.page("/ui/stack?stack=app&env=dev&view=drift")
	wantHref := `href="/ui/drift/` + c.Ref + `"`
	if !strings.Contains(driftTabHTML, wantHref) {
		t.Errorf("stack Drift tab lacks %s", wantHref)
	}
	if want := "Kept checks 1 The drift checks writ serve keeps of app in dev, newest first Check Status Commit Changes Checked " + c.Ref[:8] + " drifted " + x.commit[:8] + " 1 outside, 5 in code"; !strings.Contains(words(driftTab), want) {
		t.Errorf("stack Drift tab lacks %q:\n%s", want, words(driftTab))
	}
	overviewHTML, _ := x.page("/ui/")
	if !strings.Contains(overviewHTML, wantHref) {
		t.Errorf("overview alerts lack %s", wantHref)
	}

	// Detail page renders by ref and by plan id, and passes render checks.
	for _, id := range []string{c.Ref, c.Plan} {
		_, parsed := x.page("/ui/drift/" + id)
		text := words(parsed)
		for _, want := range []string{
			"Drift check " + c.Ref[:8] + " drifted",
			"app in dev",
			"every 6h",
			"Commit " + x.commit[:8] + " of demo",
			c.Plan + ", never applied",
			"Changes 6 1 changed outside OpenTofu, 5 that the code would change",
			"local_file.note changed outside OpenTofu - delete",
			"random_pet.rotated in the code -/+ replace id, keepers",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("/ui/drift/%s lacks %q:\n%s", id, want, text)
			}
		}
	}

	// /ui/plans/{drift plan id} redirects to /ui/drift/{id}.
	noFollow := &http.Client{Jar: x.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Get(x.base + "/ui/plans/" + c.Plan)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/ui/drift/"+c.Plan {
		t.Errorf("GET /ui/plans/%s: %d Location=%q, want 303 /ui/drift/%s", c.Plan, resp.StatusCode, resp.Header.Get("Location"), c.Plan)
	}

	// Failed drift check (no secret set) renders diagnostics and adopt hint.
	x.noSecretSet("staging")
	x.driftCheck(second)
	status, body = x.srv.Call(nilReq(), devSession(t, x.srv), "/v1/drift?env=staging&stack=app")
	var sdoc server.DriftDoc
	if status != http.StatusOK || json.Unmarshal(body, &sdoc) != nil || len(sdoc.Stacks) != 1 || sdoc.Stacks[0].Check == nil {
		t.Fatalf("GET /v1/drift staging: %d %s", status, body)
	}
	fc := sdoc.Stacks[0].Check
	_, fparsed := x.page("/ui/drift/" + fc.Ref)
	ftext := words(fparsed)
	for _, want := range []string{
		"Drift check " + fc.Ref[:8] + " failed",
		"drift unknown: no secret set for state version 1 of app@staging",
		"writ state adopt app --env staging --version 1 --reason \"record existing state\"",
	} {
		if !strings.Contains(ftext, want) {
			t.Errorf("failed drift check page lacks %q:\n%s", want, ftext)
		}
	}

	// Clean drift check renders cleanly and passes render checks.
	const cleanRef = "CLEANCHECK0000000000000001"
	ctx := context.Background()
	now := time.Now()
	if err := x.store.BeginDrift(ctx, cleanRef, server.DevEnv, "app", now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := x.store.FinishDrift(ctx, control.DriftCheck{Ref: cleanRef, Status: control.DriftClean, MadeAt: now.Add(2 * time.Second), PlanID: strings.Repeat("c", 32), Repo: "demo", Commit: x.commit}); err != nil {
		t.Fatal(err)
	}
	_, stack := x.page("/ui/stack?stack=app&env=dev")
	if pills := classTexts(byID(t, stack, "main"), "stamp-ok"); len(pills) != 1 || pills[0] != "clean" {
		t.Errorf("the stack header has pills %q", pills)
	}
	_, cparsed := x.page("/ui/drift/" + cleanRef)
	if !strings.Contains(words(cparsed), "Drift check "+cleanRef[:8]+" clean") {
		t.Errorf("clean drift check page: %s", words(cparsed))
	}
}

// A signed-in user who lacks read on a stack cannot view its drift check
// detail page, and /ui/plans/{drift id} does not reveal its existence.
func TestDriftCheckDetailEnforcesReadGrants(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, `
team "limited" {
  issuer = "sso"
  match  = { groups = ["acme/limited"] }
}

grant {
  teams  = ["limited"]
  stacks = ["other"]
  envs   = ["prod"]
  can    = ["read"]
}
`)
	f.driftCheck()
	st, _, err := f.store.DriftStacks(context.Background(), "prod", "network", 1, func(string, string) bool { return true })
	if err != nil || len(st) != 1 || st[0].Last == nil {
		t.Fatalf("stored drift check: %+v %v", st, err)
	}
	ref, planID := st[0].Last.Ref, st[0].Last.PlanID

	// Authorized reader (platform) sees the detail page.
	authBrowser := f.browser()
	authBrowser.signIn("/ui/")
	p := authBrowser.get("/ui/drift/" + ref)
	if p.status != http.StatusOK || !strings.Contains(text(p.doc), "tls_private_key.ca_key") {
		t.Fatalf("authorized reader: %d %s", p.status, text(p.doc))
	}
	checkPage(t, p, "")

	// Limited reader (only reads other@prod) gets 403 on /ui/drift/{ref}
	// and 404 (no redirect) on /ui/plans/{planID}.
	claims, info := oidctest.GitLabPerson()
	claims["sub"], claims["preferred_username"], claims["groups_direct"] = "9999", "lim", []string{"acme/limited"}
	info["sub"], info["preferred_username"], info["groups"] = "9999", "lim", []string{"acme", "acme/limited"}
	f.is.SetPerson(claims, info)
	limBrowser := f.browser()
	limBrowser.signIn("/ui/")
	limBrowser.follow = false
	denied := limBrowser.get("/ui/drift/" + ref)
	if denied.status != http.StatusForbidden {
		t.Errorf("limited reader on /ui/drift/%s: %d, want 403", ref, denied.status)
	}
	notFound := limBrowser.get("/ui/plans/" + planID)
	if notFound.status != http.StatusNotFound {
		t.Errorf("limited reader on /ui/plans/%s: %d, want 404 (no existence leak)", planID, notFound.status)
	}
}

func nilReq() *http.Request {
	r, _ := http.NewRequest("GET", "/", nil)
	return r
}

func TestDriftFailureMessages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw, summary string
	}{
		{"timeout", "the drift check ran past limits.plan_timeout, 30m", "the drift check ran past limits.plan_timeout, 30m"},
		{"OpenTofu", "tofu plan exited with code 1\nerror: invalid configuration", "invalid configuration"},
		{"not at head", "no repository of this control plane holds app as an OpenTofu stack at the head of its default branch", "Add the stack back to the default branch."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newTofuUI(t, func(cfg *server.Config) { cfg.DriftEvery = 0 })
			ctx := context.Background()
			now := time.Now()
			if _, err := x.store.ReplaceIndex(ctx, control.IndexWrite{
				Env: server.DevEnv, Stack: "app", Backend: control.BackendHTTP, Version: 1, At: now,
			}); err != nil {
				t.Fatal(err)
			}
			const ref = "FAILEDDRIFTCHECK"
			if err := x.store.BeginDrift(ctx, ref, server.DevEnv, "app", now); err != nil {
				t.Fatal(err)
			}
			check := control.DriftCheck{Ref: ref, Status: control.DriftFailed, MadeAt: now, Error: tc.raw}
			if stored, _, err := x.store.FinishDrift(ctx, check); err != nil || !stored {
				t.Fatalf("finish drift check: stored %v, %v", stored, err)
			}
			home, _ := x.page("/ui/")
			firstLine, _, _ := strings.Cut(tc.raw, "\n")
			if want := server.DriftFailureMessage(tc.raw); !strings.Contains(home, want) {
				t.Errorf("home needs %q", want)
			}
			list, _ := x.page("/ui/drift")
			if want := server.DriftFailureMessage(tc.raw); !strings.Contains(list, want) || !strings.Contains(list, `href="/ui/drift/`+ref+`"`) {
				t.Errorf("drift list needs %q and a link to %s", want, ref)
			}
			_, page := x.page("/ui/drift/" + ref)
			if got := words(page); !strings.Contains(got, tc.summary) || !strings.Contains(got, firstLine) {
				t.Errorf("drift detail needs %q and %q: %s", tc.summary, firstLine, got)
			}
		})
	}
}

func TestDriftListReportsOmittedChecks(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	ctx, now := t.Context(), f.clock.Now()
	var names []string
	for i := range 201 {
		stack, ref := fmt.Sprintf("stack-%03d", i), fmt.Sprintf("check-%03d", i)
		names = append(names, stack)
		if _, err := f.store.ReplaceIndex(ctx, control.IndexWrite{Env: "prod", Stack: stack, Backend: control.BackendHTTP, Version: 1, At: now}); err != nil {
			t.Fatal(err)
		}
		if err := f.store.BeginDrift(ctx, ref, "prod", stack, now); err != nil {
			t.Fatal(err)
		}
		if stored, _, err := f.store.FinishDrift(ctx, control.DriftCheck{Ref: ref, Status: control.DriftDrifted, MadeAt: now, Outside: 1}); err != nil || !stored {
			t.Fatalf("finish drift check: stored %v, %v", stored, err)
		}
	}
	b := f.browser()
	b.signIn("/ui/")
	p := b.get("/ui/drift?env=prod")
	if p.status != http.StatusOK {
		t.Fatalf("GET /ui/drift?env=prod: %d", p.status)
	}
	checkWords(t, p.url.RequestURI(), p.doc, p.served, names, nil)
	main := byID(t, p.doc, "main")
	if n := len(everyOf(main, classed("row"))); n != 200 {
		t.Errorf("drift list has %d rows, want 200", n)
	}
	if !strings.Contains(folded(main), "so this list leaves some out.") {
		t.Error("the drift list doesn't say some checks were left out")
	}
	if counts := classTexts(first(p.doc, classed("sections")), "count"); !slices.Contains(counts, "201 stacks with drift or failed checks") {
		t.Errorf("sidebar counts = %q, want the full drift count of 201", counts)
	}
	staging := b.get("/ui/drift?env=staging")
	if staging.status != http.StatusOK || !slices.Contains(classTexts(staging.doc, "empty"), "No drift or failed drift check here.") {
		t.Errorf("GET /ui/drift?env=staging: %d, want 200 with the empty state", staging.status)
	}
}

// seedOutsideWrite records a baseline and a later S3 serial that Writ
// did not write. failedAt is the serial the drift check could not plan.
func seedOutsideWrite(t *testing.T, store *control.Store, env string, failedAt int64) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now().Add(-time.Minute)
	for _, serial := range []int64{4, 5} {
		if _, _, err := store.ObserveSerial(ctx, control.SerialRead{
			Env: env, Stack: "app", Lineage: "demo", Serial: serial, At: now, Since: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	const ref = "OUTSIDEWRITECHECK"
	if err := store.BeginDrift(ctx, ref, env, "app", now); err != nil {
		t.Fatal(err)
	}
	c := control.DriftCheck{Ref: ref, Status: control.DriftFailed, MadeAt: now,
		Error: fmt.Sprintf("drift unknown: no secret set for state version %d of app@%s", failedAt, env)}
	if stored, _, err := store.FinishDrift(ctx, c); err != nil || !stored {
		t.Fatalf("finish drift check: stored %v, %v", stored, err)
	}
	return ref
}

func TestStackOutsideWriteAdoption(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		serial int64
		notes  int
		alert  string
	}{
		{"same serial", 5, 1, "State serial 5 was written outside Writ and needs adoption."},
		{"different serial", 4, 2, "State serial 4 needs adoption."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newTofuUI(t)
			const env = "prod-east"
			ref := seedOutsideWrite(t, x.store, env, tt.serial)
			_, stack := x.page("/ui/stack?stack=app&env=" + env)
			main := byID(t, stack, "main")
			if pills := classTexts(main, "stamp-bad"); len(pills) != 1 || pills[0] != "drift check failed" {
				t.Errorf("the stack header has pills %q", pills)
			}
			if notes := classTexts(main, "note-warning"); len(notes) != tt.notes {
				t.Errorf("got %d warnings, want %d: %v", len(notes), tt.notes, notes)
			}
			note := words(byID(t, stack, "adopt"))
			if want := fmt.Sprintf("writ state adopt app --env %s --serial %d --reason \"record existing state\"", env, tt.serial); !strings.HasSuffix(note, want) {
				t.Errorf("adoption note lacks %q: %s", want, note)
			}
			if tt.notes == 1 && (!strings.Contains(note, "State serial 5 was written outside Writ") || !strings.Contains(note, "You can't apply plans for this stack until someone adopts the state.")) {
				t.Errorf("the merged adoption note: %s", note)
			}
			body, _ := x.page("/ui/?env="+env, control.BackendS3)
			if !strings.Contains(body, tt.alert) || !strings.Contains(body, "/ui/drift/"+ref) {
				t.Errorf("overview lacks the drift alert %q or its link", tt.alert)
			}
			if tt.serial == 5 {
				ctx := context.Background()
				now := time.Now()
				_, seq, err := x.store.ObserveSerial(ctx, control.SerialRead{
					Env: env, Stack: "app", Lineage: "demo", Serial: 5, At: now, Since: now,
				})
				if err != nil {
					t.Fatal(err)
				}
				adopted, err := x.store.AdoptState(ctx, control.StateAdopt{
					Env: env, Stack: "app", Backend: control.BackendS3, Serial: 5, Lineage: "demo",
					Seq: seq, At: now, Sealed: []byte("sealed"),
					Audit: control.Entry{At: now, Kind: "state-adopt", Env: env, Stacks: []string{"app"}, Decision: control.Allowed},
				})
				if err != nil || !adopted {
					t.Fatalf("adopt state: indexed %v, %v", adopted, err)
				}
				body, _ := x.page("/ui/stack?stack=app&env=" + env)
				if strings.Contains(body, "writ state adopt") || strings.Contains(body, "until someone adopts") {
					t.Error("stack still asks for adoption after the state was adopted")
				}
				body, _ = x.page("/ui/?env="+env, control.BackendS3)
				if !strings.Contains(body, "The state was adopted after this check started.") {
					t.Error("overview still shows a stale adoption alert")
				}
			}
		})
	}
}
