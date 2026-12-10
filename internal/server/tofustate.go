package server

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/mr-karan/writ/internal/mask"
)

// TofuStateShow writes one object of a masked state as `tofu state show`
// writes it: the `# address:` comment, then the resource block with every
// attribute that is not null, sorted. It reads only the masked state, so
// a value the mask hid reads as (sensitive value). It draws with
// TofuDiff's renderer, so the shape of a value stands in for the provider
// schema as it does there, but for a value of a dynamic type, which it
// prints without its wrapper, as an output.
func TofuStateShow(o mask.StateObject) []DiffLine {
	w := &diffWriter{}
	switch {
	case o.Deposed != "":
		w.line("head", fmt.Sprintf("# %s: (deposed object %s)", o.Address, o.Deposed))
	case o.Tainted:
		w.line("head", fmt.Sprintf("# %s: (tainted)", o.Address))
	default:
		w.line("head", fmt.Sprintf("# %s:", o.Address))
	}
	mode := "resource"
	if o.Mode == "data" {
		mode = "data"
	}
	w.line("", fmt.Sprintf("%s %q %q ", mode, o.Type, o.Name))
	if o.Sensitive {
		w.add("(sensitive value)")
		return w.lines
	}
	d := differ{dynamic: map[string]bool{}}
	values := map[string]any{}
	for k, v := range o.Values {
		values[k] = unwrapDynamic(v, pathKey("", k), d.dynamic)
	}
	w.render(d.block(dval{before: values, after: values}), 0, ropts{showUnchanged: true, hideSymbols: true})
	return w.lines
}

// unwrapDynamic is a copy of v with each value of a dynamic type, which
// the state keeps as {"value": ..., "type": ...}, as its value alone, as
// tofu state show prints it. It adds the path of each to dynamic.
func unwrapDynamic(v any, path string, dynamic map[string]bool) any {
	switch x := v.(type) {
	case map[string]any:
		if inner, ok := dynamicValue(x); ok {
			dynamic[path] = true
			return inner
		}
		c := make(map[string]any, len(x))
		for k, e := range x {
			c[k] = unwrapDynamic(e, pathKey(path, k), dynamic)
		}
		return c
	case []any:
		c := make([]any, len(x))
		for i, e := range x {
			c[i] = unwrapDynamic(e, pathKey(path, strconv.Itoa(i)), dynamic)
		}
		return c
	}
	return v
}

// dynamicValue is the value in m when m is the wrapper of a value of a
// dynamic type: a value and a type that OpenTofu's JSON of types reads.
func dynamicValue(m map[string]any) (any, bool) {
	v, ok := m["value"]
	t, typed := m["type"]
	if len(m) != 2 || !ok || !typed || !mask.IsType(t) {
		return nil, false
	}
	return v, true
}

// TofuOutputs writes the outputs of a masked state as `NAME = VALUE`,
// sorted by name, with TofuStateShow's renderer. A sensitive output reads
// as (sensitive value).
func TofuOutputs(outputs map[string]mask.StateOutput) []DiffLine {
	w := &diffWriter{}
	for _, name := range slices.Sorted(maps.Keys(outputs)) {
		w.line("", attrName(name)+" = ")
		w.outputValue(outputs[name])
	}
	return w.lines
}

// TofuOutput writes the value of one output of a masked state.
func TofuOutput(o mask.StateOutput) []DiffLine {
	w := &diffWriter{}
	w.line("", "")
	w.outputValue(o)
	return w.lines
}

func (w *diffWriter) outputValue(o mask.StateOutput) {
	d := differ{}
	v := dval{before: o.Value, after: o.Value, beforeSet: true, afterSet: true}
	if o.Sensitive {
		v.bmark, v.amark = true, true
	}
	w.render(d.compute(v), 0, ropts{showUnchanged: true, hideSymbols: true})
}
