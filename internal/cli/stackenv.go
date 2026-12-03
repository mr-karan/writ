package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

func (a *App) stackEnvironment(ctx context.Context, r *remote, stack, command string) (string, error) {
	if a.opts.Env != "" {
		r.explain("Env", a.opts.Env, a.envFrom)
		return a.opts.Env, nil
	}
	q := url.Values{"stack": {stack}, "limit": {"200"}}
	raw, err := r.get(ctx, "/v1/drift?"+q.Encode(), remoteTimeout)
	if err != nil {
		return "", fmt.Errorf("look up environments with state for %s: %w", stack, err)
	}
	var doc server.DriftDoc
	if json.Unmarshal(raw, &doc) != nil || doc.Format != server.FormatDrift || !doc.OK {
		return "", fmt.Errorf("writ serve sent a body that is not %s", server.FormatDrift)
	}
	envs := make([]string, 0, len(doc.Stacks))
	for _, row := range doc.Stacks {
		if row.Stack == stack && row.Env != "" {
			envs = append(envs, row.Env)
		}
	}
	switch len(envs) {
	case 0:
		return "", usageHintf("writ "+command+" --env ENV", "no environment has state you can read for %s", stack)
	case 1:
		if !doc.More {
			r.explain("Env", envs[0], "only environment with readable state for "+stack)
			return envs[0], nil
		}
	}
	names := strings.Join(envs, ", ")
	if doc.More {
		names += ", and more"
	}
	return "", usageHintf("writ "+command+" --env ENV", "%s has state in several environments: %s. Choose one with --env", stack, names)
}
