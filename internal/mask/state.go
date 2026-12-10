package mask

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

// State is a state of OpenTofu's http backend as the mask leaves it: each
// object of each resource instance with its attributes, and each output.
// Every value the state marks sensitive and every output it marks
// sensitive is Sensitive, and every secret the Mask knows is swept out, as
// Plan masks a plan. A data source keeps no attribute: what it read, such
// as the outputs of another stack's state, is marked nowhere. The tags
// are Plan's.
type State struct {
	Resources []StateObject          `json:"resources"`
	Outputs   map[string]StateOutput `json:"outputs" mask:"keys"`
}

// StateObject is one object of a resource instance: its current object,
// or a deposed one, which Deposed names.
type StateObject struct {
	Address  string `json:"address" mask:"address"`
	Module   string `json:"module,omitempty" mask:"address"`
	Mode     string `json:"mode" mask:"keep"`
	Type     string `json:"type" mask:"keep"`
	Name     string `json:"name" mask:"keep"`
	Index    any    `json:"index,omitempty" mask:"index"`
	Provider string `json:"provider" mask:"keep"`
	Deposed  string `json:"deposed,omitempty"`
	Tainted  bool   `json:"tainted,omitempty"`
	// Values are the object's attributes, empty for a data source.
	// Sensitive is set when the state marks the whole object, and Values
	// is then empty.
	Values    map[string]any `json:"values"`
	Sensitive bool           `json:"sensitive,omitempty"`
}

// StateOutput is one output of a state. Type is OpenTofu's JSON of its
// type, such as "string" or ["list","string"]. Of an output the mask
// hides, Type is only the kind, such as "object", which names none of its
// attributes, and Value is Sensitive, even when it is null.
type StateOutput struct {
	Sensitive bool `json:"sensitive"`
	Type      any  `json:"type"`
	Value     any  `json:"value"`
}

// rawTFState is the part of a stored state, the version 4 document that
// OpenTofu's http backend writes, that the mask reads. Decoding into it is
// the allow-list: an object's private data, its identity, and its
// dependencies never reach the masked state.
type rawTFState struct {
	Version *int `json:"version"`
	Outputs map[string]struct {
		Value     any  `json:"value"`
		Type      any  `json:"type"`
		Sensitive bool `json:"sensitive"`
	} `json:"outputs"`
	Resources []struct {
		Module    string `json:"module"`
		Mode      string `json:"mode"`
		Type      string `json:"type"`
		Name      string `json:"name"`
		Provider  string `json:"provider"`
		Instances []struct {
			IndexKey            any               `json:"index_key"`
			Status              string            `json:"status"`
			Deposed             string            `json:"deposed"`
			Attributes          map[string]any    `json:"attributes"`
			AttributesFlat      map[string]string `json:"attributes_flat"`
			SensitiveAttributes []json.RawMessage `json:"sensitive_attributes"`
		} `json:"instances"`
	} `json:"resources"`
}

// pathStep is one step of a path of sensitive_attributes: an attribute's
// name, or an index into a list or a map.
type pathStep struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

