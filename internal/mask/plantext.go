package mask

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

// MaxPlanText bounds the text of a plan that PlanText returns.
const MaxPlanText = 16 << 20

// PlanText masks text, `tofu show -no-color` of the saved plan whose `tofu
// show -json` is raw, so that it shows no value that doc, the document
// Plan made of raw, hides. OpenTofu prints (sensitive value) for a value
// under a mark and prints every other value, so the text needs the sweep
// the document had, and nothing else: PlanText knows no rule of its own
// for what is a secret.
//
//   - Every line is swept for the secrets the Mask has learned.
//   - Where the document differs from the raw plan outside a mark, the
//     text must come out the same. A value the line sweep leaves another
//     way hides its whole attribute, which then reads (sensitive): a
//     secret of several lines that OpenTofu prints as a heredoc, one
//     inside a JSON text that OpenTofu prints through jsonencode, and a
//     short secret that the sweep replaces only where it is a whole value.
//   - A comment writes an address, an import id, and an instance key as
//     the document has them. OpenTofu writes each its own way: an address
//     as the plan's JSON has it, an import id as it is, with no escape,
//     and the key in the reason of a change as JSON.
//
// It fails closed: an error means the text must not leave the run, and
// the plan is read from its document instead. It is an error when the
// text does not have the shape OpenTofu 1.13 writes, when a value the
// document hides has no attribute to hide it under, such as an attribute
// name the sweep replaced, when an import id holds a character that
// would break a line of the text, and when the plan imports by a
// resource's identity, which the document does not hold.
//
// A second pass, verify, then reads the result without reading its
// shape: no line may hold a value the sweep hid in the document, in any
// form OpenTofu prints one. A line the first pass misread therefore
// drops the text and shows nothing. The error quotes nothing of the
// plan.
func (m *Mask) PlanText(raw []byte, doc *Plan, text []byte) (string, error) {
	switch {
	case len(text) > MaxPlanText:
		return "", fmt.Errorf("OpenTofu's text of the plan is larger than the %d MiB writ serve keeps", MaxPlanText>>20)
	case !utf8.Valid(text):
		return "", errors.New("OpenTofu's text of the plan is not UTF-8")
	}
	var in rawPlan
	if err := decode(raw, &in); err != nil {
		return "", fmt.Errorf("read the plan: %w", err)
	}
	sweep, err := m.scan()
	if err != nil {
		return "", err
	}
	var written textWritten
	if err := json.Unmarshal(raw, &written); err != nil {
		return "", fmt.Errorf("read the plan: %w", err)
	}
	t := &planText{
		sweep: sweep, hide: map[string]bool{}, replace: map[string]string{}, imports: map[string]string{},
		long: map[string]struct{}{}, quoted: map[string]bool{}, content: map[int]bool{},
	}
	if err := t.compare(&in, doc, &written); err != nil {
		return "", err
	}
	whole, err := t.imported(string(text))
	if err != nil {
		return "", err
	}
	out, err := t.mask(whole)
	if err != nil {
		return "", err
	}
	if sweep.err != nil {
		return "", sweep.err
	}
	if err := t.verify(out); err != nil {
		return "", err
	}
	return strings.Join(out, "\n"), nil
}

// planText is one pass of PlanText.
type planText struct {
	// sweep sweeps as Plan swept the document.
	sweep *scan
	// hide are the attributes and keys whose whole value the text hides,
	// because the document hides a value under them that the line sweep
	// does not hide the same way.
	hide map[string]bool
	// replace maps what a comment of the text quotes, such as an address,
	// to how the document writes it.
	replace map[string]string
	// imports maps the comment OpenTofu writes of an import whose id the
	// document changed, whole, to that comment with the document's id.
	imports map[string]string
	// long and quoted are the forms OpenTofu prints of each value the
	// sweep hid in the document, which verify looks for in every line:
	// long anywhere, and quoted, the forms of a value shorter than
	// minSubstring, between quotes.
	long   map[string]struct{}
	quoted map[string]bool
	// content are the lines of the output that are a heredoc's text.
	content map[int]bool
}

