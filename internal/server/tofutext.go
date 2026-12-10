package server

import (
	"cmp"
	"strings"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/tofu"
)

// ownText is OpenTofu's own text of a plan as it may leave the run, or
// why the plan has none, in writ's words. Only the mask's PlanText lets
// the text out: it hides what doc, the masked plan, hides, and refuses a
// text it cannot hide a value in. A plan with no text is read from its
// document, as TofuDiff writes it.
func ownText(m *mask.Mask, raw tofu.Plan, doc *mask.Plan) (text, note string) {
	if raw.Text == nil {
		if raw.TextErr != nil {
			// A step's error is writ's own words: it leaves out what tofu
			// wrote.
			return "", "OpenTofu printed no text of this plan: " + raw.TextErr.Error()
		}
		return "", "OpenTofu printed no text of this plan"
	}
	text, err := m.PlanText(raw.JSON, doc, raw.Text)
	if err != nil {
		return "", "Writ withheld OpenTofu's text of this plan: " + err.Error()
	}
	return text, ""
}

// TextLines reads OpenTofu's own text of a plan as lines of the kinds
// TofuDiff gives its own: each line's kind is the action its symbol
// shows, "head" for the comment that names a change and for a heading,
// and "note" for any other comment. A heredoc's lines have a kind only
// where OpenTofu marks them added or removed.
func TextLines(text string) []DiffLine {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	out := make([]DiffLine, len(lines))
	heredoc := -1
	for i, line := range lines {
		trim := strings.TrimLeft(line, " ")
		indent := len(line) - len(trim)
		kind, symbol := textKind(trim)
		if heredoc >= 0 {
			switch {
			case indent == heredoc && strings.HasPrefix(trim, "EOT"):
				heredoc, kind = -1, ""
			case indent != heredoc+2 || kind == "head" || kind == "note":
				kind = ""
			}
		} else if indent == 2 && kind == "note" {
			kind = "head"
		}
		if heredoc < 0 && strings.HasSuffix(strings.TrimSuffix(line, " # forces replacement"), "<<-EOT") {
			heredoc = indent + symbol
		}
		out[i] = DiffLine{Kind: kind, Text: line}
	}
	return out
}

// textHeads are the lines of OpenTofu's text that head a part of it.
var textHeads = []string{"Plan: ", "Changes to Outputs:", "Note: Objects have changed outside of OpenTofu", "No changes.", "OpenTofu will perform the following actions:"}

// textKind is the kind of a line that starts at trim, and the width of
// its action symbol.
func textKind(trim string) (kind string, symbol int) {
	for _, s := range []struct{ prefix, kind string }{
		{"-/+ ", "replace"}, {"+/- ", "replace"}, {"<= ", "read"}, {"+ ", "create"}, {"- ", "delete"}, {"~ ", "update"}, {". ", "forget"},
	} {
		if strings.HasPrefix(trim, s.prefix) {
			return s.kind, len(s.prefix)
		}
	}
	if strings.HasPrefix(trim, "#") {
		return "note", 0
	}
	for _, h := range textHeads {
		if strings.HasPrefix(trim, h) {
			return "head", 0
		}
	}
	return "", 0
}

// TextBlock is the part of OpenTofu's text that shows one resource: the
// comment that names it and what happens to it, and its block.
type TextBlock struct {
	// Drift is set for a block under "Objects have changed outside of
	// OpenTofu".
	Drift bool
	Lines []DiffLine
}

// Shows reports whether the block is the one OpenTofu wrote for the
// resource change at address, deposed when it is a deposed object's, and
// moved from previous when the change only moves it.
func (b TextBlock) Shows(address, previous, deposed string) bool {
	if len(b.Lines) == 0 {
		return false
	}
	head := b.Lines[0].Text
	rest, ok := strings.CutPrefix(head, "  # "+address+" ")
	if !ok {
		return previous != "" && head == "  # "+previous+" has moved to "+address
	}
	if dep, ok := strings.CutPrefix(rest, "(deposed object "); ok {
		return deposed != "" && strings.HasPrefix(dep, deposed+")")
	}
	return deposed == ""
}

// TextParts are OpenTofu's own text of a plan, cut where a reader looks
// for one resource or for the outputs.
type TextParts struct {
	Blocks []TextBlock
	// Outputs are the lines under "Changes to Outputs:".
	Outputs []DiffLine
}

// SplitText cuts OpenTofu's text into the block of each resource and the
// changes to outputs. A block starts at a comment at the text's first
// indent and ends with the brace that closes its resource, which no line
// inside it reaches: OpenTofu indents a block's lines, and a heredoc's,
// further.
func SplitText(text string) TextParts {
	var parts TextParts
	lines := TextLines(text)
	drift := false
	for i := 0; i < len(lines); i++ {
		line := lines[i].Text
		switch {
		case strings.HasPrefix(line, "Note: Objects have changed outside of OpenTofu"):
			drift = true
		case strings.HasPrefix(line, "OpenTofu used the selected providers"), strings.HasPrefix(line, "OpenTofu will perform the following actions:"):
			drift = false
		case line == "Changes to Outputs:":
			end := i + 1
			for end < len(lines) && lines[end].Text != "" {
				end++
			}
			parts.Outputs = lines[i+1 : end]
			i = end
		case strings.HasPrefix(line, "  # "):
			end := i
			for end < len(lines) && lines[end].Text != "    }" {
				end++
			}
			if end == len(lines) {
				return parts
			}
			parts.Blocks = append(parts.Blocks, TextBlock{Drift: drift, Lines: lines[i : end+1]})
			i = end
		}
	}
	return parts
}

// WithoutOwnText says whose diff a plan shows when it keeps no text of
// OpenTofu's, and why, from the note the plan keeps.
func WithoutOwnText(note string) string {
	return "Writ wrote this diff from the masked plan. " + cmp.Or(note, "This plan was made before Writ kept OpenTofu's text") + "."
}

// PlanAsText is a plan's whole text as lines: the heading of text, the
// plan's stored text, then own, OpenTofu's own text of the plan, then the
// warnings, the risk, and the policy decision of text. A plan that keeps
// no text of OpenTofu's has TofuDiff of its document p in its place,
// under a line that says so with note, the plan's reason. A text that
// does not hold the list of changes, from a writ serve of another
// version, comes first as it is, and alone when the plan keeps no text.
func PlanAsText(text, own, note string, p *mask.Plan) []DiffLine {
	before, after, ok := strings.Cut(text, TofuSummary(p))
	if !ok {
		before, after = text, ""
	}
	var out []DiffLine
	plain := func(part string) {
		if part == "" {
			return
		}
		for line := range strings.SplitSeq(strings.TrimSuffix(part, "\n"), "\n") {
			out = append(out, DiffLine{Text: line})
		}
	}
	plain(before)
	switch {
	case own != "":
		// OpenTofu starts a text that opens with a note on a blank line,
		// and the heading ends with one.
		out = append(out, TextLines(strings.TrimLeft(own, "\n"))...)
	case ok:
		out = append(out, DiffLine{Kind: "note", Text: WithoutOwnText(note)}, DiffLine{})
		out = append(out, TofuDiff(p)...)
	}
	plain(after)
	return out
}
