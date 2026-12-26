package ui_test

import (
	"compress/gzip"
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestPagesCompressed gets pages as a browser that takes gzip does. Writ
// compresses the overview, the stacks list, and the settings, and never a
// page whose size could tell a watcher of the network about a text that
// the request chose or that shows infrastructure's details.
func TestPagesCompressed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	plan := "/ui/plans/" + f.planMain()
	b := f.browser()
	b.signIn("/ui/")
	c := &http.Client{Jar: b.c.Jar, Transport: &http.Transport{DisableCompression: true, TLSClientConfig: &tls.Config{RootCAs: f.roots}}}
	for _, tc := range []struct {
		path, accept string
		status       int
		gzip         bool
	}{
		{"/ui/", "gzip, deflate, br", 200, true},
		{"/ui/?env=prod", "gzip", 200, true},
		{"/ui/stacks", "gzip", 200, true},
		{"/ui/stacks?env=prod", "gzip", 200, true},
		{"/ui/settings", "gzip", 200, true},
		{"/ui/", "", 200, false},
		{"/ui/stacks", "gzip;q=0", 200, false},

		// The page would repeat the request's text.
		{"/ui/?env=guess", "gzip", 400, false},
		{"/ui/?guess", "gzip", 200, false},
		{"/ui/?env=prod&guess=1", "gzip", 200, false},
		{"/ui/?env=prod&env=guess", "gzip", 200, false},
		{"/ui/?as=json", "gzip", 200, false},
		{"/ui/stacks?find=net", "gzip", 200, false},
		{"/ui/stacks?env=prod&find=net", "gzip", 200, false},
		{"/ui/settings?env=prod", "gzip", 200, false},
		{"/ui/guess", "gzip", 404, false},

		// The page shows infrastructure's details.
		{plan, "gzip", 200, false},
		{plan + "?as=json", "gzip", 200, false},
		{"/ui/plans", "gzip", 200, false},
		{"/ui/runs", "gzip", 200, false},
		{"/ui/drift", "gzip", 200, false},
		{"/ui/audit", "gzip", 200, false},
		{"/ui/palette", "gzip", 200, false},
	} {
		req, _ := http.NewRequest("GET", f.url+tc.path, nil)
		if tc.accept != "" {
			req.Header.Set("Accept-Encoding", tc.accept)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body io.Reader = resp.Body
		enc := resp.Header.Get("Content-Encoding")
		if enc == "gzip" {
			if body, err = gzip.NewReader(resp.Body); err != nil {
				t.Fatalf("%s: %v", tc.path, err)
			}
		}
		got, err := io.ReadAll(body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != tc.status || (enc == "gzip") != tc.gzip {
			t.Errorf("%s with Accept-Encoding %q: %d, Content-Encoding %q, %v; want %d, gzip %t", tc.path, tc.accept, resp.StatusCode, enc, err, tc.status, tc.gzip)
		}
		if tc.gzip {
			if !strings.HasSuffix(strings.TrimSpace(string(got)), "</html>") {
				t.Errorf("%s: the page of %d bytes is not whole", tc.path, len(got))
			}
			if v := resp.Header.Get("Vary"); v != "Accept-Encoding" {
				t.Errorf("%s: Vary %q", tc.path, v)
			}
		}
	}
}