var errTextShape = errors.New("OpenTofu's text of the plan does not have the shape the mask reads")

// errUnhidden is a value the document hides that the text has no
// attribute to hide under.
func errUnhidden(what string) error {
	return fmt.Errorf("the mask replaced %s, which OpenTofu's text shows and the mask cannot hide there", what)
}

// compare walks the raw plan beside the masked document and records what
// the text must hide beyond what OpenTofu hides itself.
func (t *planText) compare(in *rawPlan, doc *Plan, written *textWritten) error {
	for _, list := range []struct {
		raw, masked []ResourceChange
		written     []textChange
	}{{in.ResourceChanges, doc.ResourceChanges, written.ResourceChanges}, {in.ResourceDrift, doc.ResourceDrift, written.ResourceDrift}} {
		if len(list.raw) != len(list.masked) || len(list.raw) != len(list.written) {
			return errors.New("the document is not the masked plan of this text")
		}
		for i, r := range list.raw {
			d, w := list.masked[i], list.written[i]
			if r.Type != d.Type || r.Name != d.Name || r.Mode != d.Mode {
				return errors.New("the document is not the masked plan of this text")
			}
			t.requoted(r.Address, d.Address)
			t.requoted(r.PreviousAddress, d.PreviousAddress)
			t.requoted(r.ModuleAddress, d.ModuleAddress)
			t.requoted(r.Deposed, d.Deposed)
			if err := t.index(r.Index, d.Index, w.Index); err != nil {
				return err
			}
			if err := t.importing(r.Change.Importing, d.Change.Importing, w.Change.Importing); err != nil {
				return err
			}
			if err := t.change(r.Change, d.Change, ""); err != nil {
				return err
			}
		}
	}
	if len(in.OutputChanges) != len(doc.OutputChanges) {
		return errors.New("the document is not the masked plan of this text")
	}
	for name, r := range in.OutputChanges {
		d, ok := doc.OutputChanges[name]
		if !ok {
			return errors.New("the document is not the masked plan of this text")
		}
		if err := t.change(r, d, name); err != nil {
			return err
		}
	}
	return nil
}

// textWritten is what PlanText reads of the raw plan as OpenTofu wrote
// it, which the decoded plan no longer has.
type textWritten struct {
	ResourceChanges []textChange `json:"resource_changes"`
	ResourceDrift   []textChange `json:"resource_drift"`
}

type textChange struct {
	// Index is the instance key in the bytes of the plan's JSON, which
	// are the bytes OpenTofu prints in the reason of a change.
	Index  json.RawMessage `json:"index"`
	Change struct {
		Importing *struct {
			Identity json.RawMessage `json:"identity"`
		} `json:"importing"`
	} `json:"change"`
}

// index records how the comments of the text write an instance key the
// document changed. The comment that names the resource has the address,
// which compare records. The reason of a change has the key alone, as in
// (because key ["k"] is not in for_each map) and (because index [3] is
// out of range for count), in the bytes of the plan's JSON: OpenTofu
// writes "a&b" there as "a\u0026b".
func (t *planText) index(raw, masked any, written json.RawMessage) error {
	var key string
	switch k := raw.(type) {
	case nil:
		return nil
	case string:
		if m, ok := masked.(string); ok && m == k {
			return nil
		}
		key = k
		t.requoted("["+strconv.Quote(k)+"]", `["`+Sensitive+`"]`)
	case json.Number:
		if m, ok := masked.(json.Number); ok && m == k {
			return nil
		}
		key = k.String()
	default:
		return errors.New("the plan holds an instance key that is not a string or a number")
	}
	now, err := json.Marshal(masked)
	if err != nil || len(written) == 0 {
		return errors.New("the plan holds an instance key the mask cannot write")
	}
	t.requoted("["+string(written)+"]", "["+string(now)+"]")
	t.hid(key, "")
	return nil
}

