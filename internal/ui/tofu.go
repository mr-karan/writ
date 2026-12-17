package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// tofuView is the masked document of an OpenTofu plan as the plan page
// shows it: the counts of OpenTofu's summary, the resource changes that
// change something, grouped by module, the drift, and the outputs that
// change. Every value comes from the masked document, so a value under a
// sensitive mark is the mask's (sensitive).
type tofuView struct {
	Version                                       string
	Add, Change, Destroy, Replace, Forget, Import int
	// Total counts the resource changes that change something.
	Total int
	// addresses are those of every such change, in the order the page
	// numbers them.
	addresses []string
	// Modules are the changes of the page shown, by module.
	Modules []tofuModule
	// Unchanged counts the resources the plan leaves as they are.
	Unchanged        int
	Drift            []tofuChangeView
	Outputs          []tofuOutputView
	UnchangedOutputs int
	// OutputText are the changes to outputs as OpenTofu prints them, nil
	// for a plan that keeps no text of OpenTofu's.
	OutputText []server.DiffLine
}

// ownText gives each change the page lists the block OpenTofu printed
// for it, and the outputs the lines OpenTofu printed for them, from
// text, OpenTofu's own text of the plan as writ serve masked it. A change
// whose block the text does not hold keeps its table of attributes. So
// does one that several blocks could be of: two instances whose keys the
// mask hid have one address, and a block of the other instance would
// show a reader the wrong resource. Plan as text has every block.
func (t *tofuView) ownText(text string) {
	parts := server.SplitText(text)
	block := func(c *tofuChangeView) {
		var found []server.DiffLine
		for _, b := range parts.Blocks {
			if b.Drift != c.Drift || !b.Shows(c.Addr, c.Previous, c.Deposed) {
				continue
			}
			if found != nil {
				return
			}
			found = b.Lines
		}
		c.Block = found
	}
	for i := range t.Modules {
		for j := range t.Modules[i].Changes {
			block(&t.Modules[i].Changes[j])
		}
	}
	for i := range t.Drift {
		block(&t.Drift[i])
	}
	t.OutputText = parts.Outputs
}

// changeLinks maps the address of each change of v's plan to its place on
// the plan's page: an anchor when this page lists the change, else the
// page of the unfiltered list that does.
func (v *planView) changeLinks() map[string]string {
	links := map[string]string{}
	if v.Tofu == nil {
		return links
	}
	for i, addr := range v.Tofu.addresses {
		if _, ok := links[addr]; !ok {
			links[addr] = link("/ui/plans/"+planName(v.Plan), "page", strconv.Itoa(i/changesPerPage+1)) + "#change-" + strconv.Itoa(i+1)
		}
	}
	for _, m := range v.Tofu.Modules {
		for _, c := range m.Changes {
			links[c.Addr] = "#" + c.Anchor
		}
	}
	return links
}

type tofuModule struct {
	// Module is the module's address, "" for the root module.
	Module  string
	Changes []tofuChangeView
}

type tofuChangeView struct {
	Anchor, Module, Addr, Kind, Sign string
	// ActionLine words the order of a replace's two actions, "delete,
	// then create" or "create, then delete", and is "" for any other
	// change.
	ActionLine string
	// Drift is set for a change found outside OpenTofu.
	Drift              bool
	Reason, ReasonText string
	Risk               []string
	Previous, Deposed  string
	// Importing is set for a change that imports an object, ImportID to
	// the id it imports.
	Importing bool
	ImportID  string
	// HasBefore and HasAfter say whether the change has an object before
	// and after it: a create has none before, a delete none after.
	HasBefore, HasAfter bool
	// Secret is set when a value under a sensitive mark changes.
	Secret bool
	// Notes is set when an attribute carries a note: it forces a replace,
	// or a value under a sensitive mark changes. The table of attributes
	// has a column of notes only then.
	Notes bool
	// Open is set for a change the page shows unfolded.
	Open bool
	// Block is the change as OpenTofu prints it, nil when the plan keeps
	// no text of OpenTofu's or the text has no block for the change.
	Block []server.DiffLine
	// Attrs are the attributes the change sets to a new value, Same the
	// ones it leaves as they are. Unknown are the attributes of a create
	// whose value is known only after apply, apart so the values it sets
	// come first.
	Attrs, Same, Unknown []tofuAttrView
}

