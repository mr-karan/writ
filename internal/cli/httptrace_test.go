package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDebugTracesHTTPAndRetriesWithoutRequestValues(t *testing.T) {
	const secret = "debug-secret-canary"
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_, _ = w.Write([]byte(`{"token":"` + secret + `"}`))
	}))
	defer s.Close()

	var stdout, stderr bytes.Buffer
	a := New(Options{Stdout: &stdout, Stderr: &stderr, Debug: true})
	r := a.newRemote(s.URL)
	r.token = secret
	r.explain("Repo", secret, "test")
	path := "/v1/apply-requests/" + secret + "/outcome?key=" + secret
	status, _, err := r.call(t.Context(), http.MethodPost, path, []byte(secret), remoteTimeout)
	if err != nil || status != http.StatusOK || requests.Load() != 2 {
		t.Fatalf("status %d, requests %d, error %v", status, requests.Load(), err)
	}
	for _, want := range []string{
		"HTTP POST /v1/apply-requests/{key}/outcome 503 (",
		"Retry POST /v1/apply-requests/{key}/outcome in 2s",
		"HTTP POST /v1/apply-requests/{key}/outcome 200 (",
		"Repo [redacted]",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("trace %q is missing", want)
		}
	}
	if stdout.Len() != 0 || strings.Contains(stderr.String(), secret) || strings.Contains(stderr.String(), "Authorization") {
		t.Fatal("trace exposed request data or reached stdout")
	}
}