// importing records how the text writes an import whose id the document
// changed. OpenTofu writes the id as it is, with no escape, so an id of
// several lines is several lines of the text, and no line of them reads
// as a comment. An id that holds such a character fails the pass,
// whether it is a secret or not: its lines could read as anything. So
// does an import by a resource's identity, which OpenTofu prints and the
// document does not hold.
func (t *planText) importing(raw, masked *Importing, written *struct {
	Identity json.RawMessage `json:"identity"`
}) error {
	if written != nil && len(written.Identity) > 0 && string(written.Identity) != "null" {
		return errIdentity
	}
	if raw == nil {
		return nil
	}
	if strings.ContainsFunc(raw.ID, func(r rune) bool { return !unicode.IsGraphic(r) }) {
		return errors.New("the plan imports by an id that holds a control character, which OpenTofu's text writes as it is")
	}
	if masked == nil {
		return errors.New("the document is not the masked plan of this text")
	}
	if raw.ID != masked.ID {
		t.imports[importComment(raw.ID)] = importComment(masked.ID)
		t.hid(raw.ID, masked.ID)
	}
	return nil
}

var errIdentity = errors.New("the plan imports by a resource's identity, which the mask does not read")

// importComment is what OpenTofu 1.13 writes of an import by id.
func importComment(id string) string { return `(imported from "` + id + `")` }

// imported writes each import comment of the text with the document's
// id, on the whole text, before the pass reads its lines. It is an error
// when the text lacks a comment the plan says it has.
func (t *planText) imported(text string) (string, error) {
	for _, raw := range longestFirst(t.imports) {
		if !strings.Contains(text, raw) {
			return "", errUnhidden("an import id")
		}
		text = strings.ReplaceAll(text, raw, t.imports[raw])
	}
	return text, nil
}

func longestFirst(m map[string]string) []string {
	return slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
}

// hid records a value that the sweep hid in the document, raw, beside
// what the sweep left of it, for verify. It records each piece of raw
// that masked no longer has, in each form OpenTofu prints a string.
func (t *planText) hid(raw, masked string) {
	for _, p := range pieces(raw, 0) {
		if p == "" || p == Sensitive || strings.Contains(masked, p) || strings.Contains(masked, inner(json.Marshal(p))) {
			continue
		}
		for _, f := range printed(p) {
			if len(p) >= minSubstring {
				t.long[f] = struct{}{}
			} else {
				t.quoted[f] = true
			}
		}
	}
}

// pieces are the parts of a value that OpenTofu can print on a line of
// their own: the value, each line of a value of several lines, as a
// heredoc and an import comment have them, and each key, string, and
// long number of a value that holds JSON, as jsonencode has them.
func pieces(raw string, depth int) []string {
	out := []string{raw}
	if strings.Contains(raw, "\n") {
		for line := range strings.SplitSeq(raw, "\n") {
			out = append(out, strings.TrimSpace(line))
		}
	}
	var doc any
	if depth < maxDepth && jsonLike(raw) && decode([]byte(raw), &doc) == nil {
		var leaves func(v any)
		leaves = func(v any) {
			switch v := v.(type) {
			case string:
				out = append(out, pieces(v, depth+1)...)
			case json.Number:
				if len(v) >= minNumber {
					out = append(out, v.String())
				}
			case []any:
				for _, x := range v {
					leaves(x)
				}
			case map[string]any:
				for k, x := range v {
					out = append(out, k)
					leaves(x)
				}
			}
		}
		leaves(doc)
	}
	return out
}

// printed are the forms in which a line of OpenTofu's text can hold p: as
// it is, as %q writes it, as JSON writes it, with and without the escapes
// of HTML, as HCL quotes it, which is how OpenTofu writes an instance key
// in an address ("${" as "$${" and "%{" as "%%{"), and as the pass writes
// a character a terminal acts on. A form that holds a line break is in no
// line.
func printed(p string) []string {
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(p)
	quoted := strconv.Quote(p)
	forms := []string{p, quoted[1 : len(quoted)-1], inner(json.Marshal(p)), inner(bytes.TrimSuffix(plain.Bytes(), []byte("\n")), nil), inner(hclwrite.TokensForValue(cty.StringVal(p)).Bytes(), nil), escapeControls(p)}
	slices.Sort(forms)
	forms = slices.Compact(forms)
	return slices.DeleteFunc(forms, func(f string) bool { return f == "" || strings.Contains(f, "\n") })
}

