package ui

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

func TestTofuChangeMap(t *testing.T) {
	t.Parallel()
	before := map[string]any{"Name": "old", "Owner": "ops", "Remove": true}
	after := map[string]any{"Name": "new", "Owner": "ops", "Add": nil}
	for _, tt := range []struct {
		name          string
		before, after any
		unknown       any
		replace       [][]any
		sensitive     [][]any
		attrs, same   []tofuAttrView
		whole         bool
	}{
		{
			name: "change add and remove keys", before: before, after: after,
			attrs: []tofuAttrView{
				{Name: `tags["Add"]`, After: "null"},
				{Name: `tags["Name"]`, Before: `"old"`, After: `"new"`},
				{Name: `tags["Remove"]`, Before: "true"},
			},
			same: []tofuAttrView{{Name: `tags["Owner"]`, Before: `"ops"`, After: `"ops"`}},
		},
		{name: "add map", after: map[string]any{"Name": "new"}, attrs: []tofuAttrView{{Name: `tags["Name"]`, After: `"new"`}}},
		{name: "remove map", before: map[string]any{"Name": "old"}, attrs: []tofuAttrView{{Name: `tags["Name"]`, Before: `"old"`}}},
		{name: "nested object", before: before, after: map[string]any{"Name": after}, whole: true},
		{name: "nested list", before: before, after: map[string]any{"Name": []any{"new"}}, whole: true},
		{name: "masked value", before: before, after: map[string]any{"Name": mask.Sensitive}, whole: true},
		{name: "sensitive change", before: before, after: after, sensitive: [][]any{{"tags", "Name"}}, whole: true},
		{name: "unknown key", before: before, after: after, unknown: map[string]any{"Name": true}, whole: true},
		{name: "replacement", before: before, after: after, replace: [][]any{{"tags", "Name"}}, whole: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			change := mask.Change{
				Before: map[string]any{"tags": tt.before}, After: map[string]any{"tags": tt.after},
				AfterUnknown: map[string]any{"tags": tt.unknown},
				ReplacePaths: tt.replace, ChangedSensitivePaths: tt.sensitive,
			}
			got := tofuChange(mask.ResourceChange{Change: change}, "update", nil, "")
			if tt.whole {
				if len(got.Attrs) != 1 || got.Attrs[0].Name != "tags" || len(got.Same) != 0 {
					t.Fatalf("want one whole map, got changed %+v and unchanged %+v", got.Attrs, got.Same)
				}
				return
			}
			if !reflect.DeepEqual(got.Attrs, tt.attrs) || !reflect.DeepEqual(got.Same, tt.same) {
				t.Errorf("changed %+v, want %+v\nunchanged %+v, want %+v", got.Attrs, tt.attrs, got.Same, tt.same)
			}
		})
	}
}

func TestRunLogEmptyStates(t *testing.T) {
	t.Parallel()
	assets, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := parseTemplates(&UI{assets: assets, now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, status, want string
		log                *server.RunLog
		hasOutput          bool
	}{
		{"waiting for an event", server.RunApplying, "waiting for OpenTofu's first event", &server.RunLog{Status: server.RunApplying}, true},
		{"ended without events", server.RunApplied, "", &server.RunLog{Status: server.RunApplied}, false},
		{"log read failed", server.RunApplied, "Writ could not read this run's log.", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := tofuRunData{Run: &server.RunInfo{ID: "RUN00000000000000000000000", Status: tc.status}, Log: tc.log}
			var body bytes.Buffer
			if err := tmpl.ExecuteTemplate(&body, "tofu-run", &page{Data: d}); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(body.String(), `id="run-log"`); got != tc.hasOutput {
				t.Errorf("run log output present = %v, want %v", got, tc.hasOutput)
			}
			for _, msg := range []string{"waiting for OpenTofu's first event", "Writ could not read this run's log."} {
				if got := strings.Contains(body.String(), msg); got != (tc.want == msg) {
					t.Errorf("message %q present = %v, want %v", msg, got, tc.want == msg)
				}
			}
		})
	}
}
