package server

import "testing"

// A drift alert calls the changes the default branch's code would make
// merged code not applied yet, and says to apply the default branch's
// plan.
func TestDriftWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		outside, code int
		want          string
	}{
		{1, 0, "1 change outside OpenTofu"},
		{0, 2, "merged code not applied yet: apply the default branch's plan, which makes 2 changes"},
		{3, 1, "3 changes outside OpenTofu; merged code not applied yet: apply the default branch's plan, which makes 1 change"},
	} {
		t.Run(c.want, func(t *testing.T) {
			if got := driftWords(c.outside, c.code); got != c.want {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestDriftFailureMessageRemovesAttemptDetails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ message, want string }{
		{"AccessDenied, RequestID: request-1, HostID: host-1=", "AccessDenied"},
		{"AccessDenied, RequestID: request-2, HostID: host-2=", "AccessDenied"},
		{"rate limited until 2026-12-08T10:11:12Z", "rate limited until …"},
		{"rate limited until 2026-12-08T11:12:13.456+01:00", "rate limited until …"},
		{"provider refused operation 08a78ae5-9579-4a23-bddd-21ca47e09032", "provider refused operation …"},
	} {
		if got := driftFailureKey(DriftFailureMessage(tc.message)); got != tc.want {
			t.Errorf("driftFailureKey(%q) = %q, want %q", tc.message, got, tc.want)
		}
	}
}
