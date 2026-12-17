package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/mr-karan/writ/internal/mask"
)

// A change the default branch's code would make counts as code drift only
// when it is more than the plan putting back what changed outside
// OpenTofu: a resource whose planned change sets each attribute it
// changes to the value of the last applied state is listed once, as
// outside drift. An attribute the code sets elsewhere, a value known only
// after apply, a sensitive value the plan changes, or a value or map key
// the mask hides, such as a launch template's user_data, keeps the
// change code drift.
func TestDriftChangesRevertOfOutsideChange(t *testing.T) {
	t.Parallel()
	const outsideTag = `{"actions":["update"],"before":{"id":"b","tags":{"a":"1"},"size":1},"after":{"id":"b","tags":{"a":"1","b":"2"},"size":1}}`
	for _, c := range []struct {
		name, drift, change string
		outside, code       int
		want                []string
	}{
		{"a revert of a tag added outside", outsideTag,
			`{"actions":["update"],"before":{"id":"b","tags":{"a":"1","b":"2"},"size":1},"after":{"id":"b","tags":{"a":"1"},"size":1}}`,
			1, 0, []string{"outside update [tags]"}},
		{"a revert and a change of the code", outsideTag,
			`{"actions":["update"],"before":{"id":"b","tags":{"a":"1","b":"2"},"size":1},"after":{"id":"b","tags":{"a":"1"},"size":2}}`,
			1, 1, []string{"outside update [tags]", "code update [size tags]"}},
		{"a value the code sets anew", outsideTag,
			`{"actions":["update"],"before":{"id":"b","tags":{"a":"1","b":"2"},"size":1},"after":{"id":"b","tags":{"c":"3"},"size":1}}`,
			1, 1, []string{"outside update [tags]", "code update [tags]"}},
		{"a value known after apply", outsideTag,
			`{"actions":["update"],"before":{"id":"b","tags":{"a":"1","b":"2"},"size":1},"after":{"id":"b","tags":{"a":"1"},"size":1},"after_unknown":{"size":true}}`,
			1, 1, []string{"outside update [tags]", "code update [size tags]"}},
		{"a sensitive value the plan changes", outsideTag,
			`{"actions":["update"],"before":{"id":"b","tags":{"a":"1","b":"2"},"size":1},"after":{"id":"b","tags":{"a":"1"},"size":1},"changed_sensitive_paths":[["password"]]}`,
			1, 1, []string{"outside update [tags]", "code update [password tags]"}},
		{"a merged change of user_data, which the mask hides by its name", `{"actions":["update"],"before":{"id":"lt","user_data":"(sensitive)","tags":{"a":"1"}},"after":{"id":"lt","user_data":"(sensitive)","tags":{"a":"1","b":"2"}}}`,
			`{"actions":["update"],"before":{"id":"lt","user_data":"(sensitive)","tags":{"a":"1","b":"2"}},"after":{"id":"lt","user_data":"(sensitive)","tags":{"a":"1"}}}`,
			1, 1, []string{"outside update [tags]", "code update [tags]"}},
		{"a tag whose key the mask hid", `{"actions":["update"],"before":{"id":"b","tags":{"(sensitive)":"1"},"size":1},"after":{"id":"b","tags":{"(sensitive)":"1","b":"2"},"size":1}}`,
			`{"actions":["update"],"before":{"id":"b","tags":{"(sensitive)":"1","b":"2"},"size":1},"after":{"id":"b","tags":{"(sensitive)":"1"},"size":1}}`,
			1, 1, []string{"outside update [tags]", "code update [tags]"}},
		{"a recreation of a resource deleted outside", `{"actions":["delete"],"before":{"id":"b","tags":{"a":"1"},"size":1},"after":null}`,
			`{"actions":["create"],"before":null,"after":{"tags":{"a":"1"},"size":1},"after_unknown":{"id":true}}`,
			1, 1, []string{"outside delete []", "code create []"}},
		{"merged code with no outside change", "",
			`{"actions":["update"],"before":{"id":"b","tags":{"a":"1"},"size":1},"after":{"id":"b","tags":{"a":"1"},"size":2}}`,
			0, 1, []string{"code update [size]"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rc := func(change string) mask.ResourceChange {
				var ch mask.Change
				if err := json.Unmarshal([]byte(change), &ch); err != nil {
					t.Fatal(err)
				}
				return mask.ResourceChange{Address: "aws_s3_bucket.b", Mode: "managed", Type: "aws_s3_bucket", Name: "b", Change: ch}
			}
			p := &mask.Plan{ResourceChanges: []mask.ResourceChange{rc(c.change)}}
			if c.drift != "" {
				p.ResourceDrift = []mask.ResourceChange{rc(c.drift)}
			}
			changes, outside, code, err := driftChanges(p)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, ch := range changes {
				got = append(got, fmt.Sprintf("%s %s %v", ch.Kind, ch.Action, ch.Attributes))
			}
			if outside != c.outside || code != c.code || !slices.Equal(got, c.want) {
				t.Fatalf("outside %d, code %d, changes %q; want %d, %d, %q", outside, code, got, c.outside, c.code, c.want)
			}
		})
	}
}

// A merged change of a launch template's user_data, on a template whose
// tags someone also edited outside OpenTofu, stays code drift: the plan
// does more than set the tags back.
func TestDriftChangesUserDataChangeIsCode(t *testing.T) {
	t.Parallel()
	template := func(userData, tags string) string {
		return `{"id":"lt-1","name":"web","user_data":"` + userData + `","tags":` + tags + `}`
	}
	change := func(before, after string) string {
		return `{"address":"aws_launch_template.web","mode":"managed","type":"aws_launch_template","name":"web",
  "provider_name":"registry.opentofu.org/hashicorp/aws","change":{"actions":["update"],"before":` + before + `,"after":` + after +
			`,"before_sensitive":{},"after_sensitive":{}}}`
	}
	applied, outside := `{"team":"web"}`, `{"team":"web","owner":"nightly"}`
	raw := `{"format_version":"1.2","terraform_version":"1.13.9","configuration":{"provider_config":{"aws":{"name":"aws","full_name":"registry.opentofu.org/hashicorp/aws"}},"root_module":{}},
 "resource_drift":[` + change(template("IyEvYmluL3NoIG9sZA==", applied), template("IyEvYmluL3NoIG9sZA==", outside)) + `],
 "resource_changes":[` + change(template("IyEvYmluL3NoIG9sZA==", outside), template("IyEvYmluL3NoIG5ldw==", applied)) + `]}`
	p, err := mask.New(nil).Plan([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	changes, outsideN, code, err := driftChanges(p)
	if err != nil {
		t.Fatal(err)
	}
	if outsideN != 1 || code != 1 || len(changes) != 2 {
		t.Fatalf("outside %d, code %d, changes %+v; want 1, 1, and both listed", outsideN, code, changes)
	}
}
