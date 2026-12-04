package importer

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/value"
)

// ident turns a Terraform name into an identifier. Terraform names may hold
// dashes, which Writ identifiers may not.
func ident(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || i > 0 && '0' <= c && c <= '9':
			b.WriteByte(c)
		case i == 0 && '0' <= c && c <= '9':
			b.WriteByte('_')
			b.WriteByte(c)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

func reserveName(taken map[string]bool, base string) string {
	name := base
	for i := 2; taken[name]; i++ {
		name = base + "_" + strconv.Itoa(i)
	}
	taken[name] = true
	return name
}

// labeler names objects in code by what a reader knows them by. A name
// never holds an ARN or an account id, which an object's import id often
// does.
type labeler struct {
	// byID finds an object of the run by its provider configuration and
	// import id.
	byID map[string]*bnode
}

func newLabeler(nodes []*bnode) labeler {
	byID := map[string]*bnode{}
	for _, n := range nodes {
		byID[n.via.String()+" "+n.id] = n
	}
	return labeler{byID: byID}
}

func (l labeler) derived(n *bnode) string { return l.derive(n, 0) }

// derive builds the label that n's type's Label rule gives it, in lower
// case: the label of its parent when the run imports the parent, then its
// Name tag or its own Format. It is "" for a type with no rule. depth
// bounds a chain of parents that a provider could make circular.
func (l labeler) derive(n *bnode, depth int) string {
	rule := n.schema.Label
	if rule == nil || depth > 4 {
		return ""
	}
	own := plain(tagOf(n))
	if own == "" {
		t, err := ParseTemplate(rule.Format)
		if err != nil {
			panic(fmt.Sprintf("the Label format of %s: %v", n.schema.Wire, err))
		}
		// An attribute the format reads may be null or secret, and then
		// the object has no label of its own.
		if own, err = t.expand(n.state, arnName); err != nil {
			return ""
		}
	}
	if id := n.state.Get(rule.Parent); rule.Parent != "" && id.Kind() == value.String && !id.IsSecret() {
		if p := l.byID[n.via.String()+" "+id.AsString()]; p != nil {
			if pl := cmp.Or(plain(nameOf(p)), l.derive(p, depth+1), plain(tagOf(p))); pl != "" {
				own = pl + "_" + own
			}
		}
	}
	return plain(strings.ToLower(own))
}

// arnName is the name an ARN ends with, s itself when s is not an ARN, so
// a label can name a policy or a target group without its account id:
// arn:aws:iam::123456789012:policy/team/Deploy is Deploy, and a target
// group's arn:...:targetgroup/web/0123456789abcdef is web. The hex id that
// ends some ARNs is skipped for the name before it.
func arnName(s string) string {
	if !strings.HasPrefix(s, "arn:") {
		return s
	}
	parts := strings.SplitN(s, ":", 6)
	if len(parts) < 6 {
		return s
	}
	segs := strings.FieldsFunc(parts[5], func(r rune) bool { return r == '/' || r == ':' })
	if len(segs) == 1 {
		return segs[0]
	}
	for i := len(segs) - 1; i > 0; i-- {
		if !hexID.MatchString(segs[i]) {
			return segs[i]
		}
	}
	return s
}

var hexID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// plain is label, or "" when it holds an ARN or a run of exactly twelve
// digits, as an AWS account id is. An import id often holds both, and
// code that a user commits should not name the account. The last group of
// a UUID may be twelve digits too, and is no account id, but only in a
// whole UUID: a UUID-shaped part that a letter or digit touches may be an
// account id with hex around it.
func plain(label string) string {
	if strings.Contains(strings.ToLower(label), "arn:") || accountID.MatchString(withoutUUIDs(label)) {
		return ""
	}
	return label
}

var accountID = regexp.MustCompile(`(^|[^0-9])[0-9]{12}([^0-9]|$)`)

// uuidShape is the form of a UUID: x is a hex digit.
const uuidShape = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"

// withoutUUIDs replaces each whole UUID in s with "-".
func withoutUUIDs(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if isUUIDAt(s, i) {
			b.WriteByte('-')
			i += len(uuidShape)
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// isUUIDAt reports whether a whole UUID starts at s[i]: one with no
// letter or digit right before or after it. Any byte of a non-ASCII
// character counts as a letter.
func isUUIDAt(s string, i int) bool {
	end := i + len(uuidShape)
	if end > len(s) || i > 0 && isWordByte(s[i-1]) || end < len(s) && isWordByte(s[end]) {
		return false
	}
	for j := range len(uuidShape) {
		c := s[i+j]
		if uuidShape[j] == '-' {
			if c != '-' {
				return false
			}
		} else if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

func isWordByte(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c >= 0x80
}

// keyMembers gives each object a key and sorts them by it: their name,
// else the label their type derives, else their Name tag, when every
// member has a different one, else their import id, else their position.
// No key holds an ARN or an account id. It returns "name" when the keys
// are the name attribute, which the body then writes as the key variable.
func (l labeler) keyMembers(ns []*bnode) string {
	keyAttr := ""
	ids := !slices.ContainsFunc(ns, func(n *bnode) bool { return n.idSecret || plain(n.id) == "" })
	name := func(n *bnode) string { return plain(nameOf(n)) }
	tag := func(n *bnode) string { return plain(tagOf(n)) }
	many := len(ns) > 1
	switch {
	case many && uniqueLabels(ns, name):
		keyAttr = "name"
		for _, n := range ns {
			n.key = nameOf(n)
		}
	case many && uniqueLabels(ns, l.derived):
		for _, n := range ns {
			n.key = l.derived(n)
		}
	case many && uniqueLabels(ns, tag):
		for _, n := range ns {
			n.key = tagOf(n)
		}
	case ids:
		for _, n := range ns {
			n.key = n.id
		}
	default:
		// The hash orders the objects without revealing their ids.
		slices.SortFunc(ns, func(x, y *bnode) int {
			hx, hy := sha256.Sum256([]byte(x.id)), sha256.Sum256([]byte(y.id))
			return strings.Compare(string(hx[:]), string(hy[:]))
		})
		for i, n := range ns {
			n.key = strconv.Itoa(i + 1)
		}
	}
	slices.SortFunc(ns, func(x, y *bnode) int { return compareKeys(x.key, y.key) })
	return keyAttr
}

// nameOf is the object's name attribute, and tagOf its Name tag, or "" when
// it has none that is a plain string.
func nameOf(n *bnode) string { return label(n.config.Get("name")) }

func tagOf(n *bnode) string {
	tags := n.config.Get("tags")
	if tags.Kind() != value.Object || tags.IsSecret() {
		return ""
	}
	return label(tags.Get("Name"))
}

func label(v value.Value) string {
	if v.Kind() != value.String || v.IsSecret() {
		return ""
	}
	return v.AsString()
}

func uniqueLabels(ns []*bnode, of func(*bnode) string) bool {
	seen := map[string]bool{}
	for _, n := range ns {
		l := of(n)
		if l == "" || seen[l] {
			return false
		}
		seen[l] = true
	}
	return true
}

// compareKeys is a total order on keys, so the code never depends on the
// order the objects were read: numbers before other keys, numbers by value
// so "10" follows "9" and then by text so "01" precedes "1", other keys by
// text.
func compareKeys(a, b string) int {
	ai, aerr := strconv.Atoi(a)
	bi, berr := strconv.Atoi(b)
	switch {
	case aerr == nil && berr == nil:
		return cmp.Or(cmp.Compare(ai, bi), strings.Compare(a, b))
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	}
	return strings.Compare(a, b)
}

// letBase is the name of a let: the wire type, and the label made into an
// identifier, cut at 64 bytes.
func letBase(wire, label string) string {
	base := wire
	if label != "" {
		base += "_" + strings.ToLower(label)
	}
	var b strings.Builder
	under := false
	for i := 0; i < len(base); i++ {
		c := base[i]
		ok := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
		switch {
		case ok:
			b.WriteByte(c)
			under = false
		case !under:
			b.WriteByte('_')
			under = true
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if len(out) > 64 {
		out = strings.TrimRight(out[:64], "_")
		// Cutting a long label can leave a run of exactly twelve digits
		// that the whole label did not have, so the cut name is checked
		// again. Its UUIDs are spelled with "_" by now, so a cut name
		// with twelve digits anywhere falls back to the type's name.
		if label != "" && accountID.MatchString(out) {
			return letBase(wire, "")
		}
	}
	return ident(out)
}
