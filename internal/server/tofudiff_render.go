package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/mr-karan/writ/internal/mask"
)

// This file draws the diffs of tofudiff.go as OpenTofu's human renderers
// do.

// ropts are OpenTofu's RenderHumanOpts. The overrides apply to one value
// and not to its parts, so clone drops them.
type ropts struct {
	showUnchanged, hideSymbols   bool
	overrideNull, overrideForces bool
}

func (o ropts) clone() ropts {
	return ropts{showUnchanged: o.showUnchanged, hideSymbols: o.hideSymbols}
}

func (o ropts) sym(action string) string {
	if o.hideSymbols {
		return ""
	}
	return diffSymbol(action) + " "
}

func (o ropts) forces(replace bool) string {
	if replace || o.overrideForces {
		return " # forces replacement"
	}
	return ""
}

func (o ropts) nullSuffix(action string) string {
	if !o.overrideNull && action == diffDelete {
		return " -> null"
	}
	return ""
}

func indent(n int) string { return strings.Repeat("    ", n) }

// important are the attributes OpenTofu always shows, and shows whole.
func important(key string) bool { return key == "id" || key == "name" || key == "tags" }

// attrName is an attribute's name, quoted unless it is an identifier.
func attrName(key string) string {
	if hclsyntax.ValidIdentifier(key) {
		return key
	}
	return strconv.Quote(key)
}

func unchanged(word string, n int) string {
	if n == 1 {
		return fmt.Sprintf("# (%d unchanged %s hidden)", n, word)
	}
	return fmt.Sprintf("# (%d unchanged %ss hidden)", n, word)
}

// render writes a value at the end of the last line, and the lines it
// takes after it.
func (w *diffWriter) render(n *dnode, ind int, o ropts) {
	switch n.kind {
	case nodePrimitive:
		b, a := primitiveText(n.before), primitiveText(n.after)
		switch n.action {
		case diffCreate:
			w.add(a + o.forces(n.replace))
		case diffDelete:
			w.add(b + o.nullSuffix(n.action) + o.forces(n.replace))
		case diffNoOp:
			w.add(b + o.forces(n.replace))
		default:
			w.add(b + " -> " + a + o.forces(n.replace))
		}
	case nodeString:
		w.str(n, ind, o)
	case nodeSensitive:
		w.add("(sensitive value)" + o.nullSuffix(n.action) + o.forces(n.replace))
	case nodeUnknown:
		if n.action == diffCreate {
			w.add("(known after apply)" + o.forces(n.replace))
			return
		}
		fo := o
		fo.overrideNull = true
		w.render(n.from, ind, fo)
		w.add(" -> (known after apply)" + o.forces(n.replace))
	case nodeTypeChange:
		co := o
		co.overrideNull = true
		w.render(n.from, ind, co)
		w.add(" -> ")
		w.render(n.to, ind, co)
	case nodeObject, nodeMap:
		w.object(n, ind, o)
	case nodeList:
		w.list(n, ind, o)
	case nodeBlock:
		w.block(n, ind, o)
	}
}

