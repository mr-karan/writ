package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/mr-karan/writ/internal/mask"
)

// DiffLine is one line of TofuDiff. Kind is the action the line's symbol
// shows: create, delete, update, replace, read, or forget. It is "head"
// for the comment that names a change, or the plan's summary, "note" for
// any other comment, and "" for a line that changes nothing.
type DiffLine struct {
	Kind, Text string
}

// DiffText joins the lines of TofuDiff as text.
func DiffText(lines []DiffLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// TofuDiff writes an OpenTofu plan's masked document as `tofu show` writes
// the saved plan: each change under its `# address` comment, with the
// unchanged attributes and blocks counted, then the summary and the
// outputs that change. It reads only the masked document, so a value the
// mask replaced reads as the mask wrote it, and a value under a sensitive
// mark as (sensitive value).
//
// The masked document has no provider schema, so the shape of a value
// stands in for it: a list of objects directly in a resource or a block
// is a list of nested blocks, an object of primitive values is a map, and
// any other object is an object.
func TofuDiff(p *mask.Plan) []DiffLine {
	w := &diffWriter{}
	shown := 0
	var add, change, destroy, forget, imports int
	for _, c := range p.ResourceChanges {
		if w.change(c) {
			shown++
		}
		a := tofuActions[strings.Join(c.Change.Actions, ",")]
		add, change, destroy, forget = add+a.add, change+a.change, destroy+a.destroy, forget+a.forget
		if c.Change.Importing != nil {
			imports++
		}
	}
	outputs := &diffWriter{}
	outputs.outputs(p.OutputChanges)
	switch {
	case shown > 0:
		var b strings.Builder
		b.WriteString("Plan: ")
		if imports > 0 {
			fmt.Fprintf(&b, "%d to import, ", imports)
		}
		fmt.Fprintf(&b, "%d to add, %d to change, %d to destroy", add, change, destroy)
		if forget > 0 {
			fmt.Fprintf(&b, ", %d to forget", forget)
		}
		b.WriteString(".")
		w.line("head", b.String())
	case len(outputs.lines) == 0:
		w.line("head", "No changes. Your infrastructure matches the configuration.")
	}
	if len(outputs.lines) > 0 {
		if shown > 0 {
			w.line("", "")
		}
		w.line("head", "Changes to Outputs:")
		w.lines = append(w.lines, outputs.lines...)
		if shown == 0 {
			w.line("", "")
			w.line("", "You can apply this plan to save these new output values to the OpenTofu")
			w.line("", "state, without changing any real infrastructure.")
		}
	}
	return w.lines
}

type diffWriter struct{ lines []DiffLine }

// line starts a line.
func (w *diffWriter) line(kind, text string) {
	w.lines = append(w.lines, DiffLine{kind, escapeControl(text)})
}

// add writes text at the end of the last line.
func (w *diffWriter) add(text string) { w.lines[len(w.lines)-1].Text += escapeControl(text) }

// escapeControl escapes each character of a line that a terminal or a
// page could act on rather than show, such as ESC or a right-to-left
// override, as Go quotes it, and keeps the rest of the line as it is,
// where printable quotes it whole: a line of a heredoc writes a string as
// it is, and an address or a name comes from the state. A tab stays.
func escapeControl(s string) string {
	if !strings.ContainsFunc(s, unprintable) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unprintable(r) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func unprintable(r rune) bool { return r != '\t' && !unicode.IsGraphic(r) }

// Actions of a value. A value that changes nothing has none.
const (
	diffCreate = "create"
	diffDelete = "delete"
	diffUpdate = "update"
	diffNoOp   = ""
)

// diffSymbol is the symbol OpenTofu writes before a change of actions,
// the list of a resource change joined by commas, or the action of a
// value.
func diffSymbol(actions string) string {
	switch actions {
	case diffCreate:
		return "  +"
	case diffDelete:
		return "  -"
	case diffUpdate:
		return "  ~"
	case "delete,create":
		return "-/+"
	case "create,delete":
		return "+/-"
	case "forget,create":
		return "  ./+"
	case "read":
		return " <="
	case "forget":
		return "  ."
	}
	return "   "
}

// changeKind is the kind of the line that opens a resource change.
func changeKind(actions string) string {
	switch actions {
	case "create", "delete", "update", "read", "forget":
		return actions
	case "delete,create", "create,delete", "forget,create":
		return "replace"
	}
	return ""
}

// change writes one resource change, and reports whether OpenTofu shows
// it: it hides a change that does nothing, and the delete of a data
// source.
func (w *diffWriter) change(c mask.ResourceChange) bool {
	actions := strings.Join(c.Change.Actions, ",")
	importing := c.Change.Importing != nil
	moved := c.PreviousAddress != "" && c.PreviousAddress != c.Address
	if _, ok := tofuActions[actions]; !ok || actions == "no-op" && !moved && !importing || actions == "delete" && c.Mode != "managed" {
		return false
	}
	kind := "head"
	for _, text := range changeComment(c, actions) {
		w.line(kind, text)
		kind = "note"
	}
	d := differ{replace: pathSet(c.Change.ReplacePaths), secret: pathSet(c.Change.ChangedSensitivePaths)}
	v := dval{before: c.Change.Before, after: c.Change.After, unknown: c.Change.AfterUnknown, bmark: c.Change.BeforeSensitive, amark: c.Change.AfterSensitive}
	o := ropts{showUnchanged: importing}
	if actions == "forget" {
		// OpenTofu shows every attribute of what it forgets, as it is, with
		// no symbol.
		v.after, v.amark, v.unknown = v.before, v.bmark, nil
		o = ropts{showUnchanged: true, hideSymbols: true}
	}
	mode := "resource"
	if c.Mode != "managed" {
		mode = "data"
	}
	w.line(changeKind(actions), fmt.Sprintf("%s %s %q %q ", diffSymbol(actions), mode, c.Type, c.Name))
	w.render(d.block(v), 0, o)
	w.line("", "")
	return true
}

// changeComment is the comment OpenTofu writes above a resource change.
func changeComment(c mask.ResourceChange, actions string) []string {
	addr := c.Address
	if c.Deposed != "" {
		addr = fmt.Sprintf("%s (deposed object %s)", addr, c.Deposed)
	}
	var out []string
	note := func(s string) { out = append(out, "  # "+s) }
	printedMoved, printedImported := false, false
	switch actions {
	case "create":
		note(addr + " will be created")
	case "read":
		note(addr + " will be read during apply")
		switch c.ActionReason {
		case "read_because_config_unknown":
			note("(config refers to values not yet known)")
		case "read_because_dependency_pending":
			note("(depends on a resource or a module with changes pending)")
		case "read_because_check_nested":
			note("(config will be reloaded to verify a check block)")
		}
	case "update":
		note(addr + " will be updated in-place")
	case "delete,create", "create,delete":
		switch c.ActionReason {
		case "replace_because_tainted":
			note(addr + " is tainted, so it must be replaced")
		case "replace_by_request":
			note(addr + " will be replaced, as requested")
		case "replace_by_triggers":
			note(addr + " will be replaced due to changes in replace_triggered_by")
		default:
			note(addr + " must be replaced")
		}
	case "forget,create":
		note(addr + " must be replaced - older instance will not be destroyed (lifecycle.destroy = false)")
	case "delete":
		note(addr + " will be destroyed")
		switch c.ActionReason {
		case "delete_because_no_resource_config":
			note(fmt.Sprintf("(because %s.%s is not in configuration)", c.Type, c.Name))
		case "delete_because_no_move_target":
			note(fmt.Sprintf("(because %s was moved to %s, which is not in configuration)", c.PreviousAddress, c.Address))
		case "delete_because_no_module":
			note(fmt.Sprintf("(because %s is not in configuration)", c.ModuleAddress))
		case "delete_because_wrong_repetition":
			switch c.Index.(type) {
			case nil:
				note("(because resource uses count or for_each)")
			case json.Number, float64:
				note("(because resource does not use count)")
			case string:
				note("(because resource does not use for_each)")
			}
		case "delete_because_count_index":
			note(fmt.Sprintf("(because index [%s] is out of range for count)", indexText(c.Index)))
		case "delete_because_each_key":
			note(fmt.Sprintf("(because key [%s] is not in for_each map)", indexText(c.Index)))
		}
		if c.Deposed != "" {
			note("(left over from a partially-failed replacement of this instance)")
		}
	case "forget":
		note(addr + " will be removed from the OpenTofu state but will not be destroyed")
	case "no-op":
		switch {
		case c.PreviousAddress != "" && c.PreviousAddress != c.Address:
			note(fmt.Sprintf("%s has moved to %s", c.PreviousAddress, addr))
			printedMoved = true
		case c.Change.Importing != nil:
			note(addr + " will be imported")
			if c.Change.GeneratedConfig != "" {
				note("(config will be generated)")
			}
			printedImported = true
		}
	}
	if c.PreviousAddress != "" && c.PreviousAddress != c.Address && !printedMoved {
		note(fmt.Sprintf("(moved from %s)", c.PreviousAddress))
	}
	if c.Change.Importing != nil && !printedImported {
		note(fmt.Sprintf("(imported from %q)", c.Change.Importing.ID))
		if slices.Contains(c.Change.Actions, "delete") {
			note("Warning: this will destroy the imported resource")
		}
	}
	return out
}

// indexText is a resource's index key as JSON writes it: 0 or "a".
func indexText(index any) string {
	b, err := json.Marshal(index)
	if err != nil {
		return ""
	}
	return string(b)
}

// pathSet is a set of the attribute paths of a plan, each by pathKey.
func pathSet(paths [][]any) map[string]bool {
	set := map[string]bool{}
	for _, p := range paths {
		key := ""
		for _, step := range p {
			key = pathKey(key, fmt.Sprint(step))
		}
		set[key] = true
	}
	return set
}

func pathKey(parent, step string) string { return parent + "\x1f" + step }

// dval is one value of a change, before and after, with its marks. A
// value is set when its object holds the key or its list the index, even
// as null; a block's attributes are never set, so null is absent there.
type dval struct {
	before, after       any
	beforeSet, afterSet bool
	// unknown is the value's part of after_unknown, bmark and amark its
	// parts of before_sensitive and after_sensitive.
	unknown, bmark, amark any
	path                  string
}

func (v dval) child(key string) dval {
	b, inB := mapOf(v.before)[key]
	a, inA := mapOf(v.after)[key]
	u := mapOf(v.unknown)[key]
	return dval{before: b, after: a, beforeSet: inB, afterSet: inA || u == true, unknown: u,
		bmark: mapOf(v.bmark)[key], amark: mapOf(v.amark)[key], path: pathKey(v.path, key)}
}

func (v dval) elem(bi, ai int) dval {
	bl, al := listOf(v.before), listOf(v.after)
	e := dval{path: pathKey(v.path, strconv.Itoa(max(ai, bi)))}
	if bi >= 0 {
		e.before, e.beforeSet, e.bmark = bl[bi], true, elemAt(listOf(v.bmark), bi)
	}
	if ai >= 0 {
		e.after, e.afterSet, e.unknown, e.amark = al[ai], true, elemAt(listOf(v.unknown), ai), elemAt(listOf(v.amark), ai)
		e.path = pathKey(v.path, strconv.Itoa(ai))
	}
	return e
}

// onlyBefore is the value as a delete sees it, onlyAfter as a create does.
func (v dval) onlyBefore() dval {
	return dval{before: v.before, beforeSet: true, bmark: v.bmark, path: v.path}
}

func (v dval) onlyAfter() dval {
	return dval{after: v.after, afterSet: true, unknown: v.unknown, amark: v.amark, path: v.path}
}

func (v dval) absentBefore() bool { return v.before == nil && !v.beforeSet }
func (v dval) absentAfter() bool  { return v.after == nil && !v.afterSet && v.unknown != true }

// action is the action of a value with no parts: OpenTofu's
// CalculateAction.
func (v dval) action() string {
	switch {
	case v.absentBefore() && !v.absentAfter():
		return diffCreate
	case v.absentAfter() && !v.absentBefore():
		return diffDelete
	case reflect.DeepEqual(v.before, v.after) && v.beforeSet == v.afterSet && v.unknown != true:
		return diffNoOp
	}
	return diffUpdate
}

func mapOf(v any) map[string]any { m, _ := v.(map[string]any); return m }
func listOf(v any) []any         { l, _ := v.([]any); return l }

func elemAt(l []any, i int) any {
	if i < 0 || i >= len(l) {
		return nil
	}
	return l[i]
}

type nodeKind int

const (
	nodePrimitive nodeKind = iota
	nodeString
	nodeSensitive
	nodeUnknown
	nodeTypeChange
	nodeObject
	nodeMap
	nodeList
	nodeBlock
)

// dnode is the diff of one value, as OpenTofu's renderers draw it.
type dnode struct {
	kind    nodeKind
	action  string
	replace bool
	// before and after are the values of a primitive, bstr and astr of a
	// string.
	before, after any
	bstr, astr    evalString
	// from is what an unknown value was, and from and to are the two sides
	// of a change of type.
	from, to *dnode
	// keys are the attributes of an object, a map, or a block, sorted, and
	// children their diffs.
	keys     []string
	children map[string]*dnode
	// groups are the nested blocks of a block, by name.
	groups []blockGroup
	elems  []*dnode
}

type blockGroup struct {
	key     string
	replace bool
	blocks  []*dnode
}

// differ computes the diffs of one change's values.
type differ struct {
	// replace and secret are the change's replace_paths and
	// changed_sensitive_paths.
	replace, secret map[string]bool
	// json is set inside a string that holds JSON, which has no marks.
	json bool
	// objects is set for a value of no schema, an output's, whose objects
	// are never maps.
	objects bool
	// dynamic holds the paths of the values of a dynamic type, which
	// OpenTofu draws as an output's: their objects are never maps, and
	// their lists of objects never blocks.
	dynamic map[string]bool
}

func (d *differ) compute(v dval) *dnode {
	if d.dynamic[v.path] && !d.objects {
		dd := *d
		dd.objects = true
		return dd.compute(v)
	}
	if !d.json {
		if n := d.sensitive(v); n != nil {
			return n
		}
		if v.unknown == true {
			n := &dnode{kind: nodeUnknown, action: diffCreate, replace: d.replace[v.path]}
			if v.before != nil {
				n.action, n.from = diffUpdate, d.compute(v.onlyBefore())
			}
			return n
		}
	}
	kb, ka := shapeOf(v.before), shapeOf(v.after)
	if kb != shapeNull && ka != shapeNull && kb != ka && (kb != shapePrimitive || ka != shapePrimitive) {
		// tofu 1.13.9 writes no "# forces replacement" on either side of
		// a change of type, even when replace_paths holds the path.
		from, to := d.compute(v.onlyBefore()), d.compute(v.onlyAfter())
		from.replace, to.replace = false, false
		return &dnode{kind: nodeTypeChange, action: diffUpdate, replace: d.replace[v.path], from: from, to: to}
	}
	switch max(kb, ka) {
	case shapeObject:
		return d.object(v)
	case shapeList:
		return d.list(v)
	}
	n := &dnode{kind: nodePrimitive, action: v.action(), replace: d.replace[v.path], before: v.before, after: v.after}
	_, bs := v.before.(string)
	_, as := v.after.(string)
	if (bs || v.before == nil) && (as || v.after == nil) && (bs || as) {
		n.kind, n.bstr, n.astr = nodeString, evalStr(v.before), evalStr(v.after)
	}
	return n
}

// sensitive is the diff of a value under a sensitive mark, or one the
// mask replaced, nil for any other value.
func (d *differ) sensitive(v dval) *dnode {
	bs := v.before != nil && (v.bmark == true || v.before == mask.Sensitive)
	as := (v.after != nil || v.unknown == true) && (v.amark == true || v.after == mask.Sensitive)
	if !bs && !as {
		return nil
	}
	n := &dnode{kind: nodeSensitive, action: v.action(), replace: d.replace[v.path]}
	if n.action == diffNoOp && (d.secret[v.path] || bs != as) {
		n.action = diffUpdate
	}
	return n
}

type valueShape int

const (
	shapeNull valueShape = iota
	shapePrimitive
	shapeObject
	shapeList
)

func shapeOf(v any) valueShape {
	switch v.(type) {
	case nil:
		return shapeNull
	case map[string]any:
		return shapeObject
	case []any:
		return shapeList
	}
	return shapePrimitive
}

// keys are the keys of a value's object before, after, and unknown, sorted.
func keys(v dval) []string {
	ks := slices.Collect(maps.Keys(mapOf(v.before)))
	ks = slices.AppendSeq(ks, maps.Keys(mapOf(v.after)))
	ks = slices.AppendSeq(ks, maps.Keys(mapOf(v.unknown)))
	slices.Sort(ks)
	return slices.Compact(ks)
}

// whole is the action of a value with parts: a create or a delete when it
// has no side, else an update when a part changes.
func whole(v dval, n *dnode, changed bool) {
	switch {
	case v.before == nil:
		n.action = diffCreate
	case v.after == nil && v.unknown != true:
		n.action = diffDelete
	case changed:
		n.action = diffUpdate
	}
}

func (d *differ) object(v dval) *dnode {
	n := &dnode{kind: nodeObject, replace: d.replace[v.path], children: map[string]*dnode{}}
	if !d.json && !d.objects && primitives(mapOf(v.before)) && primitives(mapOf(v.after)) {
		n.kind = nodeMap
	}
	changed := false
	for _, k := range keys(v) {
		c := d.compute(v.child(k))
		n.keys = append(n.keys, k)
		n.children[k] = c
		changed = changed || c.action != diffNoOp
	}
	whole(v, n, changed)
	return n
}

func primitives(m map[string]any) bool {
	for _, x := range m {
		if s := shapeOf(x); s == shapeObject || s == shapeList {
			return false
		}
	}
	return true
}

func (d *differ) list(v dval) *dnode {
	n := &dnode{kind: nodeList, replace: d.replace[v.path]}
	bl, al := listOf(v.before), listOf(v.after)
	ul := listOf(v.unknown)
	changed := false
	eq := func(i, j int) bool { return reflect.DeepEqual(bl[i], al[j]) && !holds(elemAt(ul, j)) }
	obj := func(i, j int) bool { return shapeOf(bl[i]) == shapeObject && shapeOf(al[j]) == shapeObject }
	for _, p := range pairs(len(bl), len(al), eq, obj) {
		e := d.compute(v.elem(p[0], p[1]))
		n.elems = append(n.elems, e)
		changed = changed || e.action != diffNoOp
	}
	whole(v, n, changed)
	return n
}

// block is the diff of a resource or a nested block. Its attributes are
// never set, so a null one is absent, and one null before and after is
// left out.
func (d *differ) block(v dval) *dnode {
	n := &dnode{kind: nodeBlock, replace: d.replace[v.path], children: map[string]*dnode{}}
	changed := false
	for _, k := range keys(v) {
		c := v.child(k)
		c.beforeSet, c.afterSet = false, false
		if !d.dynamic[c.path] && blockList(c) {
			g := d.blockList(c, k)
			n.groups = append(n.groups, g)
			for _, b := range g.blocks {
				changed = changed || b.action != diffNoOp
			}
			continue
		}
		cn := d.compute(c)
		if cn.action == diffNoOp && c.before == nil && c.after == nil {
			continue
		}
		n.keys = append(n.keys, k)
		n.children[k] = cn
		changed = changed || cn.action != diffNoOp
	}
	whole(v, n, changed)
	return n
}

// blockList reports whether a value is a list of nested blocks: a list of
// objects on at least one side, and on the other one or nothing.
func blockList(v dval) bool {
	if v.unknown == true {
		return false
	}
	some := false
	for _, side := range []any{v.before, v.after} {
		if side == nil {
			continue
		}
		l, ok := side.([]any)
		if !ok {
			return false
		}
		for _, x := range l {
			if shapeOf(x) != shapeObject {
				return false
			}
		}
		some = some || len(l) > 0
	}
	return some
}

func (d *differ) blockList(v dval, key string) blockGroup {
	g := blockGroup{key: key, replace: d.replace[v.path]}
	bl, al := listOf(v.before), listOf(v.after)
	ul := listOf(v.unknown)
	eq := func(i, j int) bool { return reflect.DeepEqual(bl[i], al[j]) && !holds(elemAt(ul, j)) }
	for _, p := range pairs(len(bl), len(al), eq, func(int, int) bool { return true }) {
		e := v.elem(p[0], p[1])
		e.beforeSet, e.afterSet = false, false
		g.blocks = append(g.blocks, d.block(e))
	}
	return g
}

// holds reports whether a mark tree, such as after_unknown, marks
// anything.
func holds(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case map[string]any:
		for _, x := range v {
			if holds(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, holds)
	}
	return false
}

// maxLCS bounds the table of the longest common subsequence of two lists.
// Longer lists match only their common head and tail.
const maxLCS = 1 << 20

// pairs matches the elements of two lists as OpenTofu's ProcessSlice
// does: by their longest common subsequence, with each other element
// deleted or created, except that a deleted object followed by a created
// one is one object updated. Each pair is a before index and an after
// index, -1 for none.
func pairs(nb, na int, eq, obj func(i, j int) bool) [][2]int {
	var common [][2]int
	if nb*na <= maxLCS {
		t := make([][]int, nb+1)
		for i := range t {
			t[i] = make([]int, na+1)
		}
		for i := nb - 1; i >= 0; i-- {
			for j := na - 1; j >= 0; j-- {
				if eq(i, j) {
					t[i][j] = t[i+1][j+1] + 1
				} else {
					t[i][j] = max(t[i+1][j], t[i][j+1])
				}
			}
		}
		for i, j := 0, 0; i < nb && j < na; {
			switch {
			case eq(i, j):
				common = append(common, [2]int{i, j})
				i, j = i+1, j+1
			case t[i+1][j] >= t[i][j+1]:
				i++
			default:
				j++
			}
		}
	} else {
		head := 0
		for head < nb && head < na && eq(head, head) {
			common = append(common, [2]int{head, head})
			head++
		}
		var tail [][2]int
		for i, j := nb-1, na-1; i >= head && j >= head && eq(i, j); i, j = i-1, j-1 {
			tail = append([][2]int{{i, j}}, tail...)
		}
		common = append(common, tail...)
	}
	var out [][2]int
	b, a, c := 0, 0, 0
	for b < nb || a < na || c < len(common) {
		for b < nb && (c >= len(common) || b < common[c][0]) {
			if a < na && obj(b, a) && (c >= len(common) || a < common[c][1]) {
				out = append(out, [2]int{b, a})
				b, a = b+1, a+1
				continue
			}
			out = append(out, [2]int{b, -1})
			b++
		}
		for a < na && (c >= len(common) || a < common[c][1]) {
			out = append(out, [2]int{-1, a})
			a++
		}
		if c < len(common) {
			out = append(out, common[c])
			b, a, c = b+1, a+1, c+1
		}
	}
	return out
}

// evalString is a string as OpenTofu reads it to draw it: JSON, many
// lines, or one.
type evalString struct {
	str         string
	json        any
	multi, null bool
}

func evalStr(v any) evalString {
	s, ok := v.(string)
	if !ok {
		return evalString{str: "null", null: true}
	}
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		var jv any
		if dec.Decode(&jv) == nil {
			if _, err := dec.Token(); errors.Is(err, io.EOF) {
				return evalString{str: s, json: jv}
			}
		}
	}
	if strings.Contains(s, "\n") {
		return evalString{str: s, multi: true}
	}
	return evalString{str: s}
}

// lines are the lines of a multiline string as a heredoc writes them: a
// heredoc ends each line with a newline, so the last newline adds no
// line. OpenTofu trims the space around the string as well; the lines
// keep it, so an indentation or a blank line at the end shows.
func (e evalString) lines() []string {
	return strings.Split(strings.TrimSuffix(e.str, "\n"), "\n")
}

func (e evalString) simple() string {
	if e.null {
		return e.str
	}
	return strconv.Quote(e.str)
}
