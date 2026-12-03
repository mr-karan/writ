package server

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/mask"
)

// PlanRemovals describes destructive changes across the whole masked plan.
type PlanRemovals struct {
	Changes             []PlanRemoval
	Destroyed, Existing int
}

type PlanRemoval struct {
	Address, Kind string
	ReplacePaths  []string
}

// TofuRemovals lists deletes and replacements in address order. The share
// counts managed instances with a before value, including unchanged ones.
// A deposed object shares its instance's address and counts only once.
func TofuRemovals(p *mask.Plan) PlanRemovals {
	var result PlanRemovals
	existing, destroyed := map[string]bool{}, map[string]bool{}
	for _, c := range p.ResourceChanges {
		if c.Mode == "data" {
			continue
		}
		address := cmp.Or(c.PreviousAddress, c.Address)
		deletes := slices.Contains(c.Change.Actions, "delete")
		if c.Change.Importing == nil && (c.Change.Before != nil || deletes) {
			existing[address] = true
		}
		kind, _, _ := TofuChange(c)
		if kind != "delete" && kind != "replace" {
			continue
		}
		if deletes && existing[address] {
			destroyed[address] = true
		}
		r := PlanRemoval{Address: c.Address, Kind: kind}
		for _, path := range c.Change.ReplacePaths {
			if len(path) > 0 {
				r.ReplacePaths = append(r.ReplacePaths, attributePath(path))
			}
		}
		result.Changes = append(result.Changes, r)
	}
	result.Existing, result.Destroyed = len(existing), len(destroyed)
	slices.SortStableFunc(result.Changes, func(a, b PlanRemoval) int { return cmp.Compare(a.Address, b.Address) })
	return result
}

func attributePath(path []any) string {
	var b strings.Builder
	for _, step := range path {
		s, ok := step.(string)
		switch {
		case ok && hclsyntax.ValidIdentifier(s):
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(s)
		case ok:
			b.WriteString("[" + strconv.Quote(s) + "]")
		default:
			fmt.Fprintf(&b, "[%v]", step)
		}
	}
	return b.String()
}
