package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mr-karan/writ/internal/server"
)

// StateReadOptions are the flags of writ state list, writ state show, and
// writ output. Address is the address state show prints, and Name the
// output writ output prints, "" for every output.
type StateReadOptions struct {
	JSON          bool
	Stack         string
	Address, Name string
}

// StateList is `writ state list`: the address of each resource instance
// in the newest state version of a stack@env, one a line, as `tofu state
// list` prints them, from writ serve's masked state.
func (a *App) StateList(ctx context.Context, o StateReadOptions) (err error) {
	defer escapeError(&err, o.JSON)
	var doc server.StateResourcesDoc
	if ok, err := a.readState(ctx, o, "state list", "/v1/state/resources", nil, server.FormatStateResources, &doc); !ok {
		return err
	}
	out := a.humanOutput()
	for _, r := range doc.Resources {
		fmt.Fprintln(out, escapeHuman(r.Address, false))
	}
	return nil
}

// StateShow is `writ state show ADDRESS`: the attributes of the resource
// instance at ADDRESS, as `tofu state show` prints them, from writ serve's
// masked state, so a value the mask hid prints as (sensitive value).
func (a *App) StateShow(ctx context.Context, o StateReadOptions) (err error) {
	defer escapeError(&err, o.JSON)
	var doc server.StateResourceDoc
	if ok, err := a.readState(ctx, o, "state show", "/v1/state/resources", url.Values{"address": {o.Address}}, server.FormatStateResource, &doc); !ok {
		return err
	}
	out := a.humanOutput()
	for _, obj := range doc.Objects {
		for _, l := range server.TofuStateShow(obj) {
			out.line(diffStyles[l.Kind].of(l.Text))
		}
	}
	return nil
}

// Output is `writ output [NAME]`: the outputs of the newest state version
// of a stack@env as NAME = VALUE, or the value of one, from writ serve's
// masked state. A sensitive output prints as (sensitive value).
func (a *App) Output(ctx context.Context, o StateReadOptions) (err error) {
	defer escapeError(&err, o.JSON)
	var q url.Values
	if o.Name != "" {
		q = url.Values{"name": {o.Name}}
	}
	var doc server.StateOutputsDoc
	if ok, err := a.readState(ctx, o, "output", "/v1/state/outputs", q, server.FormatStateOutputs, &doc); !ok {
		return err
	}
	out := a.humanOutput()
	if o.Name != "" {
		for _, l := range server.TofuOutput(doc.Outputs[o.Name]) {
			out.line(plain.of(l.Text))
		}
		return nil
	}
	if len(doc.Outputs) == 0 {
		fmt.Fprintf(humanOut(a.opts.Stderr), "State version %d of %s@%s has no outputs.\n", doc.Version, escapeHuman(doc.Stack, false), doc.Env)
		return nil
	}
	for _, l := range server.TofuOutputs(doc.Outputs) {
		out.line(plain.of(l.Text))
	}
	return nil
}

// readState reads path of writ serve with the stack and env of o and q's
// parameters into doc, a document of format. It reports false when the
// command ends there: the document was printed as JSON, or a refusal or
// an error, which err holds. Numbers stay as written.
func (a *App) readState(ctx context.Context, o StateReadOptions, command, path string, q url.Values, format string, doc any) (bool, error) {
	r, err := a.remote(ctx)
	if err != nil {
		return false, err
	}
	stack := o.Stack
	if stack == "" {
		wt, err := a.stackWorkTree(ctx, r)
		if err != nil {
			return false, usageHintf("writ "+command+" --stack STACK", "cannot infer the stack: %v, so pass the stack with --stack", err)
		}
		stack = wt.name
	} else {
		if err := server.CheckStackName(stack); err != nil {
			return false, usagef("--stack: %v", err)
		}
		r.explain("Stack", stack, "--stack")
	}
	env, err := a.stackEnvironment(ctx, r, stack, command)
	if err != nil {
		return false, err
	}
	if q == nil {
		q = url.Values{}
	}
	q.Set("env", env)
	q.Set("stack", stack)
	body, err := a.readForDisplay(ctx, r, path+"?"+q.Encode(), o.JSON)
	if body == nil {
		return false, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var head struct {
		Format string `json:"format"`
	}
	if json.Unmarshal(body, &head) != nil || head.Format != format || dec.Decode(doc) != nil {
		return false, fmt.Errorf("writ serve sent a body that is not %s", format)
	}
	return true, nil
}