type tofuAttrView struct {
	Name, Before, After string
	// Pretty are the values formatted over lines, when they are long.
	BeforePretty, AfterPretty string
	Forces                    bool
	// SecretChanges is set when a value under a sensitive mark differs
	// between before and after, which both show as (sensitive).
	SecretChanges bool
}

// valueView is one value as a page sets it: on one line, and for a long
// one folded, with Pretty under it when it formats over lines.
type valueView struct {
	V, Pretty string
	// Long is set for a value the page folds to one line until a reader
	// opens it. One with Pretty starts open.
	Long bool
}

// longValue is the length past which a value is folded: about two lines
// of a column of the table of attributes.
const longValue = 96

func newValueView(v, pretty string) valueView {
	if !strings.Contains(pretty, "\n") {
		pretty = ""
	}
	return valueView{V: v, Pretty: pretty, Long: pretty != "" || len(v) > longValue}
}

// unfoldedChanges is the most changes a plan page shows unfolded. A page
// of more lists them folded, one row a change.
const unfoldedChanges = 5

type tofuOutputView struct {
	Name, Kind, Sign, Before, After string
	SecretChanges                   bool
}

// reasonText words OpenTofu's action_reason.
var reasonText = map[string]string{
	"replace_because_tainted":           "the object is tainted",
	"replace_because_cannot_update":     "the provider cannot update it in place",
	"replace_by_request":                "the plan was asked to replace it",
	"replace_by_triggers":               "replace_triggered_by names a change",
	"delete_because_no_resource_config": "the code no longer declares it",
	"delete_because_wrong_repetition":   "it switched between count and for_each",
	"delete_because_count_index":        "its count index is out of range",
	"delete_because_each_key":           "its for_each key is gone",
	"delete_because_no_module":          "its module is gone",
	"delete_because_no_move_target":     "its moved block has no target",
	"read_because_config_unknown":       "its configuration is known only after apply",
	"read_because_dependency_pending":   "it depends on a change not applied yet",
	"read_because_check_nested":         "a check block reads it",
}

// rawDiffBytes bounds the raw diff a plan page shows at the top of its
// changes. Plan as text, further down, has all of it.
const rawDiffBytes = 1 << 20

// rawDiff is the plan as Writ writes it in the form of tofu show, from
// its masked document, nil when it changes nothing, cut at a line past
// rawDiffBytes.
func rawDiff(p *mask.Plan) (lines []server.DiffLine, cut bool) {
	lines = server.TofuDiff(p)
	if len(lines) <= 1 {
		return nil, false
	}
	n := 0
	for i, l := range lines {
		if n += len(l.Text) + 1; n > rawDiffBytes {
			return lines[:i], true
		}
	}
	return lines, false
}

// readTofuPlan reads the masked document of an OpenTofu plan. Numbers stay
// as written, so a large integer prints exactly.
func readTofuPlan(raw json.RawMessage) (*mask.Plan, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var p mask.Plan
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	return &p, nil
}

