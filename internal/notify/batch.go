package notify

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const chatDebounce = 60 * time.Second

type chatBatchKey struct {
	repo, commit string
	merge        int64
}

func batchKey(ev Event) (chatBatchKey, bool) {
	src := ev.Source
	if ev.Event != EventReadyToApply && ev.Event != EventApprovalNeeded || src == nil || src.Repo == "" {
		return chatBatchKey{}, false
	}
	if src.MergeRequest > 0 {
		return chatBatchKey{repo: src.Repo, merge: src.MergeRequest}, true
	}
	return chatBatchKey{repo: src.Repo, commit: src.Commit}, src.Commit != ""
}

type chatBatch struct {
	until  time.Time
	events map[StackEnv]Event
}

func (b *chatBatch) add(ev Event) int {
	key := StackEnv{Stack: ev.Stack, Env: ev.Env}
	prev, found := b.events[key]
	if found && (ev.ID != "" && ev.ID == prev.ID || ev.At.Before(prev.At)) {
		return 0
	}
	b.events[key] = ev
	b.until = time.Now().Add(chatDebounce)
	if found {
		return 0
	}
	return 1
}

func compareStackEnv(a, b Event) int {
	return cmp.Or(cmp.Compare(a.Env, b.Env), cmp.Compare(a.Stack, b.Stack))
}

func (d *Dispatcher) deliverBatch(w *worker, b *chatBatch) {
	events := slices.SortedFunc(maps.Values(b.events), compareStackEnv)
	d.deliver(w, events[0], events[1:]...)
}

func batchAttachment(a *slackAttachment, channel Target, events []Event) string {
	stacks, envs := map[string]bool{}, map[string]bool{}
	var approvals int
	var mergers, handles []string
	src := events[0].Source
	for _, ev := range events {
		stacks[ev.Stack], envs[ev.Env] = true, true
		if src.MergeRequestTitle == "" && ev.Source.MergeRequestTitle != "" {
			src = ev.Source
		}
		if ev.Event == EventApprovalNeeded {
			approvals++
		} else if ev.MergedBy != nil {
			if handle := channel.Mentions[ev.MergedBy.Person]; ChatMention(handle) != "" {
				handles = append(handles, handle)
			} else if name := code(oneLine(ev.MergedBy.Display)); name != "" && !slices.Contains(mergers, name) {
				mergers = append(mergers, name)
			}
		}
	}
	count := plural(len(stacks), "stack")
	a.Color = colorGreen
	switch approvals {
	case 0:
		a.Title = count + " ready to apply"
	case len(events):
		a.Color, a.Title = colorAmber, count+" waiting for approval"
	default:
		a.Color, a.Title = colorAmber, count+" planned"
	}
	if approvals > 0 {
		handles = append(handles, channel.ApprovalMentions...)
	}
	if len(envs) == 1 {
		a.Title += " in " + escapeSlack(oneLine(events[0].Env))
	} else {
		a.Title += fmt.Sprintf(" across %d environments", len(envs))
	}
	f := fieldList{}
	if src.MergeRequest > 0 {
		prefix := "!"
		if src.Forge == "github" {
			prefix = "#"
		}
		name := strings.TrimSpace(prefix + strconv.FormatInt(src.MergeRequest, 10) + " " + oneLine(src.MergeRequestTitle))
		a.Title = escapeSlack(name) + ": " + a.Title
		a.TitleLink = linkURL(src.MergeRequestURL)
	} else {
		a.TitleLink = ""
		sourceFields(&f, src)
	}
	f.add("Merged by", strings.Join(mergers, ", "))
	a.Fields, a.Fallback = f.fields, a.Title

	var rows strings.Builder
	for i, ev := range events {
		label := ev.Stack
		if len(envs) > 1 {
			label = target(ev.Stack, ev.Env)
		}
		label = code(oneLine(label))
		if u := linkURL(ev.URL); u != "" {
			label = "<" + u + "|" + label + ">"
		}
		var summary string
		switch {
		case ev.Resources != nil:
			headline := strings.TrimSuffix(ev.Resources.Headline(false), ".")
			summary = strings.ToLower(headline[:1]) + headline[1:]
		case ev.Counts != nil:
			summary = changes(ev.Counts.Changes)
		}
		row := "• " + label
		if summary != "" {
			row += ": " + escapeSlack(summary)
		}
		if ev.ApplyBlocked != "" {
			row += " · " + escapeSlack(oneLine(ev.ApplyBlocked))
		} else if ev.Event == EventApprovalNeeded && ev.Counts != nil {
			row += " · needs " + plural(ev.Counts.Need, "approval")
		} else if ev.Event == EventReadyToApply && approvals > 0 {
			row += " · ready to apply"
		}
		// Leave room for attachment fields and JSON escaping.
		if rows.Len()+len(row) > MaxBodyBytes/2 {
			fmt.Fprintf(&rows, "and %d more\n", len(events)-i)
			break
		}
		rows.WriteString(row + "\n")
	}
	a.Text = strings.TrimSuffix(rows.String(), "\n")
	return chatMentions(handles)
}