// State masks a stored state, the version 4 JSON document OpenTofu
// writes to its http backend. It learns the state's secrets: the values
// at each path of each object's sensitive_attributes, and the sensitive
// outputs. Each such value becomes Sensitive before the sweep, and then
// every secret the Mask knows is swept from what is left, addresses and
// map keys included. A path that does not fit its value hides the part of
// the value it does reach whole. A state the mask cannot read is an
// error that quotes nothing of it.
func (m *Mask) State(raw []byte) (*State, error) {
	var in rawTFState
	if err := decode(raw, &in); err != nil {
		return nil, errors.New("read the state: it is not the JSON of an OpenTofu state")
	}
	if in.Version == nil || *in.Version != 4 {
		return nil, errors.New("read the state: the mask reads states of version 4 only")
	}
	out := &State{Resources: []StateObject{}, Outputs: map[string]StateOutput{}}
	for i, r := range in.Resources {
		module := r.Module
		for j, inst := range r.Instances {
			if inst.AttributesFlat != nil {
				return nil, fmt.Errorf("resource %d, instance %d: the state keeps its attributes in the flat form of Terraform 0.11, which the mask does not read", i, j)
			}
			var values any = inst.Attributes
			for k, p := range inst.SensitiveAttributes {
				var path []pathStep
				if err := json.Unmarshal(p, &path); err != nil {
					return nil, fmt.Errorf("resource %d, instance %d: sensitive_attributes[%d] is not a path", i, j, k)
				}
				var err error
				if values, err = m.hide(values, path); err != nil {
					return nil, fmt.Errorf("resource %d, instance %d: sensitive_attributes[%d]: %w", i, j, k, err)
				}
			}
			attrs, _ := values.(map[string]any)
			if attrs == nil || r.Mode != "managed" {
				// The paths above taught the mask the marked values of a
				// data source, or of any object but a managed resource;
				// the rest it shows nowhere.
				attrs = map[string]any{}
			}
			index, err := indexKey(inst.IndexKey)
			if err != nil {
				return nil, fmt.Errorf("resource %d, instance %d: %w", i, j, err)
			}
			obj := StateObject{Module: module, Mode: r.Mode, Type: r.Type, Name: r.Name, Index: inst.IndexKey, Provider: r.Provider,
				Deposed: inst.Deposed, Tainted: inst.Status == "tainted", Values: attrs, Sensitive: values == Sensitive}
			obj.Address = instanceAddress(module, r.Mode, r.Type, r.Name, index)
			out.Resources = append(out.Resources, obj)
		}
	}
	for name, o := range in.Outputs {
		if !o.Sensitive {
			out.Outputs[name] = StateOutput{Type: o.Type, Value: o.Value}
			continue
		}
		m.collect(o.Value)
		out.Outputs[name] = StateOutput{Sensitive: true, Type: kind(o.Type), Value: Sensitive}
	}
	if err := m.Sweep(out); err != nil {
		return nil, err
	}
	return out, nil
}

// hide replaces the value at path in v with Sensitive, and learns it. A
// value already Sensitive stays so. A step that names a key or an index
// that v lacks finds nothing to hide. A step that does not fit v, such as
// an attribute of a list, hides v whole.
func (m *Mask) hide(v any, path []pathStep) (any, error) {
	if v == nil || v == Sensitive {
		return v, nil
	}
	w, collection := dynamicValue(v)
	if len(path) == 0 {
		if w != nil {
			// The wrapper OpenTofu keeps a value of a dynamic type in
			// holds the value and its type, which is not secret.
			v = w["value"]
		}
		m.collect(v)
		return Sensitive, nil
	}
	if collection {
		// The path steps through the wrapper into the value, without
		// naming it.
		x, err := m.hide(w["value"], path)
		if err != nil {
			return nil, err
		}
		w["value"] = x
		return w, nil
	}
	step, rest := path[0], path[1:]
	// A step that does not fit hides the whole of v, which holds the
	// marked value: its values are learned, but not its keys, which are
	// the names of attributes, as in an element of a set of blocks.
	whole := func() (any, error) {
		m.collectValues(v)
		return Sensitive, nil
	}
	switch step.Type {
	case "get_attr":
		var name string
		if err := json.Unmarshal(step.Value, &name); err != nil {
			return nil, errors.New("a get_attr step whose value is not a string")
		}
		return m.hideKey(v, name, rest, whole)
	case "index":
		var key struct {
			Value json.RawMessage `json:"value"`
			Type  any             `json:"type"`
		}
		if err := json.Unmarshal(step.Value, &key); err != nil {
			return nil, errors.New("an index step whose value is not a typed key")
		}
		switch key.Type {
		case "string":
			var k string
			if err := json.Unmarshal(key.Value, &k); err != nil {
				return nil, errors.New("an index step of type string whose key is not a string")
			}
			return m.hideKey(v, k, rest, whole)
		case "number":
			list, ok := v.([]any)
			if !ok {
				return whole()
			}
			n, err := strconv.Atoi(string(key.Value))
			if err != nil {
				return whole()
			}
			if n < 0 || n >= len(list) {
				return v, nil
			}
			h, err := m.hide(list[n], rest)
			if err != nil {
				return nil, err
			}
			list[n] = h
			return list, nil
		default:
			// An element of a set, which a path names by its whole value.
			return whole()
		}
	default:
		// The type is not quoted: the mask quotes nothing of a state.
		return nil, errors.New("a step of a type the mask does not know")
	}
}