// newTofuView sorts and words an OpenTofu plan's changes for review. It
// fills v's filters, counts, and page.
// An action list writ serve does not know is an error, as it is when the
// plan is made.
func newTofuView(p *mask.Plan, v *planView) (*tofuView, error) {
	t := &tofuView{Version: p.TerraformVersion}
	type entry struct {
		c    mask.ResourceChange
		kind string
		risk []string
	}
	var all []entry
	for _, c := range p.ResourceChanges {
		kind, risk, err := server.TofuChange(c)
		if err != nil {
			return nil, err
		}
		if kind == "" {
			t.Unchanged++
			continue
		}
		all = append(all, entry{c, kind, risk})
		switch kind {
		case "create":
			t.Add++
		case "update":
			t.Change++
		case "delete":
			t.Destroy++
		case "replace":
			t.Replace++
		case "forget":
			t.Forget++
		}
		if c.Change.Importing != nil {
			t.Import++
		}
		if !slices.Contains(v.Actions, kind) {
			v.Actions = append(v.Actions, kind)
		}
		for _, r := range risk {
			if !slices.Contains(v.Risks, r) {
				v.Risks = append(v.Risks, r)
			}
		}
	}
	t.Total = len(all)
	slices.Sort(v.Actions)
	slices.Sort(v.Risks)
	slices.SortStableFunc(all, func(a, b entry) int {
		if a.c.ModuleAddress != b.c.ModuleAddress {
			return strings.Compare(a.c.ModuleAddress, b.c.ModuleAddress)
		}
		return strings.Compare(a.c.Address, b.c.Address)
	})
	qLower := strings.ToLower(v.Filter.Query)
	var shown []tofuChangeView
	for i, e := range all {
		t.addresses = append(t.addresses, e.c.Address)
		if (v.Filter.Action == "" || e.kind == v.Filter.Action) &&
			(v.Filter.Risk == "" || slices.Contains(e.risk, v.Filter.Risk)) &&
			(qLower == "" || strings.Contains(strings.ToLower(e.c.Address), qLower)) {
			shown = append(shown, tofuChange(e.c, e.kind, e.risk, "change-"+strconv.Itoa(i+1)))
		}
	}
	v.Shown = len(shown)
	v.Pages = max(1, (len(shown)+changesPerPage-1)/changesPerPage)
	v.Page = min(max(v.Page, 1), v.Pages)
	start := (v.Page - 1) * changesPerPage
	listed := shown[start:min(start+changesPerPage, len(shown))]
	for _, c := range listed {
		c.Open = len(listed) <= unfoldedChanges
		if n := len(t.Modules); n == 0 || t.Modules[n-1].Module != c.Module {
			t.Modules = append(t.Modules, tofuModule{Module: c.Module})
		}
		t.Modules[len(t.Modules)-1].Changes = append(t.Modules[len(t.Modules)-1].Changes, c)
	}
	for i, c := range server.OutsideDrift(p) {
		kind, _, err := server.TofuChange(c)
		if err != nil {
			return nil, err
		}
		cv := tofuChange(c, kind, nil, "drift-"+strconv.Itoa(i+1))
		cv.Drift = true
		t.Drift = append(t.Drift, cv)
	}
	for _, name := range slices.Sorted(maps.Keys(p.OutputChanges)) {
		c := p.OutputChanges[name]
		kind := outputKind(c.Actions)
		if kind == "" {
			t.UnchangedOutputs++
			continue
		}
		before, after := valueOf(c.Before), valueOf(c.After)
		switch kind {
		case "create":
			before = ""
		case "delete":
			after = ""
		}
		if c.AfterUnknown == true {
			after = "(known after apply)"
		}
		t.Outputs = append(t.Outputs, tofuOutputView{Name: name, Kind: kind, Sign: sign(kind), Before: before, After: after, SecretChanges: len(c.ChangedSensitivePaths) > 0})
	}
	return t, nil
}

func outputKind(actions []string) string {
	switch strings.Join(actions, ",") {
	case "create":
		return "create"
	case "update":
		return "update"
	case "delete":
		return "delete"
	case "delete,create", "create,delete":
		return "replace"
	}
	return ""
}

