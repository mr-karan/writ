package notify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A Slack message is one attachment, which Slack and Mattermost both
// render: a colored bar, a title linked to the control UI, a sentence or
// two of context, short fields, and a footer. The attachment's fallback
// supplies the notification text.
//
// Every name and count that goes into
// the text, the fields, or the fallback is made one line and escaped, and a
// name a person chose goes in a code span, where neither Slack nor
// Mattermost makes a link or a mention.

// Attachment colors by how urgent the event is.
const (
	colorRed   = "#d1242f"
	colorAmber = "#d4a72c"
	colorGreen = "#1a7f37"
	colorGrey  = "#8c959f"
)

type slackMessage struct {
	Text        string            `json:"text,omitempty"`
	Attachments []slackAttachment `json:"attachments"`
}

type slackAttachment struct {
	Fallback  string       `json:"fallback"`
	Color     string       `json:"color"`
	Title     string       `json:"title"`
	TitleLink string       `json:"title_link,omitempty"`
	Text      string       `json:"text,omitempty"`
	Fields    []slackField `json:"fields,omitempty"`
	Footer    string       `json:"footer,omitempty"`
	Ts        int64        `json:"ts,omitempty"`
	MrkdwnIn  []string     `json:"mrkdwn_in"`
}

type slackField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

// FormatSlack encodes ev as a Slack incoming webhook JSON payload of one
// message attachment, escaping Slack mrkdwn control characters in every
// untrusted text field.
func FormatSlack(ev Event) ([]byte, error) { return formatSlack(ev, Target{}) }

func formatSlack(ev Event, channel Target, others ...Event) ([]byte, error) {
	ev.Stack, ev.Env, ev.Summary, ev.StartedBy.Display = oneLine(ev.Stack), oneLine(ev.Env), oneLine(ev.Summary), oneLine(ev.StartedBy.Display)
	var c Counts
	if ev.Counts != nil {
		c = *ev.Counts
	}
	var msg slackMessage
	a := slackAttachment{TitleLink: linkURL(ev.URL), MrkdwnIn: []string{"text", "fields"}}
	if !ev.At.IsZero() {
		a.Ts = ev.At.Unix()
	}
	a.Footer = "Writ"
	if host := serverHost(ev.Server); host != "" {
		a.Footer += " · " + escapeSlack(host)
	}
	f := fieldList{}
	stackFields := func() {
		f.add("Stack", code(ev.Stack))
		f.add("Env", code(ev.Env))
	}
	startedBy := func() { f.add("Started by", code(ev.StartedBy.Display)) }
	mergedBy := func() {
		if ev.MergedBy != nil {
			who := ChatMention(channel.Mentions[ev.MergedBy.Person])
			if who == "" {
				who = code(oneLine(ev.MergedBy.Display))
			}
			f.add("Merged by", who)
		}
	}

	switch ev.Event {
	case EventOutsideWrite:
		a.Color, a.Title = colorRed, "State written outside Writ"
		a.Text = fmt.Sprintf("Serial %d was written outside Writ. Plans for this stack can't be applied until someone adopts the state:\n%s",
			c.Serial, code(fmt.Sprintf(`writ state adopt %s --env %s --serial %d --reason "..."`, ev.Stack, ev.Env, c.Serial)))
		stackFields()
	case EventDrift:
		switch ev.Status {
		case DriftClean:
			a.Color, a.Title = colorGreen, "Drift cleared"
			a.Text = "The state matches the code again."
		case DriftUnapplied:
			a.Color, a.Title = colorGreen, "Drift cleared"
			a.Text = "No change outside OpenTofu remains. Merged code not applied yet: apply the default branch's plan, which makes " + changes(c.Code) + "."
		case DriftFailed:
			a.Color, a.Title = colorRed, "Drift check failed"
			a.Text = failedText(ev)
		default:
			a.Color, a.Title = colorAmber, "Drift found"
			var s []string
			if c.Outside > 0 {
				s = append(s, driftText(changesWere(c.Outside)+" made outside OpenTofu", ev.Drift, "outside", c.Outside))
			}
			if c.Code > 0 && !ev.CodeDriftCovered {
				s = append(s, driftText("Merged code not applied yet: apply the default branch's plan, which makes "+changes(c.Code), ev.Drift, "code", c.Code))
			}
			a.Text = strings.Join(s, "\n")
		}
		stackFields()
	case EventReadyToApply:
		a.Color, a.Title = colorGreen, "Plan ready to apply"
		a.Text = planText(ev.Resources, false, "")
		stackFields()
		f.add("Plan", code(shortID(ev.Plan)))
		if ev.Resources == nil {
			f.add("Changes", strconv.Itoa(c.Changes))
		}
		mergedBy()
		sourceFields(&f, ev.Source)
	case EventApplied:
		a.Color, a.Title = colorGreen, "Apply succeeded"
		a.Text = planText(ev.Resources, true, "")
		stackFields()
		startedBy()
		f.add("Plan", code(shortID(ev.Plan)))
		f.add("Run", code(shortID(ev.Run)))
		if ev.Counts != nil && ev.Resources == nil {
			v := fmt.Sprintf("+%d ~%d -%d", c.Added, c.Changed, c.Destroyed)
			if c.Imported > 0 {
				v += fmt.Sprintf(", %d imported", c.Imported)
			}
			f.add("Changes", v)
		}
		sourceFields(&f, ev.Source)
	case EventApplyFailed:
		a.Color, a.Title = colorRed, "Apply failed"
		a.Text = failedText(ev)
		stackFields()
		startedBy()
		mergedBy()
		f.add("Plan", code(shortID(ev.Plan)))
		f.add("Run", failureLink(ev.URL, ev.Run))
	case EventPlanFailed:
		a.Color, a.Title = colorRed, "Plan failed"
		if ev.Status == "refused" {
			a.Title = "Plan refused"
		}
		a.Text = failedText(ev)
		stackFields()
		startedBy()
		mergedBy()
		f.add("Plan", failureLink(ev.URL, ev.Plan))
	case EventTest:
		a.Color, a.Title = colorGrey, "Test message"
		a.Text = escapeSlack(capitalize(ev.Summary))
	default:
		a.Color, a.Title = colorGrey, "Writ notification"
		a.Text = escapeSlack(capitalize(ev.Summary))
		stackFields()
	}
	if ev.Override != "" {
		f.add("Override reason", code(oneLine(ev.Override)))
	}
	a.Fields = f.fields
	a.Fallback = a.Title
	if t := target(ev.Stack, ev.Env); t != "" {
		a.Fallback += ": " + escapeSlack(t)
	}
	if len(others) > 0 {
		msg.Text = batchAttachment(&a, channel, append([]Event{ev}, others...))
	}
	// Text is escaped before encoding. Leave links and mentions in mrkdwn.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	msg.Attachments = []slackAttachment{a}
	if err := enc.Encode(msg); err != nil {
		return nil, err
	}
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if len(b) > MaxBodyBytes {
		return nil, fmt.Errorf("slack notification body exceeds %d bytes", MaxBodyBytes)
	}
	return b, nil
}

