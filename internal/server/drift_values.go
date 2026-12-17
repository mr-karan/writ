package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/mask"
)

// maxDriftValuesBytes bounds the serialized masked before/after attribute
// values stored on one drift check so a huge plan cannot bloat drift_checks.
const maxDriftValuesBytes = 64 << 10

// changedAttrValues extracts the changed attributes and their masked
// before/after values from c, a Change of a mask.Plan that already passed
// through internal/mask.
func changedAttrValues(c mask.Change) []control.DriftAttr {
	before, _ := c.Before.(map[string]any)
	after, _ := c.After.(map[string]any)
	unknown, _ := c.AfterUnknown.(map[string]any)
	if before == nil && after == nil {
		return nil
	}
	forces := map[string]bool{}
	for _, p := range c.ReplacePaths {
		if len(p) > 0 {
			forces[fmt.Sprint(p[0])] = true
		}
	}
	secret := map[string]bool{}
	for _, p := range c.ChangedSensitivePaths {
		if len(p) > 0 {
			secret[fmt.Sprint(p[0])] = true
		}
	}
	names := slices.Sorted(maps.Keys(before))
	for k := range after {
		if _, ok := before[k]; !ok {
			names = append(names, k)
		}
	}
	for k := range unknown {
		if _, ok := before[k]; !ok {
			if _, ok := after[k]; !ok {
				names = append(names, k)
			}
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)

	var out []control.DriftAttr
	for _, name := range names {
		b, inBefore := before[name]
		a, inAfter := after[name]
		u := unknown[name]
		unk := !knownValue(u)
		if b == nil && a == nil && !unk {
			continue
		}
		changed := unk || secret[name] || before == nil || after == nil || inBefore != inAfter || !reflect.DeepEqual(b, a)
		if !changed {
			continue
		}
		da := control.DriftAttr{
			Name:          name,
			Forces:        forces[name],
			SecretChanges: secret[name],
		}
		if before != nil && inBefore {
			da.HasBefore, da.Before = true, b
		}
		if u == true {
			da.AfterUnknown = true
		} else if after != nil && inAfter {
			da.HasAfter, da.After = true, a
			if unk {
				da.AfterPartUnk = true
			}
		}
		out = append(out, da)
	}
	return out
}

func driftValuesSize(vals []control.DriftAttr) int {
	if len(vals) == 0 {
		return 0
	}
	b, err := json.Marshal(vals)
	if err != nil {
		return maxDriftValuesBytes + 1
	}
	return len(b)
}

func stripDriftValues(changes []control.DriftChange) []control.DriftChange {
	if len(changes) == 0 {
		return changes
	}
	out := make([]control.DriftChange, len(changes))
	for i, c := range changes {
		c.Values = nil
		out[i] = c
	}
	return out
}
