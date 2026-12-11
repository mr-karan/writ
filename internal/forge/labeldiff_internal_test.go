package forge

import (
	"slices"
	"testing"
)

// TestLabelDiffFold holds GitHub's labels, whose names match whatever
// their case, to no repeat add of a label the pull request has, and
// GitLab's to an exact match.
func TestLabelDiffFold(t *testing.T) {
	want := []Label{{Name: "writ: changes"}}
	have := []string{"Writ: Changes", "writ: import", "kind: network"}
	add, remove := labelDiff(have, "writ: ", want, true)
	if len(add) != 0 || !slices.Equal(remove, []string{"writ: import"}) {
		t.Errorf("fold: add %v, remove %v", add, remove)
	}
	add, remove = labelDiff(have, "writ: ", want, false)
	if len(add) != 1 || add[0].Name != "writ: changes" || !slices.Equal(remove, []string{"writ: import"}) {
		t.Errorf("exact: add %v, remove %v", add, remove)
	}
}