// dynamicValue returns v as the wrapper OpenTofu keeps a value of a
// dynamic type in, {"value": ..., "type": ...}, or nil if v is not one,
// and reports whether the value is a collection, which a path steps into
// through the wrapper. A map with those two keys whose type is not a
// collection's is stepped into as a map, by its keys.
func dynamicValue(v any) (w map[string]any, collection bool) {
	w, ok := v.(map[string]any)
	if !ok || len(w) != 2 {
		return nil, false
	}
	if _, ok := w["value"]; !ok {
		return nil, false
	}
	switch t := w["type"].(type) {
	case string:
		switch t {
		case "string", "number", "bool", "dynamic":
			return w, false
		}
	case []any:
		if len(t) == 2 {
			switch t[0] {
			case "object", "map", "list", "set", "tuple":
				return w, true
			}
		}
	}
	return nil, false
}

func (m *Mask) hideKey(v any, key string, rest []pathStep, whole func() (any, error)) (any, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return whole()
	}
	x, ok := obj[key]
	if !ok {
		return v, nil
	}
	h, err := m.hide(x, rest)
	if err != nil {
		return nil, err
	}
	obj[key] = h
	return obj, nil
}

// collectValues learns the strings and numbers in v, as collect does, but
// not the keys of its maps, which are names more often than secrets.
func (m *Mask) collectValues(v any) {
	switch v := v.(type) {
	case string:
		if v != Sensitive {
			m.collect(v)
		}
	case json.Number:
		m.collect(v)
	case map[string]any:
		for _, x := range v {
			m.collectValues(x)
		}
	case []any:
		for _, x := range v {
			m.collectValues(x)
		}
	}
}

// kind is the kind of OpenTofu's JSON of a type, such as "object" of
// ["object",{"a":"string"}], which names nothing the type holds.
func kind(t any) any {
	switch t := t.(type) {
	case string:
		return t
	case []any:
		if len(t) > 0 {
			if k, ok := t[0].(string); ok {
				return k
			}
		}
	}
	return nil
}

// indexKey is an instance's index_key as a key of an address: a string,
// a whole number, or nil for an instance with no key.
func indexKey(k any) (cty.Value, error) {
	switch k := k.(type) {
	case nil:
		return cty.NilVal, nil
	case string:
		return cty.StringVal(k), nil
	case json.Number:
		n, err := cty.ParseNumberVal(k.String())
		if err != nil {
			return cty.NilVal, errors.New("an index_key that is not a number")
		}
		return n, nil
	}
	return cty.NilVal, errors.New("an index_key that is neither a string nor a number")
}

// instanceAddress writes an instance's address as OpenTofu does, such as
// module.a["x"].data.b.c[0].
func instanceAddress(module, mode, typ, name string, key cty.Value) string {
	a := typ + "." + name
	if mode == "data" {
		a = "data." + a
	}
	if module != "" {
		a = module + "." + a
	}
	if key != cty.NilVal {
		_, text, ok := instanceKey(key)
		if !ok {
			// A key OpenTofu cannot write, such as 1.5, is swept whole.
			text = `["` + Sensitive + `"]`
		}
		a += text
	}
	return a
}

// IsType reports whether t, decoded from JSON, is a type as OpenTofu's
// JSON of types writes it, such as the type beside a value of a dynamic
// type in a state.
func IsType(t any) bool {
	b, err := json.Marshal(t)
	if err != nil {
		return false
	}
	_, err = ctyjson.UnmarshalType(b)
	return err == nil
}
