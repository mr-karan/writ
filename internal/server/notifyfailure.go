package server

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/mr-karan/writ/internal/awsrole"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/runner"
)

var classRE = regexp.MustCompile(`^[a-z][a-z-]{0,23}$`)

func classWords(class string) string {
	if class == "" {
		return ""
	}
	return " (" + class + ")"
}

type failureDiagnostic struct {
	Diagnostic
	Fix struct {
		Message string `json:"message"`
	} `json:"fix"`
}

// documentFailure reads the API diagnostic produced after the run's output
// passed through the mask. The OpenTofu exit status is followed by its masked
// diagnostic summaries. Prefer the first error summary over the exit status.
func documentFailure(doc []byte) failureDiagnostic {
	var body struct {
		Diagnostics []failureDiagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(doc, &body) != nil {
		return failureDiagnostic{}
	}
	var first failureDiagnostic
	for _, d := range body.Diagnostics {
		if d.Severity != "error" || !classRE.MatchString(d.Class) || d.Message == "" {
			continue
		}
		if first.Class != "" {
			first.Message = d.Message
			if d.Fix.Message != "" {
				first.Fix = d.Fix
			}
			return first
		}
		first = d
		if d.Class != string(diag.TofuError) {
			break
		}
	}
	return first
}

// alertErrorText preserves the API reason except where the source can include
// external error text outside the plan or apply's diagnostic mask.
func alertErrorText(message string, err error) string {
	switch {
	case hasError[*awsrole.DeniedError](err):
		if d, _ := errors.AsType[*awsrole.DeniedError](err); d.Code != "" {
			return "STS refused the environment's role: " + d.Code
		}
		return "Writ could not assume the environment's role"
	case hasError[*runner.StartError](err):
		// runFollowed appends the failed startup step's stderr on later lines.
		first, _, _ := strings.Cut(message, "\n")
		return strings.TrimSuffix(first, ":")
	default:
		return message
	}
}

func hasError[T error](err error) bool {
	_, ok := errors.AsType[T](err)
	return ok
}

func alertLine(message string) string {
	line := strings.Join(strings.Fields(message), " ")
	if r := []rune(line); len(r) > 300 {
		return strings.TrimSpace(string(r[:299])) + "…"
	}
	return line
}

const (
	notAtHeadPrefix = "no repository of this control plane holds "
	notAtHeadSuffix = " as an OpenTofu stack at the head of its default branch"
	notAtHeadFix    = "Add the stack back to the default branch."
	planAgainFix    = "Plan the default branch again."
	waitForRunFix   = "Try again when the apply ends."
	waitForLockFix  = "Wait for the lock holder to finish, then retry."
)

func notAtHead(message string) bool {
	return strings.HasPrefix(message, notAtHeadPrefix) && strings.HasSuffix(message, notAtHeadSuffix)
}

func failureAdvice(message, class string) string {
	reason := strings.ToLower(message)
	switch {
	case notAtHead(message):
		return notAtHeadFix
	case strings.Contains(reason, "state lock") || strings.Contains(reason, "state is locked"):
		return waitForLockFix
	case strings.HasPrefix(reason, "another run ") && strings.Contains(reason, " is applying"),
		class == string(diag.State) && strings.HasSuffix(reason, " is busy"):
		return waitForRunFix
	case strings.Contains(reason, "plan again"), strings.Contains(reason, "plan is stale"), strings.Contains(reason, "plan expired"),
		strings.HasPrefix(reason, "plan ") && (strings.Contains(reason, " is stale:") || strings.Contains(reason, " expired at ")):
		return planAgainFix
	case strings.HasPrefix(reason, "sts refused"):
		return "Check the environment role's trust policy and Writ's permission to assume it."
	case strings.HasPrefix(reason, "writ could not assume the environment's role"):
		return "Check that Writ can reach STS, then try again."
	case strings.HasPrefix(reason, "install the providers of "):
		return "Check the provider installation error and try again."
	case strings.HasPrefix(reason, "writ's egress proxy refused"):
		return "Add the required destination to the environment's egress list."
	case class == string(diag.Denied):
		return "Check the grants for this stack and environment."
	case class == string(diag.Policy):
		return "Review the policy results and update the change."
	default:
		return ""
	}
}

func notifyFailure(ev *notify.Event, doc []byte, err error) {
	d := documentFailure(doc)
	ev.ErrorClass = d.Class
	message := alertErrorText(d.Message, err)
	fix := d.Fix.Message
	if ns, ok := errors.AsType[*noSecretSet](err); ok {
		message, _, _ = strings.Cut(message, ", so writ serve")
		backend := control.BackendHTTP
		if ns.onS3 {
			backend = control.BackendS3
		}
		fix, _ = AdoptCommand(message, ev.Stack, ev.Env, backend)
	}
	if fix == "" {
		fix = failureAdvice(message, d.Class)
	}
	ev.Reason, ev.Fix = alertLine(message), strings.TrimSpace(fix)
	if ev.Reason == "" {
		ev.Reason = "Writ recorded no error diagnostic."
	}
}