// planText is a plan's headline, then line, then the changes it lists,
// each on a line of its own. Every line but the headline and line is one
// action word of Writ's and an address in a code span, so no name starts
// a line of its own text.
func planText(r *Resources, past bool, line string) string {
	var lines []string
	if r != nil {
		lines = append(lines, escapeSlack(r.Headline(past)))
	}
	if line != "" {
		lines = append(lines, line)
	}
	if r != nil && (r.Import == 0 || r.Create+r.Update+r.Replace+r.Delete+r.Forget > 0) {
		for _, c := range r.Changes {
			action := c.Action
			if !slices.Contains(actions, action) {
				action = code(oneLine(action))
			}
			lines = append(lines, "• "+action+" "+code(oneLine(c.Address)))
		}
		if r.More > 0 {
			lines = append(lines, fmt.Sprintf("and %d more.", r.More))
		}
	}
	return strings.Join(lines, "\n")
}

// driftText is sentence, then a line for each change of ds of kind,
// each its action word, its address in a code span, and the attributes
// it changes, then how many of the n changes of kind it leaves out.
// Without a change of kind to list, it is the sentence alone.
func driftText(sentence string, ds []DriftChange, kind string, n int) string {
	var lines []string
	for _, d := range ds {
		if d.Kind != kind {
			continue
		}
		line := "• " + driftAction(d) + " " + code(oneLine(d.Address))
		if attrs := driftAttributes(d.Attributes); attrs != "" {
			line += ": " + attrs
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return sentence + "."
	}
	if n > len(lines) {
		lines = append(lines, fmt.Sprintf("and %d more.", n-len(lines)))
	}
	return sentence + ":\n" + strings.Join(lines, "\n")
}

// driftAction is the word for what d does. A change made outside
// OpenTofu is described by what happened to the object, a change of code
// by what an apply does.
func driftAction(d DriftChange) string {
	if d.Kind == "outside" {
		switch d.Action {
		case "update":
			return "changed"
		case "delete":
			return "deleted"
		}
	}
	if slices.Contains(actions, d.Action) {
		return d.Action
	}
	return code(oneLine(d.Action))
}

// maxDriftAttributes is how many attribute names a drift change lists.
const maxDriftAttributes = 4

// driftAttributes is up to maxDriftAttributes attribute names, each in a
// code span, and how many it leaves out.
func driftAttributes(names []string) string {
	var out []string
	for i, n := range names {
		if i == maxDriftAttributes {
			out = append(out, fmt.Sprintf("and %d more", len(names)-i))
			break
		}
		out = append(out, code(oneLine(n)))
	}
	return strings.Join(out, ", ")
}

// actions are the action words of a ResourceChange.
var actions = []string{"create", "update", "replace", "delete", "forget", "import"}

// sourceFields adds the repository and commit a plan was made from, and
// the merge request or pull request it was made for.
func sourceFields(f *fieldList, src *Source) {
	if src == nil {
		return
	}
	var where []string
	if src.Repo != "" {
		where = append(where, code(oneLine(src.Repo)))
	}
	if src.Commit != "" {
		where = append(where, code(oneLine(shortID(src.Commit))))
	}
	f.add("Commit", strings.Join(where, " at "))
	if src.MergeRequest <= 0 {
		return
	}
	title, name := "Merge request", "!"+strconv.FormatInt(src.MergeRequest, 10)
	if src.Forge == "github" {
		title, name = "Pull request", "#"+strconv.FormatInt(src.MergeRequest, 10)
	}
	if u := linkURL(src.MergeRequestURL); u != "" {
		name = "<" + u + "|" + name + ">"
	}
	if src.MergeRequestTitle != "" {
		name += " " + code(oneLine(src.MergeRequestTitle))
	}
	f.add(title, name)
}

var (
	slackHandle      = regexp.MustCompile(`^[UW][A-Z0-9]{2,31}$`)
	mattermostHandle = regexp.MustCompile(`^@[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
)

// ChatMention is the syntax for a configured Slack user ID or Mattermost
// username. Broadcast mentions and markup are refused.
func ChatMention(handle string) string {
	if slackHandle.MatchString(handle) {
		return "<@" + handle + ">"
	}
	if mattermostHandle.MatchString(handle) {
		switch strings.ToLower(handle) {
		case "@all", "@channel", "@everyone", "@here":
			return ""
		default:
			return handle
		}
	}
	return ""
}

func chatMentions(handles []string) string {
	var mentions []string
	for _, handle := range handles {
		if mention := ChatMention(handle); mention != "" && !slices.Contains(mentions, mention) {
			mentions = append(mentions, mention)
		}
	}
	return strings.Join(mentions, " ")
}

// fieldList collects short fields, leaving out any whose value is empty.
type fieldList struct{ fields []slackField }

func (l *fieldList) add(title, value string) {
	if value != "" {
		l.fields = append(l.fields, slackField{Title: title, Value: value, Short: true})
	}
}

func failedText(ev Event) string {
	text := escapeSlack(oneLine(ev.Reason))
	if ev.Fix != "" {
		fix := escapeSlack(oneLine(ev.Fix))
		if strings.HasPrefix(ev.Fix, "writ ") {
			fix = code(oneLine(ev.Fix))
		}
		text += "\n" + fix
	}
	return text
}

func failureLink(rawURL, id string) string {
	if id == "" {
		return ""
	}
	if u := linkURL(rawURL); u != "" {
		return "<" + escapeSlack(u) + "|" + escapeSlack(shortID(id)) + ">"
	}
	return code(shortID(id))
}

// target is stack@env, or whichever of the two is set.
func target(stack, env string) string {
	switch {
	case stack != "" && env != "":
		return stack + "@" + env
	case stack != "":
		return stack
	default:
		return env
	}
}

// code puts s in an escaped code span, "" when s is empty. A backtick in
// s becomes a quote, so s can't end the span.
func code(s string) string {
	if s == "" {
		return ""
	}
	return "`" + escapeSlack(strings.ReplaceAll(s, "`", "'")) + "`"
}

// shortID is the first 8 characters of an ID, as the control UI shows it.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// linkURL is u when it is an absolute http or https URL with no space or
// control character, and "" otherwise.
func linkURL(u string) string {
	if u == "" || oneLine(u) != u || strings.ContainsAny(u, " <>|") {
		return ""
	}
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" {
		return ""
	}
	return u
}

// serverHost is the host of the server's url, "" when it has none.
func serverHost(server string) string {
	p, err := url.Parse(oneLine(server))
	if err != nil {
		return ""
	}
	return p.Host
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func changes(n int) string { return plural(n, "change") }

func changesWere(n int) string {
	if n == 1 {
		return "1 change was"
	}
	return strconv.Itoa(n) + " changes were"
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escapeSlack(s string) string {
	return slackEscaper.Replace(s)
}
