package notify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// A Slack message is one attachment, which Slack and Mattermost both
// render: a colored bar, a title linked to the control UI, a sentence or
// two of context, short fields, and a footer. The top-level text is left
// out, so Mattermost does not print the same line above the attachment;
// both use the attachment's fallback for push and desktop notifications.
//
// The title is Writ's own fixed words. Every name and count that goes into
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
func FormatSlack(ev Event) ([]byte, error) {
	ev.Stack, ev.Env, ev.Summary, ev.StartedBy.Display = oneLine(ev.Stack), oneLine(ev.Env), oneLine(ev.Summary), oneLine(ev.StartedBy.Display)
	ev.ErrorClass = oneLine(ev.ErrorClass)
	var c Counts
	if ev.Counts != nil {
		c = *ev.Counts
	}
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
	page := func(name string) string {
		if a.TitleLink == "" {
			return ""
		}
		return "Details are on the " + name + " page."
	}

	switch ev.Event {
	case EventOutsideWrite:
		a.Color, a.Title = colorRed, "State written outside Writ"
		a.Text = fmt.Sprintf("Serial %d was written outside Writ. Plans for this stack can't be approved until someone adopts the state:\n%s",
			c.Serial, code(fmt.Sprintf(`writ state adopt %s --env %s --serial %d --reason "..."`, ev.Stack, ev.Env, c.Serial)))
		stackFields()
	case EventDrift:
		if ev.Status == "clean" {
			a.Color, a.Title = colorGreen, "Drift cleared"
			a.Text = "The state matches the code again."
		} else {
			a.Color, a.Title = colorAmber, "Drift found"
			var s []string
			if c.Outside > 0 {
				s = append(s, changesWere(c.Outside)+" made outside OpenTofu.")
			}
			if c.Code > 0 {
				s = append(s, "The code would make "+changes(c.Code)+".")
			}
			a.Text = strings.Join(s, " ")
		}
		stackFields()
	case EventApprovalNeeded:
		a.Color, a.Title = colorAmber, "Plan waiting for approval"
		a.Text = fmt.Sprintf("%s made this plan. It needs %s.", code(ev.StartedBy.Display), plural(c.Need, "approval"))
		stackFields()
		f.add("Plan", code(shortID(ev.Plan)))
		f.add("Changes", strconv.Itoa(c.Changes))
		if len(ev.Risks) > 0 {
			f.add("Risks", code(oneLine(strings.Join(ev.Risks, ", "))))
		}
	case EventRejected:
		a.Color, a.Title = colorGrey, "Plan rejected"
		a.Text = code(ev.StartedBy.Display) + " rejected this plan."
		if a.TitleLink != "" {
			a.Text += " The plan page has the reason."
		}
		stackFields()
		f.add("Plan", code(shortID(ev.Plan)))
		f.add("Changes", strconv.Itoa(c.Changes))
	case EventApplied:
		a.Color, a.Title = colorGreen, "Apply succeeded"
		stackFields()
		startedBy()
		f.add("Plan", code(shortID(ev.Plan)))
		f.add("Run", code(shortID(ev.Run)))
		if ev.Counts != nil {
			v := fmt.Sprintf("+%d ~%d -%d", c.Added, c.Changed, c.Destroyed)
			if c.Imported > 0 {
				v += fmt.Sprintf(", %d imported", c.Imported)
			}
			f.add("Changes", v)
		}
	case EventApplyFailed:
		a.Color, a.Title = colorRed, "Apply failed"
		a.Text = failedText("Failed", ev.ErrorClass, page("run"))
		stackFields()
		startedBy()
		f.add("Plan", code(shortID(ev.Plan)))
		f.add("Run", code(shortID(ev.Run)))
	case EventPlanFailed:
		a.Color, a.Title = colorRed, "Plan failed"
		verb := "Failed"
		if ev.Status == "refused" {
			a.Title, verb = "Plan refused", "Refused"
		}
		a.Text = failedText(verb, ev.ErrorClass, page("plan"))
		stackFields()
		startedBy()
		f.add("Plan", code(shortID(ev.Plan)))
	case EventTest:
		a.Color, a.Title = colorGrey, "Test message"
		a.Text = escapeSlack(capitalize(ev.Summary))
	default:
		a.Color, a.Title = colorGrey, "Writ notification"
		a.Text = escapeSlack(capitalize(ev.Summary))
		stackFields()
	}
	a.Fields = f.fields
	a.Fallback = a.Title
	if t := target(ev.Stack, ev.Env); t != "" {
		a.Fallback += ": " + escapeSlack(t)
	}
	// Every < and > of a value is escaped already, so the encoder need
	// not write \u003c, and & reads as & in a link.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(slackMessage{Attachments: []slackAttachment{a}}); err != nil {
		return nil, err
	}
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if len(b) > MaxBodyBytes {
		return nil, fmt.Errorf("slack notification body exceeds %d bytes", MaxBodyBytes)
	}
	return b, nil
}

// fieldList collects short fields, leaving out any whose value is empty.
type fieldList struct{ fields []slackField }

func (l *fieldList) add(title, value string) {
	if value != "" {
		l.fields = append(l.fields, slackField{Title: title, Value: value, Short: true})
	}
}

// failedText is a failure's context: its error class, and where its
// details are.
func failedText(verb, class, page string) string {
	var s []string
	if class != "" {
		s = append(s, verb+" with a "+code(class)+" error.")
	}
	if page != "" {
		s = append(s, page)
	}
	return strings.Join(s, " ")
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
