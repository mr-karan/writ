package server

import "testing"

// A drift alert calls the changes the default branch's code would make
// merged code not applied yet, and says to apply the default branch's
// plan.
func TestDriftWords(t *testing.T) {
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
