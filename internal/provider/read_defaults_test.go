package provider

import (
	"context"
	"testing"

	"github.com/mr-karan/writ/internal/schema"
	"github.com/mr-karan/writ/internal/value"
)

type defaultsReader struct {
	protocol
	state dynamic
}

func (p defaultsReader) read(context.Context, readCall) (stateResult, error) {
	return stateResult{state: p.state, private: []byte("private")}, nil
}

func TestClientReadFillsDefaults(t *testing.T) {
	p, ws := mustSchema(t, schema.Source{Namespace: "test", Type: "kinds"}, kindsSchema)
	r, err := p.ResourceByWire("kinds_thing")
	if err != nil {
		t.Fatal(err)
	}
	r.ReadDefaults = map[string]string{"b": "false", "s": `"10m"`}
	w, err := ws.resource("kinds_thing")
	if err != nil {
		t.Fatal(err)
	}
	// b is explicit and s is missing, so the read keeps b and fills s.
	in := value.ObjectVal(map[string]value.Value{"b": value.BoolVal(true)})
	raw, err := w.encode(in)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{wire: ws, proto: defaultsReader{state: dynamic{msgpack: raw}}}
	got, err := c.Read(context.Background(), ReadRequest{Type: "kinds_thing", Current: in})
	if err != nil {
		t.Fatal(err)
	}
	if !value.Equal(got.New.Get("b"), value.BoolVal(true)) || !value.Equal(got.New.Get("s"), value.StringVal("10m")) || string(got.Private) != "private" {
		t.Fatalf("read = %v", got)
	}
}
