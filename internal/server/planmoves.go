package server

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/mask"
)

// PlanMove is a possible rename in a masked plan.
type PlanMove struct{ From, To string }

func (m PlanMove) Block() string {
	return fmt.Sprintf("moved {\n  from = %s\n  to   = %s\n}", m.From, m.To)
}

func readPlanGuidance(raw json.RawMessage) (*mask.Plan, bool) {
	var plan mask.Plan
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&plan); err != nil || plan.FormatVersion == "" {
		return nil, false
	}
	return &plan, true
}

func moveText(moves []PlanMove) string {
	var b strings.Builder
	for _, move := range moves {
		fmt.Fprintf(&b, "\nLooks like a rename. Add this moved block and plan again.\n\n%s\n", move.Block())
	}
	return b.String()
}

type moveCandidate struct {
	address string
	attrs   map[string]any
	ignore  []string
}

// TofuMoves finds changes with exactly one match in each direction.
// Unknown configured values and masked values can't prove a match.
func TofuMoves(p *mask.Plan) []PlanMove {
	type family struct{ module, provider, resourceType string }
	removed := map[family][]moveCandidate{}
	added := map[family][]moveCandidate{}
	for _, c := range p.ResourceChanges {
		if c.Mode != "managed" || c.Type == "" || c.ProviderName == "" || c.Deposed != "" || c.PreviousAddress != "" || c.Change.Importing != nil {
			continue
		}
		var side map[family][]moveCandidate
		var values any
		var ignore []string
		switch {
		case slices.Equal(c.Change.Actions, []string{"delete"}):
			side, values = removed, c.Change.Before
		case slices.Equal(c.Change.Actions, []string{"create"}):
			side, values, ignore = added, c.Change.After, c.ComputedUnknown
			if !knownMoveAttributes(c.Change.AfterUnknown, ignore) {
				continue
			}
		default:
			continue
		}
		attrs, ok := values.(map[string]any)
		if !ok || !usableMoveAddress(c.Address) || hasMaskedMoveValue(attrs) {
			continue
		}
		attrs = maps.Clone(attrs)
		maps.DeleteFunc(attrs, func(key string, v any) bool { return v == nil || slices.Contains(ignore, key) })
		key := family{c.ModuleAddress, c.ProviderName, c.Type}
		side[key] = append(side[key], moveCandidate{c.Address, attrs, ignore})
	}
	var moves []PlanMove
	for key, creates := range added {
		deletes := removed[key]
		claims := make([]int, len(deletes))
		from := make([]int, len(creates))
		for i, create := range creates {
			from[i] = -1
			matches := 0
			for j, deleted := range deletes {
				if create.address != deleted.address && sameMoveAttributes(deleted.attrs, create) {
					claims[j]++
					from[i] = j
					matches++
				}
			}
			if matches != 1 {
				from[i] = -1
			}
		}
		for i, j := range from {
			if j >= 0 && claims[j] == 1 {
				moves = append(moves, PlanMove{deletes[j].address, creates[i].address})
			}
		}
	}
	slices.SortFunc(moves, func(a, b PlanMove) int { return cmp.Compare(a.From, b.From) })
	return moves
}

func usableMoveAddress(address string) bool {
	if strings.Contains(address, mask.Sensitive) || strings.ContainsFunc(address, unicode.IsControl) {
		return false
	}
	_, diags := hclsyntax.ParseTraversalAbs([]byte(address), "", hcl.InitialPos)
	return !diags.HasErrors()
}

func knownMoveAttributes(unknown any, ignore []string) bool {
	if attrs, ok := unknown.(map[string]any); ok {
		for key, value := range attrs {
			if !slices.Contains(ignore, key) && !knownMoveAttributes(value, nil) {
				return false
			}
		}
	}
	if attrs, ok := unknown.([]any); ok {
		for _, value := range attrs {
			if !knownMoveAttributes(value, nil) {
				return false
			}
		}
	}
	return unknown != true
}

func hasMaskedMoveValue(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, mask.Sensitive)
	case map[string]any:
		for key, value := range v {
			if strings.Contains(key, mask.Sensitive) || hasMaskedMoveValue(value) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, hasMaskedMoveValue)
	}
	return false
}

func sameMoveAttributes(before map[string]any, create moveCandidate) bool {
	if len(create.attrs) == 0 {
		return false
	}
	for key, value := range create.attrs {
		if !reflect.DeepEqual(before[key], value) {
			return false
		}
	}
	for key := range before {
		if _, ok := create.attrs[key]; !ok && !slices.Contains(create.ignore, key) {
			return false
		}
	}
	return true
}
