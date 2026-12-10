package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func (r *remote) noteHTTP(method, path string, status int, elapsed time.Duration) {
	result := "no response"
	if status != 0 {
		result = strconv.Itoa(status)
	}
	humanOut(r.trace).line(txt(fmt.Sprintf("HTTP %s %s %s (%s)", method, traceRoute(path), result, elapsed.Round(time.Millisecond))))
}

func (r *remote) noteRetry(method, path string, pause time.Duration) {
	if !r.debug {
		return
	}
	delay := ""
	if pause > 0 {
		delay = " in " + pause.Round(time.Millisecond).String()
	}
	humanOut(r.trace).line(txt("Retry " + method + " " + traceRoute(path) + delay))
}

func (r *remote) waitRetry(ctx context.Context, method, path string, try int) bool {
	pause := time.Duration(1<<try) * time.Second
	r.noteRetry(method, path, pause)
	t := time.NewTimer(pause)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// traceRoute omits every query and parameter. Paths can carry arguments
// typed by the user, so only fixed API route segments are safe.
func traceRoute(path string) string {
	path, _, _ = strings.Cut(path, "?")
	for _, prefix := range []string{"/v1/plans/", "/v1/runs/", "/v1/repos/", "/v1/drift/"} {
		rest, ok := strings.CutPrefix(path, prefix)
		if !ok {
			continue
		}
		_, tail, _ := strings.Cut(rest, "/")
		switch tail {
		case "log":
			return prefix + "{id}/" + tail
		default:
			return prefix + "{id}"
		}
	}
	return path
}