// inner is a JSON string without its quotes.
func inner(b []byte, err error) string {
	if err != nil || len(b) < 2 {
		return ""
	}
	return string(b[1 : len(b)-1])
}

// requoted records that a comment of the text writes raw where the
// document writes masked.
func (t *planText) requoted(raw, masked string) {
	if raw != masked && raw != "" {
		t.replace[raw] = masked
	}
}

func (t *planText) change(r, d Change, key string) error {
	if err := t.walk(r.Before, d.Before, r.BeforeSensitive, key); err != nil {
		return err
	}
	return t.walk(r.After, d.After, r.AfterSensitive, key)
}

// walk compares a raw value with the masked one, where key is the nearest
// attribute or key above it, "" for a resource's own attributes. OpenTofu
// hides what a true mark covers.
func (t *planText) walk(raw, masked, mark any, key string) error {
	if mark == true || raw == nil {
		return nil
	}
	switch r := raw.(type) {
	case map[string]any:
		m, ok := masked.(map[string]any)
		if !ok {
			t.knownUnder(r, mark)
			return t.hideUnder(key, "a value")
		}
		marks, _ := mark.(map[string]any)
		seen := map[string]bool{}
		for k, rv := range r {
			mk := k
			if _, ok := m[k]; !ok {
				// The sweep rewrote the key. OpenTofu writes a map's key
				// quoted and an object's bare, and the line sweep must leave
				// both as the document has the key.
				mk = t.sweep.str(k)
				t.known(k)
				if t.sweep.str(strconv.Quote(k)) != strconv.Quote(mk) || t.sweep.str(" "+k+" ") != " "+mk+" " {
					t.knownUnder(rv, marks[k])
					if err := t.hideUnder(key, "a key or an attribute's name"); err != nil {
						return err
					}
					continue
				}
			}
			mv, ok := m[mk]
			if !ok || seen[mk] {
				t.knownUnder(rv, marks[k])
				if err := t.hideUnder(key, "a key or an attribute's name"); err != nil {
					return err
				}
				continue
			}
			seen[mk] = true
			if err := t.walk(rv, mv, marks[k], k); err != nil {
				return err
			}
		}
	case []any:
		m, ok := masked.([]any)
		if !ok || len(m) != len(r) {
			t.knownUnder(r, mark)
			return t.hideUnder(key, "a value")
		}
		marks, _ := mark.([]any)
		for i, rv := range r {
			if err := t.walk(rv, m[i], at(marks, i), key); err != nil {
				return err
			}
		}
	case string:
		ms, ok := masked.(string)
		if ok && ms == r {
			return nil
		}
		// OpenTofu prints a string of one line quoted, where the line
		// sweep finds what the document's sweep found. It prints one of
		// several lines as a heredoc and one that holds JSON through
		// jsonencode, where a secret no longer reads as it did.
		if ok && !strings.Contains(r, "\n") && !jsonLike(r) && t.sweep.str(strconv.Quote(r)) == strconv.Quote(ms) {
			return nil
		}
		t.known(r)
		return t.hideUnder(key, "a value")
	case json.Number:
		if mn, ok := masked.(json.Number); !ok || mn != r {
			t.known(r.String())
			return t.hideUnder(key, "a value")
		}
	case bool:
		if mb, ok := masked.(bool); !ok || mb != r {
			return t.hideUnder(key, "a value")
		}
	default:
		return errors.New("the plan holds a value that is not JSON")
	}
	return nil
}

// known records, for verify, a value that the document hides and the
// line sweep does not, when the sweep is what hid it: the value holds a
// secret the mask knows. A value the document hides by another rule is
// no secret to the mask, and may show where the document shows it.
func (t *planText) known(raw string) {
	if left := t.sweep.str(raw); left != raw {
		t.hid(raw, left)
	}
}

