package ui

import (
	"regexp"
	"strings"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

type runProgress struct{ Done, Failed, NotStarted int }

type runFailure struct {
	Progress                *runProgress
	Cause, Action, Resource string
	Summary                 string
}

func failedRun(plan *mask.Plan, doc *server.TofuApply, events []tofuRunResource) runFailure {
	failure := runFailure{}
	if doc == nil {
		return failure
	}
	failure = explainRunFailure(doc.Diagnostics)
	if plan == nil || doc.Events == nil {
		return failure
	}
	for _, d := range doc.Diagnostics {
		if d.Class == "internal" && strings.HasPrefix(d.Message, "the mask could not read the saved plan") {
			return failure
		}
	}

	// A replacement has two apply actions but is one resource. Count it
	// as done only when both actions finished.
	want := map[string]map[string]bool{}
	for _, c := range plan.ResourceChanges {
		for _, action := range c.Change.Actions {
			switch action {
			case "create", "update", "delete", "read":
				if want[c.Address] == nil {
					want[c.Address] = map[string]bool{}
				}
				want[c.Address][action] = true
			}
		}
	}
	started, failed := map[string]bool{}, map[string]bool{}
	for _, outcome := range events {
		started[outcome.Addr] = true
		if outcome.Outcome == "complete" {
			delete(want[outcome.Addr], outcome.Action)
		} else {
			failed[outcome.Addr] = true
		}
	}
	progress := &runProgress{}
	for address := range started {
		if failed[address] || len(want[address]) > 0 {
			progress.Failed++
		} else {
			progress.Done++
		}
	}
	for address := range want {
		if !started[address] {
			progress.NotStarted++
		}
	}
	failure.Progress = progress
	return failure
}

var (
	iamAction   = regexp.MustCompile("(?i)\\b(?:perform(?: action)?|action|permission)\\s*[:=]?\\s*[\"'`]?([a-z0-9-]+:[a-z][a-z0-9*]+)")
	iamResource = regexp.MustCompile("(?i)\\b(?:on(?: resource)?|resource)\\s*[:=]?\\s*[\"'`]?(arn:[^\\s\"'`,;)]+|\\*)")
)

func explainRunFailure(diags []server.Diagnostic) runFailure {
	var fallback string
	for _, d := range diags {
		if d.Severity != "error" {
			continue
		}
		msg := strings.ToLower(d.Message)
		action := iamAction.FindStringSubmatch(d.Message)
		switch {
		case strings.Contains(msg, "accessdenied"), strings.Contains(msg, "access denied"), strings.Contains(msg, "unauthorizedoperation"), strings.Contains(msg, "not authorized to perform"), strings.Contains(msg, "iam permission"):
			failure := runFailure{Cause: "The apply was denied an IAM permission"}
			if len(action) > 1 {
				failure.Action = action[1]
			}
			if resource := iamResource.FindStringSubmatch(d.Message); len(resource) > 1 {
				failure.Resource = strings.TrimRight(resource[1], ".")
			}
			return failure
		case strings.Contains(msg, "already exists"), strings.Contains(msg, "alreadyexists"), strings.Contains(msg, ".duplicate"), strings.Contains(msg, "duplicate resource"):
			return runFailure{Cause: "The resource already exists"}
		case strings.Contains(msg, "dependency"), strings.Contains(msg, "dependent"), strings.Contains(msg, "depends on"), strings.Contains(msg, "in use"):
			return runFailure{Cause: "A dependency blocked the change"}
		case d.Class == "state", d.Class == "saved-plan":
			return runFailure{Cause: "OpenTofu could not use the saved plan", Summary: d.Message}
		case d.Class == "denied" || d.Class == "auth":
			return runFailure{Cause: "Writ could not get permission to start the apply", Summary: d.Message}
		case !strings.HasPrefix(msg, "tofu apply exited") && fallback == "":
			fallback = d.Message
		}
	}
	return runFailure{Summary: fallback}
}
