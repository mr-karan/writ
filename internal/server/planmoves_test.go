package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/mask"
)

func TestTofuMoves(t *testing.T) {
	t.Parallel()
	const raw = `{"format_version":"1.2","configuration":{"root_module":{"resources":[
		{"address":"demo_group.new","expressions":{"name":{"constant_value":"edge"}}}
	]}},"resource_changes":[
		{"address":"demo_group.old","mode":"managed","type":"demo_group","name":"old","provider_name":"demo",
		 "change":{"actions":["delete"],"before":{"name":"edge","id":"old-id"}}},
		{"address":"demo_group.new","mode":"managed","type":"demo_group","name":"new","provider_name":"demo",
		 "change":{"actions":["create"],"after":{"name":"edge"},"after_unknown":{"id":true}}}
	]}`
	for _, tc := range []struct {
		name string
		edit func(*mask.Plan)
		want []PlanMove
	}{
		{name: "ignore computed ID", want: []PlanMove{{"demo_group.old", "demo_group.new"}}},
		{name: "different value", edit: func(p *mask.Plan) { p.ResourceChanges[0].Change.Before = map[string]any{"name": "other"} }},
		{name: "masked value", edit: func(p *mask.Plan) { p.ResourceChanges[0].Change.Before = map[string]any{"name": mask.Sensitive} }},
		{name: "configured unknown", edit: func(p *mask.Plan) {
			p.ResourceChanges[1].Change.AfterUnknown = map[string]any{"name": true, "id": true}
		}},
		{name: "ambiguous", edit: func(p *mask.Plan) {
			also := p.ResourceChanges[0]
			also.Address = "demo_group.other"
			p.ResourceChanges = append(p.ResourceChanges, also)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := mask.New(nil).Plan([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if tc.edit != nil {
				tc.edit(p)
			}
			moves := TofuMoves(p)
			if !slices.Equal(moves, tc.want) {
				t.Fatalf("moves = %v, want %v", moves, tc.want)
			}
			if len(moves) > 0 {
				comment := renderComment(commentView{Stacks: []stackView{{Stack: "app", Env: "prod", Moves: moves}}})
				if !strings.Contains(comment, "    moved {\n      from = demo_group.old\n      to   = demo_group.new\n    }") {
					t.Fatalf("missing moved block in comment:\n%s", comment)
				}
			}
		})
	}
}