func primitiveText(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(v)
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return numberText(v.String())
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// numberText writes a JSON number as OpenTofu does, in full and without
// an exponent: 1.5e3 is 1500. A number whose exponent is beyond 64 keeps
// the text it has, so a number such as 1e100000000 never grows into a
// string of a hundred million digits.
func numberText(s string) string {
	i := strings.IndexAny(s, "eE")
	if i < 0 {
		return s
	}
	exp, err := strconv.Atoi(s[i+1:])
	if err != nil || exp < -64 || exp > 64 {
		return s
	}
	mant, sign := s[:i], ""
	if strings.HasPrefix(mant, "-") {
		mant, sign = mant[1:], "-"
	}
	whole, frac, _ := strings.Cut(mant, ".")
	digits, point := whole+frac, len(whole)+exp
	switch {
	case point <= 0:
		whole, frac = "0", strings.Repeat("0", -point)+digits
	case point >= len(digits):
		whole, frac = digits+strings.Repeat("0", point-len(digits)), ""
	default:
		whole, frac = digits[:point], digits[point:]
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if frac = strings.TrimRight(frac, "0"); frac != "" {
		whole += "." + frac
	}
	if whole == "0" {
		sign = ""
	}
	return sign + whole
}

func (w *diffWriter) object(n *dnode, ind int, o ropts) {
	if len(n.keys) == 0 {
		w.add("{}" + o.nullSuffix(n.action) + o.forces(n.replace))
		return
	}
	name := attrName
	word := "attribute"
	if n.kind == nodeMap {
		name, word = strconv.Quote, "element"
	}
	width := 0
	for _, k := range n.keys {
		width = max(width, len(name(k)))
	}
	co := o.clone()
	co.overrideNull = true
	w.add("{" + o.forces(n.replace))
	hidden := 0
	for _, k := range n.keys {
		c := n.children[k]
		ko := co
		if n.kind != nodeMap && important(k) {
			ko.showUnchanged = true
		} else if c.action == diffNoOp && !o.showUnchanged {
			hidden++
			continue
		}
		w.line(c.action, fmt.Sprintf("%s%s%-*s = ", indent(ind+1), ko.sym(c.action), width, name(k)))
		w.render(c, ind+1, ko)
		if n.kind == nodeMap && c.kind == nodeObject {
			w.add(",")
		}
	}
	if hidden > 0 {
		w.line("note", indent(ind+1)+o.sym(diffNoOp)+unchanged(word, hidden))
	}
	w.line("", indent(ind)+o.sym(diffNoOp)+"}"+o.nullSuffix(n.action))
}

func (w *diffWriter) list(n *dnode, ind int, o ropts) {
	if len(n.elems) == 0 {
		w.add("[]" + o.nullSuffix(n.action) + o.forces(n.replace))
		return
	}
	eo := o.clone()
	eo.overrideNull = true
	uo := o.clone()
	uo.showUnchanged = true
	var skipped []*dnode
	next := false
	w.add("[" + o.forces(n.replace))
	for _, e := range n.elems {
		if e.action == diffNoOp && !next && !o.showUnchanged {
			skipped = append(skipped, e)
			continue
		}
		next = false
		// OpenTofu shows the element before and after each change, so a
		// reader sees where in the list it is.
		if len(skipped) > 1 {
			w.line("note", indent(ind+1)+eo.sym(diffNoOp)+unchanged("element", len(skipped)-1))
		}
		if len(skipped) > 0 {
			last := skipped[len(skipped)-1]
			w.line(last.action, indent(ind+1)+uo.sym(last.action))
			w.render(last, ind+1, uo)
			w.add(",")
		}
		skipped = nil
		lo := eo
		if e.action == diffNoOp {
			lo = uo
		} else {
			next = true
		}
		w.line(e.action, indent(ind+1)+lo.sym(e.action))
		w.render(e, ind+1, lo)
		w.add(",")
	}
	if len(skipped) > 0 {
		w.line("note", indent(ind+1)+o.sym(diffNoOp)+unchanged("element", len(skipped)))
	}
	w.line("", indent(ind)+o.sym(diffNoOp)+"]"+o.nullSuffix(n.action))
}

func (w *diffWriter) block(n *dnode, ind int, o ropts) {
	if len(n.keys) == 0 && len(n.groups) == 0 {
		w.add("{}" + o.forces(n.replace))
		return
	}
	width := 0
	for _, k := range n.keys {
		width = max(width, len(attrName(k)))
	}
	ao := o.clone()
	w.add("{" + o.forces(n.replace))
	hidden := 0
	for _, k := range n.keys {
		c := n.children[k]
		ko := ao
		if important(k) {
			ko.showUnchanged = true
		} else if c.action == diffNoOp && !o.showUnchanged {
			hidden++
			continue
		}
		w.line(c.action, fmt.Sprintf("%s%s%-*s = ", indent(ind+1), ko.sym(c.action), width, attrName(k)))
		w.render(c, ind+1, ko)
	}
	if hidden > 0 {
		w.line("note", indent(ind+1)+o.sym(diffNoOp)+unchanged("attribute", hidden))
	}
	hiddenBlocks := 0
	for _, g := range n.groups {
		gap := false
		for _, b := range g.blocks {
			if b.action == diffNoOp && !o.showUnchanged {
				hiddenBlocks++
				continue
			}
			// A blank line parts the attributes from each group of blocks.
			if !gap && len(n.keys) > 0 {
				w.line("", "")
				gap = true
			}
			bo := o.clone()
			bo.overrideForces = g.replace
			w.line(b.action, indent(ind+1)+bo.sym(b.action)+attrName(g.key)+" ")
			w.render(b, ind+1, bo)
		}
	}
	if hiddenBlocks > 0 {
		w.line("", "")
		w.line("note", indent(ind+1)+o.sym(diffNoOp)+unchanged("block", hiddenBlocks))
	}
	w.line("", indent(ind)+o.sym(diffNoOp)+"}")
}

// str writes a string: on one line, over lines as a heredoc, or, when it
// holds JSON, as the jsonencode of its diff.
func (w *diffWriter) str(n *dnode, ind int, o ropts) {
	var lines []DiffLine
	content := func(kind, sym, text string) {
		lines = append(lines, DiffLine{kind, indent(ind+1) + o.sym(sym) + escapeControl(text)})
	}
	switch n.action {
	case diffCreate, diffNoOp:
		s := n.astr
		if s.json != nil {
			before := evalString{}
			if n.action == diffNoOp {
				before = s
			}
			w.jsonString(n, ind, o, before, s)
			return
		}
		if !s.multi {
			w.add(s.simple() + o.forces(n.replace))
			return
		}
		for _, l := range s.lines() {
			content(n.action, diffNoOp, l)
		}
	case diffDelete:
		s := n.bstr
		if s.json != nil {
			w.jsonString(n, ind, o, s, evalString{})
			return
		}
		if !s.multi {
			w.add(s.simple() + o.nullSuffix(n.action) + o.forces(n.replace))
			return
		}
		for _, l := range s.lines() {
			content(n.action, diffNoOp, l)
		}
	default:
		b, a := n.bstr, n.astr
		if b.json != nil && a.json != nil {
			w.jsonString(n, ind, o, b, a)
			return
		}
		if b.json != nil || a.json != nil {
			co := o
			co.overrideNull = true
			w.render(&dnode{kind: nodeString, action: diffDelete, bstr: b}, ind, co)
			w.add(" -> ")
			w.render(&dnode{kind: nodeString, action: diffCreate, astr: a}, ind, co)
			return
		}
		if !b.multi && !a.multi {
			w.add(b.simple() + " -> " + a.simple() + o.forces(n.replace))
			return
		}
		bl, al := b.lines(), a.lines()
		if slices.Equal(bl, al) {
			// Only a newline at the end differs, which a heredoc does
			// not show.
			w.add(b.simple() + " -> " + a.simple() + o.forces(n.replace))
			return
		}
		for _, p := range pairs(len(bl), len(al), func(i, j int) bool { return bl[i] == al[j] }, func(int, int) bool { return false }) {
			switch {
			case p[0] < 0:
				content(diffCreate, diffCreate, al[p[1]])
			case p[1] < 0:
				content(diffDelete, diffDelete, bl[p[0]])
			default:
				content(diffNoOp, diffNoOp, bl[p[0]])
			}
		}
	}
	w.add("<<-EOT" + o.forces(n.replace))
	w.lines = append(w.lines, lines...)
	end := n.action
	if end == diffUpdate {
		end = diffNoOp
	}
	w.line(end, indent(ind)+o.sym(diffNoOp)+"EOT"+o.nullSuffix(n.action))
}

// jsonString writes a string that holds JSON as the jsonencode of the diff
// of its JSON. A side with no JSON is absent.
func (w *diffWriter) jsonString(n *dnode, ind int, o ropts, before, after evalString) {
	d := differ{json: true}
	j := d.compute(dval{before: before.json, after: after.json, beforeSet: n.action != diffCreate, afterSet: n.action != diffDelete})
	action := n.action
	jo := o.clone()
	jo.overrideNull = true
	whitespace, replace := "", ""
	if j.action == diffNoOp && n.action == diffUpdate {
		// The JSON is the same: only its whitespace changed.
		whitespace = " # whitespace changes"
		if n.replace {
			whitespace = " # whitespace changes force replacement"
		}
		jo.showUnchanged = true
		action = diffNoOp
	} else {
		replace = o.forces(n.replace)
	}
	if n.action == diffCreate || n.action == diffDelete {
		action = diffNoOp
	}
	lead := indent(ind+1) + o.sym(action)
	sub := &diffWriter{}
	sub.line(action, lead)
	sub.render(j, ind+1, jo)
	if len(sub.lines) == 1 {
		w.add("jsonencode(" + strings.TrimPrefix(sub.lines[0].Text, lead) + ")" + whitespace + replace)
		return
	}
	w.add("jsonencode(" + whitespace)
	sub.add(replace)
	w.lines = append(w.lines, sub.lines...)
	w.line("", indent(ind)+o.sym(diffNoOp)+")"+o.nullSuffix(n.action))
}

// outputs writes the outputs that change, as OpenTofu does under "Changes
// to Outputs:".
func (w *diffWriter) outputs(changes map[string]mask.Change) {
	width := 0
	for k := range changes {
		width = max(width, len(attrName(k)))
	}
	for _, k := range slices.Sorted(maps.Keys(changes)) {
		c := changes[k]
		d := differ{secret: pathSet(c.ChangedSensitivePaths), objects: true}
		n := d.compute(dval{before: c.Before, after: c.After, beforeSet: c.Before != nil, afterSet: c.After != nil,
			unknown: c.AfterUnknown, bmark: c.BeforeSensitive, amark: c.AfterSensitive})
		if n.action == diffNoOp {
			continue
		}
		w.line(n.action, fmt.Sprintf("%s %-*s = ", diffSymbol(n.action), width, attrName(k)))
		w.render(n, 0, ropts{})
	}
}