// tofuChange words one resource change, of the plan or of its drift.
func tofuChange(c mask.ResourceChange, kind string, risk []string, anchor string) tofuChangeView {
	cv := tofuChangeView{Anchor: anchor, Module: c.ModuleAddress, Addr: c.Address, Kind: kind, Sign: sign(kind),
		Reason: c.ActionReason, ReasonText: reasonText[c.ActionReason], Risk: risk, Previous: c.PreviousAddress, Deposed: c.Deposed}
	if kind == "" {
		cv.Kind = strings.Join(c.Change.Actions, ", ")
	}
	if kind == "replace" && len(c.Change.Actions) == 2 {
		cv.ActionLine = c.Change.Actions[0] + ", then " + c.Change.Actions[1]
	}
	cv.HasBefore, cv.HasAfter = c.Change.Before != nil, c.Change.After != nil
	if c.Change.Importing != nil {
		cv.Importing, cv.ImportID = true, c.Change.Importing.ID
	}
	forces := map[string]bool{}
	for _, p := range c.Change.ReplacePaths {
		if len(p) > 0 {
			forces[fmt.Sprint(p[0])] = true
		}
	}
	secret := map[string]bool{}
	for _, p := range c.Change.ChangedSensitivePaths {
		if len(p) > 0 {
			secret[fmt.Sprint(p[0])] = true
		}
	}
	before, _ := c.Change.Before.(map[string]any)
	after, _ := c.Change.After.(map[string]any)
	unknown, _ := c.Change.AfterUnknown.(map[string]any)
	names := slices.Sorted(maps.Keys(before))
	for name := range after {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}
	for name := range unknown {
		if _, ok := before[name]; !ok {
			if _, ok := after[name]; !ok {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	for _, name := range names {
		b, inBefore := before[name]
		a, inAfter := after[name]
		if b == nil && a == nil && !holdsTrue(unknown[name]) {
			continue
		}
		av := tofuAttrView{Name: name, Forces: forces[name], SecretChanges: secret[name]}
		cv.Secret = cv.Secret || av.SecretChanges
		if !av.Forces && !av.SecretChanges && !holdsTrue(unknown[name]) && cv.addMapAttrs(name, b, a) {
			continue
		}
		if c.Change.Before != nil && inBefore {
			av.Before, av.BeforePretty = valueOf(b), prettyValue(b)
		}
		switch u := unknown[name]; {
		case u == true:
			av.After = "(known after apply)"
		case c.Change.After != nil && inAfter:
			av.After, av.AfterPretty = valueOf(a), prettyValue(a)
			if holdsTrue(u) {
				av.After += " (parts known after apply)"
			}
		}
		changed := holdsTrue(unknown[name]) || av.SecretChanges || c.Change.Before == nil || c.Change.After == nil ||
			inBefore != inAfter || !reflect.DeepEqual(b, a)
		switch {
		case changed && c.Change.Before == nil && av.After == "(known after apply)":
			cv.Unknown = append(cv.Unknown, av)
		case changed:
			cv.Notes = cv.Notes || av.Forces || av.SecretChanges
			cv.Attrs = append(cv.Attrs, av)
		default:
			cv.Same = append(cv.Same, av)
		}
	}
	return cv
}

func (cv *tofuChangeView) addMapAttrs(name string, before, after any) bool {
	b, beforeMap := before.(map[string]any)
	a, afterMap := after.(map[string]any)
	if (!beforeMap && !afterMap) || (!beforeMap && before != nil) || (!afterMap && after != nil) ||
		!scalarMap(b) || !scalarMap(a) {
		return false
	}
	keys := slices.AppendSeq(slices.Collect(maps.Keys(b)), maps.Keys(a))
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		av := tofuAttrView{Name: name + "[" + strconv.Quote(key) + "]"}
		old, had := b[key]
		new, has := a[key]
		if had {
			av.Before, av.BeforePretty = valueOf(old), prettyValue(old)
		}
		if has {
			av.After, av.AfterPretty = valueOf(new), prettyValue(new)
		}
		if had == has && reflect.DeepEqual(old, new) {
			cv.Same = append(cv.Same, av)
		} else {
			cv.Attrs = append(cv.Attrs, av)
		}
	}
	return true
}

func scalarMap(m map[string]any) bool {
	for _, value := range m {
		switch v := value.(type) {
		case nil, bool, json.Number:
		case string:
			if v == mask.Sensitive {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// holdsTrue reports whether a mark tree, such as after_unknown, marks
// anything.
func holdsTrue(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case map[string]any:
		for _, x := range v {
			if holdsTrue(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, holdsTrue)
	}
	return false
}

// valueOf prints a value of the masked document on one line: a string
// quoted, the mask's marker bare, and anything else as compact JSON.
func valueOf(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		if v == mask.Sensitive {
			return v
		}
		return strconv.Quote(v)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "(unreadable)"
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// prettyValue formats a long object or list over lines, or a string that
// holds a JSON object or list, such as a policy. It returns "" for any
// other value.
func prettyValue(v any) string {
	switch x := v.(type) {
	case string:
		raw, _ := json.Marshal(x)
		return prettyJSON(raw)
	case map[string]any, []any:
		one := valueOf(v)
		if len(one) <= 80 {
			return ""
		}
		var b bytes.Buffer
		if json.Indent(&b, []byte(one), "", "  ") != nil {
			return ""
		}
		return b.String()
	}
	return ""
}

// isTofuPlan reports whether a plan's document is the masked document of
// an OpenTofu plan, which has a format_version.
func isTofuPlan(raw json.RawMessage) bool {
	var head struct {
		FormatVersion string `json:"format_version"`
	}
	return json.Unmarshal(raw, &head) == nil && head.FormatVersion != ""
}

// tofuRunData is the page of a run that applied an OpenTofu plan.
type tofuRunData struct {
	Run  *server.RunInfo
	Plan *server.PlanInfo
	// Doc is writ.tofu-apply/v0, nil while the run applies.
	Doc       *server.TofuApply
	DocError  string
	Resources []tofuRunResource
	Took      string
	// TookFor is Took as an ISO 8601 duration, for its time element.
	TookFor string
	Text    string
	Steps   []step
	// Network is what the run asked writ's egress proxy for, nil when it
	// had none.
	Network *networkView
	// Log is the run's log, nil when its read failed.
	Log     *server.RunLog
	Failure *runFailure
}

// tofuRunResource is what the apply did to one resource, from its events.
type tofuRunResource struct {
	Addr, Action, Outcome string
	Elapsed               int
}

// newTofuRun reads a run's document and folds its events by resource and
// action, in the order the apply started them: a replace deletes and
// creates one address.
func newTofuRun(rr server.RemoteRun, plan *server.PlanInfo) tofuRunData {
	d := tofuRunData{Run: rr.Run, Plan: plan, Text: rr.Text, Steps: runSteps(rr.Run)}
	d.Took, d.TookFor = took(rr.Run.StartedAt, rr.Run.EndedAt)
	var err error
	if d.Network, err = readNetwork(rr.Network); err != nil {
		d.DocError = err.Error()
	}
	if len(rr.Document) == 0 || string(rr.Document) == "null" {
		return d
	}
	var doc server.TofuApply
	if err := json.Unmarshal(rr.Document, &doc); err != nil {
		d.DocError = err.Error()
		return d
	}
	d.Doc = &doc
	at := map[[2]string]int{}
	for _, ev := range doc.Events {
		key := [2]string{ev.Address, ev.Action}
		i, ok := at[key]
		if !ok {
			i = len(d.Resources)
			at[key] = i
			d.Resources = append(d.Resources, tofuRunResource{Addr: ev.Address, Action: ev.Action, Outcome: "started, not finished"})
		}
		switch ev.Type {
		case "apply_complete":
			d.Resources[i].Outcome, d.Resources[i].Elapsed = "complete", ev.ElapsedSeconds
		case "apply_errored":
			d.Resources[i].Outcome, d.Resources[i].Elapsed = "errored", ev.ElapsedSeconds
		}
	}
	return d
}