// knownUnder records, as known does, every key, string, and number of a
// value the pass hides whole without comparing its parts: the value
// under a key the sweep rewrote, and one whose shape the document
// changed. OpenTofu prints nothing of what a true mark covers.
func (t *planText) knownUnder(raw, mark any) {
	if mark == true {
		return
	}
	switch r := raw.(type) {
	case map[string]any:
		marks, _ := mark.(map[string]any)
		for k, v := range r {
			t.known(k)
			t.knownUnder(v, marks[k])
		}
	case []any:
		marks, _ := mark.([]any)
		for i, v := range r {
			t.knownUnder(v, at(marks, i))
		}
	case string:
		t.known(r)
	case json.Number:
		t.known(r.String())
	}
}

// jsonLike reports whether OpenTofu may print s through jsonencode: it
// does for a string that starts an object or a list and parses as JSON.
func jsonLike(s string) bool {
	return strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")
}

func (t *planText) hideUnder(key, what string) error {
	if key == "" {
		return errUnhidden(what)
	}
	t.hide[key] = true
	return nil
}

// textSymbols are the action symbols OpenTofu writes before a line.
var textSymbols = []string{"-/+ ", "+/- ", "<= ", "+ ", "- ", "~ ", ". "}

// textLine is what the pass reads of one line of the text.
type textLine struct {
	blank bool
	// indent counts the spaces before the line's first character, and col
	// is where its first word starts, past an action symbol.
	indent, col int
	// trim is the line from its first character on.
	trim string
	// name is the attribute, key, or block the line starts, with named
	// set. head is the line up to its equals sign, or up to where a
	// block's would be, and value what follows "= ", or the block's "{"
	// and what follows it.
	named       bool
	name        string
	head, value string
}

func readTextLine(line string) textLine {
	l := textLine{trim: strings.TrimLeft(line, " ")}
	l.indent = len(line) - len(l.trim)
	l.col = l.indent
	if l.trim == "" {
		l.blank = true
		return l
	}
	body := l.trim
	for _, s := range textSymbols {
		if strings.HasPrefix(body, s) {
			body = body[len(s):]
			l.col += len(s)
			break
		}
	}
	var name, rest string
	if strings.HasPrefix(body, `"`) {
		q, err := strconv.QuotedPrefix(body)
		if err != nil {
			return l
		}
		if name, err = strconv.Unquote(q); err != nil {
			return l
		}
		rest = body[len(q):]
	} else {
		i := strings.IndexByte(body, ' ')
		if i <= 0 || body[0] == '#' {
			return l
		}
		name, rest = body[:i], body[i:]
	}
	end := len(line) - len(rest)
	rest = strings.TrimLeft(rest, " ")
	// A nested block may carry labels before its brace.
	labels := false
	for strings.HasPrefix(rest, `"`) {
		q, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return l
		}
		rest, labels = strings.TrimLeft(rest[len(q):], " "), true
	}
	// head keeps the padding OpenTofu aligns the equals signs with.
	head := line[:end] + " "
	switch {
	case !labels && (rest == "=" || strings.HasPrefix(rest, "= ")):
		l.value = strings.TrimPrefix(strings.TrimPrefix(rest, "="), " ")
		head = line[:len(line)-len(rest)]
	case strings.HasPrefix(rest, "{"):
		l.value = rest
	default:
		return l
	}
	l.named, l.name, l.head = true, name, head
	return l
}

const forcesReplacement = " # forces replacement"

// textNotes are the comments OpenTofu writes at the end of a line that
// starts a value.
var textNotes = []string{forcesReplacement, " # whitespace changes force replacement", " # whitespace changes"}

func withoutNote(s string) string {
	for _, n := range textNotes {
		if rest, ok := strings.CutSuffix(s, n); ok {
			return rest
		}
	}
	return s
}

// opens reports whether a line ends by starting a value of several lines,
// and whether that value is a heredoc. A value of one line ends with a
// quote, a digit, a word, or a closing bracket.
func opens(line string) (open, heredoc bool) {
	s := withoutNote(line)
	if strings.HasSuffix(s, "<<-EOT") {
		return true, true
	}
	return strings.HasSuffix(s, "{") || strings.HasSuffix(s, "[") || strings.HasSuffix(s, "("), false
}

