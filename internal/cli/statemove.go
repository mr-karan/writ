package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

type StateMoveOptions struct {
	JSON     bool
	From, To string
	Reason   string
}

func (a *App) StateMove(ctx context.Context, o StateMoveOptions) (err error) {
	defer escapeError(&err, o.JSON)
	switch {
	case o.Reason == "":
		return usagef("state move needs --reason, such as the ticket")
	case a.opts.Env == "":
		return usagef("state move needs --env because Writ keeps state for each environment")
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(server.StateMoveRequest{Format: server.FormatStateMoveRequest, Env: a.opts.Env, From: o.From, To: o.To, Reason: o.Reason})
	if err != nil {
		return err
	}
	status, resp, err := r.call(ctx, http.MethodPost, "/v1/state/move", body, time.Minute)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return a.remoteFailed(o.JSON, resp)
	}
	var doc server.StateMoveDoc
	if err := json.Unmarshal(resp, &doc); err != nil || doc.Format != server.FormatStateMove {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatStateMove)
	}
	if o.JSON {
		_, err := a.opts.Stdout.Write(resp)
		return err
	}
	_, err = fmt.Fprintf(a.humanOutput(), "Moved state from %s@%s to %s@%s (version %d, serial %d, lineage %s).\n",
		escapeHuman(doc.From, false), doc.Env, escapeHuman(doc.To, false), doc.Env, doc.Version, doc.Serial, escapeHuman(doc.Lineage, false))
	return err
}
