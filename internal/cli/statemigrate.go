package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"time"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/server"
)

// StateMigrateOptions are the flags of `writ state migrate STACK`.
type StateMigrateOptions struct {
	JSON   bool
	Stack  string
	Reason string
}

// StateMigrate is `writ state migrate`: writ serve moves the newest state
// of a stack@env on S3 to the http backend it keeps.
func (a *App) StateMigrate(ctx context.Context, o StateMigrateOptions) (err error) {
	defer escapeError(&err, o.JSON)
	switch {
	case o.Reason == "":
		return usagef("state migrate needs --reason, such as the ticket")
	case a.opts.Env == "":
		return usagef("state migrate needs --env: writ serve keeps state for each environment")
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(server.StateMigrateRequest{Format: server.FormatStateMigrateRequest, Env: a.opts.Env, Stack: o.Stack, Reason: o.Reason})
	if err != nil {
		return err
	}
	status, resp, err := r.call(ctx, http.MethodPost, "/v1/state/migrate", body, adoptTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return a.remoteFailed(o.JSON, resp)
	}
	var doc server.StateMigrateDoc
	if err := json.Unmarshal(resp, &doc); err != nil || doc.Format != server.FormatStateMigrate {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatStateMigrate)
	}
	if o.JSON {
		_, err := a.opts.Stdout.Write(resp)
		return err
	}
	out := a.humanOutput()
	fmt.Fprintf(out, "Migrated serial %d of %s@%s, lineage %s, from S3 to state version %d on writ serve's http backend, read with the backend block of %s at %s.\n",
		doc.Serial, escapeHuman(doc.Stack, false), doc.Env, escapeHuman(doc.Lineage, false), doc.Version, escapeHuman(doc.Repo, false), forge.Short(doc.Commit))
	fmt.Fprintf(out, "The state index holds its %d resources.\n", doc.Resources)
	for _, d := range doc.Diagnostics {
		fmt.Fprintf(out, "%s: %s\n", d.Severity, escapeHuman(d.Message, false))
	}
	fmt.Fprintf(out, "Next: %s.\n", server.MigrateNext)
	return nil
}

// StatePullOptions are the flags of `writ state pull STACK`.
type StatePullOptions struct {
	JSON   bool
	Stack  string
	Reason string
	// Out is a new file to write the state to, "" for stdout.
	Out string
}

// pullTimeout bounds a pull, which reads one stored state.
const pullTimeout = time.Minute

// StatePull is `writ state pull`: writ serve sends the newest state of a
// stack@env on its http backend, unsealed. The state holds every secret
// of the stack, so --out makes a new file that only its owner reads.
func (a *App) StatePull(ctx context.Context, o StatePullOptions) (err error) {
	defer escapeError(&err, o.JSON)
	switch {
	case o.Reason == "":
		return usagef("state pull needs --reason, such as the incident")
	case a.opts.Env == "":
		return usagef("state pull needs --env: writ serve keeps state for each environment")
	}
	if o.Out != "" {
		if _, err := os.Lstat(o.Out); err == nil {
			return usagef("--out %s exists; state pull writes only a new file", o.Out)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(server.StatePullRequest{Format: server.FormatStatePullRequest, Env: a.opts.Env, Stack: o.Stack, Reason: o.Reason})
	if err != nil {
		return err
	}
	status, resp, err := r.call(ctx, http.MethodPost, "/v1/state/pull", body, pullTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return a.remoteFailed(o.JSON, resp)
	}
	var doc server.StatePullDoc
	if err := json.Unmarshal(resp, &doc); err != nil || doc.Format != server.FormatStatePull || len(doc.State) == 0 {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatStatePull)
	}
	if o.Out == "" {
		if o.JSON {
			_, err := a.opts.Stdout.Write(resp)
			return err
		}
		_, err := a.opts.Stdout.Write(append(doc.State, '\n'))
		return err
	}
	if err := writeNew(o.Out, append(doc.State, '\n'), 0o600); err != nil {
		return err
	}
	if o.JSON {
		doc.State = json.RawMessage("null")
		return writeJSON(a.opts.Stdout, doc)
	}
	fmt.Fprintf(a.humanOutput(), "Wrote state version %d of %s@%s, serial %d of lineage %s, to %s. It holds every secret of the state: delete it when you're done.\n",
		doc.Version, escapeHuman(doc.Stack, false), doc.Env, doc.Serial, escapeHuman(doc.Lineage, false), escapeHuman(o.Out, false))
	return nil
}