// closes reports whether a line continues the value its attribute
// started: a closing bracket or a heredoc's end, each at the attribute's
// column.
func closes(trim string) bool {
	return strings.HasPrefix(trim, "}") || strings.HasPrefix(trim, "]") || strings.HasPrefix(trim, ")") || strings.HasPrefix(trim, "EOT")
}

// ownHidden matches a value OpenTofu wrote no value in, with the note
// that it forces a replace.
var ownHidden = regexp.MustCompile(`^(?:\(sensitive value\)|\(known after apply\)|\(write-only attribute\)|null)(?: -> (?:\(sensitive value\)|\(known after apply\)|\(write-only attribute\)|null))?(?: # forces replacement)?$`)

// hidden is an attribute the pass is hiding: its line, rewritten, waits
// for the lines of its value to pass.
type hidden struct {
	col    int
	line   string
	open   bool
	forces bool
	blanks int
}

// mask is the pass over the text's lines. It reads each line's shape
// before the sweep, which can replace a line whole, and sweeps what it
// keeps. A heredoc's lines are a string's own text: they name no
// attribute, as a string in the document names none.
func (t *planText) mask(text string) ([]string, error) {
	var out []string
	emit := func(line string) { out = append(out, escapeControls(t.sweep.str(line))) }
	var skip *hidden
	flush := func() error {
		if skip.open {
			return errTextShape
		}
		line := skip.line
		if skip.forces {
			line += forcesReplacement
		}
		emit(line)
		for range skip.blanks {
			out = append(out, "")
		}
		skip = nil
		return nil
	}
	heredoc := -1
	for line := range strings.SplitSeq(text, "\n") {
		l := readTextLine(line)
		if heredoc >= 0 {
			if l.indent != heredoc || !strings.HasPrefix(l.trim, "EOT") {
				if !l.blank && l.indent < heredoc {
					return nil, errTextShape
				}
				if skip == nil {
					t.content[len(out)] = true
					emit(line)
				}
				continue
			}
			heredoc = -1
		}
		open, here := opens(line)
		if skip != nil {
			if l.blank {
				skip.blanks++
				continue
			}
			inside := l.indent > skip.col
			if inside || l.indent == skip.col && closes(l.trim) {
				if !inside {
					skip.open = open
					skip.forces = skip.forces || strings.HasSuffix(line, forcesReplacement)
				}
				if here {
					heredoc = l.col
				}
				skip.blanks = 0
				continue
			}
			if err := flush(); err != nil {
				return nil, err
			}
		}
		if l.comment() {
			// OpenTofu prints an identity that the plan's document does not
			// hold, so nothing says what of it is a secret.
			if strings.Contains(l.trim, "imported using resource identity") {
				return nil, errIdentity
			}
			line = t.requote(line)
		}
		if l.named && t.hide[l.name] && !ownHidden.MatchString(l.value) {
			skip = &hidden{col: l.col, line: l.head + "= " + Sensitive, open: open, forces: strings.HasSuffix(line, forcesReplacement)}
			if here {
				heredoc = l.col
			}
			continue
		}
		if here {
			heredoc = l.col
		}
		emit(line)
	}
	if heredoc >= 0 {
		return nil, errTextShape
	}
	if skip != nil {
		if err := flush(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (l textLine) comment() bool { return strings.HasPrefix(l.trim, "#") }

// requote writes a comment's addresses and import ids as the document
// has them, the longest first, since one address can start another.
func (t *planText) requote(line string) string {
	if len(t.replace) == 0 {
		return line
	}
	for _, raw := range longestFirst(t.replace) {
		line = strings.ReplaceAll(line, raw, t.replace[raw])
	}
	return line
}

// verify checks the pass by another reading of its output, which does
// not trust the first: it reads no shape. No line may hold a value the
// sweep hid in the document, in any form OpenTofu prints one (hid). A
// value of minSubstring bytes or more may be nowhere in a line. A shorter
// one may not stand between quotes: the document's sweep, too, replaces a
// short secret only where it is a whole value, since three bytes are
// part of many words, and OpenTofu quotes every whole string it prints.
//
// OpenTofu writes one whole string without quotes: a key of a map or an
// object that reads as a name, as in zq7 = "v". So a shorter value may
// not start a line either, after spaces and a symbol, before an equals
// sign.
//
// It then checks what the pass rewrote. No line may still quote an
// address or a key the document changed. And a line that starts with the
// name of an attribute the pass was to hide, after nothing but spaces
// and an action symbol, must end as the pass or OpenTofu ends a hidden
// value, whatever follows the name, unless it is a list's element or a
// heredoc's text.
func (t *planText) verify(out []string) error {
	var long *scan
	if len(t.long) > 0 {
		sw, err := newSweeper(t.long)
		if err != nil {
			return err
		}
		long = &scan{sweeper: sw}
	}
	var lengths []int
	for f := range t.quoted {
		if !slices.Contains(lengths, len(f)) {
			lengths = append(lengths, len(f))
		}
	}
	names := slices.Collect(maps.Keys(t.hide))
	for i, line := range out {
		if long != nil && long.str(line) != line {
			if long.err != nil {
				return long.err
			}
			return errUnhidden("a value")
		}
		if betweenQuotes(line, t.quoted, lengths) || bareKey(line, t.quoted, lengths) {
			return errUnhidden("a value")
		}
		for raw, masked := range t.replace {
			if strings.Contains(line, raw) && !strings.Contains(masked, raw) {
				return errUnhidden("an address or a key")
			}
		}
		body := strings.TrimLeft(line, " +-~/<=.")
		if strings.HasPrefix(body, "#") || t.content[i] {
			continue
		}
		for _, name := range names {
			for _, form := range []string{name, strconv.Quote(name)} {
				rest, ok := strings.CutPrefix(body, form)
				if !ok || rest == "," || rest != "" && wordByte(rest[0]) && form == name {
					continue
				}
				_, val, _ := strings.Cut(rest, "= ")
				if strings.TrimSuffix(val, forcesReplacement) != Sensitive && !ownHidden.MatchString(val) {
					return errUnhidden("a value")
				}
			}
		}
	}
	return nil
}

// betweenQuotes reports whether line holds one of forms between two
// quotes, where lengths are the lengths of the forms.
func betweenQuotes(line string, forms map[string]bool, lengths []int) bool {
	if len(forms) == 0 {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != '"' {
			continue
		}
		for _, n := range lengths {
			if end := i + 1 + n; end < len(line) && line[end] == '"' && forms[line[i+1:end]] {
				return true
			}
		}
	}
	return false
}

// bareKey reports whether line starts with one of forms as a key without
// quotes: the form, then an equals sign, after nothing but spaces and at
// most one word before it, which is where an action symbol stands,
// whatever the symbol is.
func bareKey(line string, forms map[string]bool, lengths []int) bool {
	if len(forms) == 0 {
		return false
	}
	rest := strings.TrimLeft(line, " ")
	for range 2 {
		for _, n := range lengths {
			if n <= len(rest) && forms[rest[:n]] && strings.HasPrefix(strings.TrimLeft(rest[n:], " "), "=") {
				return true
			}
		}
		_, after, ok := strings.Cut(rest, " ")
		if !ok {
			return false
		}
		rest = strings.TrimLeft(after, " ")
	}
	return false
}

func wordByte(c byte) bool {
	return c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= utf8.RuneSelf
}

// escapeControls writes each character of a line that a terminal or a
// browser would act on, such as an escape or a direction override, as Go
// writes it in a quoted string. OpenTofu prints a heredoc's lines as they
// are.
func escapeControls(line string) string {
	clean := true
	for _, r := range line {
		if !unicode.IsGraphic(r) && r != '\t' {
			clean = false
			break
		}
	}
	if clean {
		return line
	}
	var b strings.Builder
	for _, r := range line {
		if unicode.IsGraphic(r) || r == '\t' {
			b.WriteRune(r)
			continue
		}
		q := strconv.QuoteRuneToGraphic(r)
		b.WriteString(q[1 : len(q)-1])
	}
	return b.String()
}
