package ui_test

import (
	"compress/gzip"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestPagesCompressed gets pages as a browser that takes gzip does, and
// checks that Writ compresses each except where the size of the answer
// would tell a watcher of the network about a text another site chose.
func TestPagesCompressed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	plan := "/ui/plans/" + f.planMain()
	b := f.browser()
	b.signIn("/ui/")
	c := &http.Client{Jar: b.c.Jar, Transport: &http.Transport{DisableCompression: true, TLSClientConfig: &tls.Config{RootCAs: f.roots}}}
	for _, tc := range []struct {
		name, path, site, accept string
		status                   int
		gzip                     bool
	}{
		{"a page Writ links", plan, "same-origin", "gzip, br", 200, true},
		{"a page Writ links, with a query", "/ui/stacks?find=net", "same-origin", "gzip", 200, true},
		{"a typed address", "/ui/stacks?find=net", "none", "gzip", 200, true},
		{"a document", plan + "?as=json", "same-origin", "gzip", 200, true},
		{"another site's link", plan, "cross-site", "gzip", 200, true},
		{"another site's link with a query", "/ui/stacks?find=net", "cross-site", "gzip", 200, false},
		{"a sibling host's link with a query", "/ui/stacks?find=net", "same-site", "gzip", 200, false},
		{"another site's link to no page", "/ui/guess", "cross-site", "gzip", 404, false},
		{"another site's link to a repository", "/ui/repos/infra", "cross-site", "gzip", 200, true},
		{"another site's text after a repository's name", "/ui/repos/infra%3Fguess", "cross-site", "gzip", 404, false},
		{"another site's fragment after a repository's name", "/ui/repos/infra%23guess", "cross-site", "gzip", 404, false},
		{"another site's text after a plan's id", plan + "%3Fguess", "cross-site", "gzip", 404, false},
		{"a browser that says no site", plan, "", "gzip", 200, true},
		{"a browser that says no site, with a query", "/ui/stacks?find=net", "", "gzip", 200, false},
		{"a client without gzip", plan, "same-origin", "", 200, false},
		{"a client that refuses gzip", plan, "same-origin", "gzip;q=0", 200, false},
	} {
		req, _ := http.NewRequest("GET", f.url+tc.path, nil)
		if tc.site != "" {
			req.Header.Set("Sec-Fetch-Site", tc.site)
		}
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
				t.Fatalf("%s: %v", tc.name, err)
			}
		}
		got, err := io.ReadAll(body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != tc.status || (enc == "gzip") != tc.gzip {
			t.Errorf("%s: %d, Content-Encoding %q, %v; want %d, gzip %t", tc.name, resp.StatusCode, enc, err, tc.status, tc.gzip)
		}
		whole := strings.HasSuffix(strings.TrimSpace(string(got)), "</html>")
		if strings.HasSuffix(tc.path, "as=json") {
			whole = json.Valid(got)
		}
		if !whole {
			t.Errorf("%s: the answer of %d bytes is not whole", tc.name, len(got))
		}
		if v := resp.Header.Get("Vary"); v != "Accept-Encoding, Sec-Fetch-Site" {
			t.Errorf("%s: Vary %q", tc.name, v)
		}
	}
}
