package server

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/mask"
)

// TestSharedResources names the other owners of an object, and not the
// owners of another account's object of the same name, or a stack the
// reader may not read.
func TestSharedResources(t *testing.T) {
	t.Parallel()
	const account1, account2 = "arn:aws:iam::000000000001:role/app", "arn:aws:iam::000000000002:role/app"
	rule := control.IndexRow{Address: "aws_vpc_security_group_ingress_rule.https", Type: "aws_vpc_security_group_ingress_rule",
		ARN: "arn:aws:ec2:eu-west-1:000000000001:security-group-rule/sgr-0a1b2c3d4e5f60001", ID: "sgr-0a1b2c3d4e5f60001"}
	moved := rule
	moved.Address = `aws_vpc_security_group_ingress_rule.web["443"]`
	group := control.IndexRow{Address: "aws_network_interface.web", Type: "aws_network_interface", ID: "eni-0a1b2c3d4e5f60002"}
	attachment := control.IndexRow{Address: "aws_security_group.web", Type: "aws_security_group", ID: group.ID}
	bucket := control.IndexRow{Address: "aws_s3_bucket_policy.logs", Type: "aws_s3_bucket_policy", ID: "acme-logs"}
	role := control.IndexRow{Address: "aws_iam_role.app", Type: "aws_iam_role", ID: "app", ARN: account1}
	otherRole := role
	otherRole.ARN = account2
	policy := control.IndexRow{Address: "nomad_acl_policy.deploy", Type: "nomad_acl_policy", ID: "deploy"}
	attach := control.IndexRow{Address: "aws_iam_role_policy_attachment.app", Type: "aws_iam_role_policy_attachment", ID: "app/arn:aws:iam::aws:policy/ReadOnlyAccess"}
	version := control.IndexRow{Address: "aws_secretsmanager_secret_version.a", Type: "aws_secretsmanager_secret_version", ARN: "arn:aws:secretsmanager:eu-west-1:000000000001:secret:s", ID: "s|1"}
	otherVersion := version
	otherVersion.ID = "s|2"

	store, _ := controltest.Open(t, controltest.Default())
	index := func(env, stack string, rows ...control.IndexRow) {
		t.Helper()
		if ok, err := store.ReplaceIndex(t.Context(), control.IndexWrite{Env: env, Stack: stack, Backend: control.BackendHTTP, Version: 1, At: time.Now(), Rows: rows}); !ok || err != nil {
			t.Fatalf("index %s@%s: %t %v", stack, env, ok, err)
		}
	}
	rows := []control.IndexRow{rule, group, bucket, role, policy, attach, version}
	index("prod", "new", rows...)
	index("prod", "old", moved, attachment, otherRole, policy, attach, otherVersion)
	index("staging", "old", bucket)
	index("prod", "hidden", rule)
	s := &Server{store: store, cfg: &Config{Policy: authz.Policy{Grants: []authz.Grant{
		{Teams: []string{"ops"}, Stacks: []string{"new", "old"}, Envs: []string{"*"}, Can: []authz.Op{authz.Read}}}}}}
	reader := &principal{teams: []string{"ops"}}

	want := []SharedResource{
		{Address: rule.Address, With: []SharedWith{{Stack: "old", Env: "prod", Address: moved.Address}}, Hidden: 1},
		{Address: bucket.Address, With: []SharedWith{{Stack: "old", Env: "staging", Address: bucket.Address}}},
	}
	got, err := s.sharedResources(t.Context(), reader, "prod", "new", rows)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("shared %+v, error %v\nwant %+v", got, err, want)
	}
	got, err = s.sharedResources(t.Context(), nil, "prod", "new", []control.IndexRow{rule})
	if want := []SharedResource{{Address: rule.Address, With: []SharedWith{}, Hidden: 2}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("for no reader %+v, error %v\nwant %+v", got, err, want)
	}
	if got, err := s.sharedResources(t.Context(), reader, "prod", "new", nil); err != nil || len(got) != 0 {
		t.Errorf("of no resource %+v, error %v", got, err)
	}
}

// TestPlanObjects leaves out what a plan forgets or does not change: to
// forget a shared resource is the way out, not a risk.
func TestPlanObjects(t *testing.T) {
	t.Parallel()
	var p mask.Plan
	change := func(addr, change string) string {
		return `{"address":"` + addr + `","mode":"managed","type":"aws_eip","change":` + change + `}`
	}
	const before = `"before":{"id":"eipalloc-0a1b2c3d4e5f60001","arn":"arn:a"}`
	if err := json.Unmarshal([]byte(`{"format_version":"1.2","resource_changes":[`+
		change("aws_eip.updated", `{"actions":["update"],`+before+`}`)+","+
		change("aws_eip.deleted", `{"actions":["delete"],`+before+`}`)+","+
		change("aws_eip.imported", `{"actions":["no-op"],"importing":{"id":"x"},`+before+`}`)+","+
		change("aws_eip.forgotten", `{"actions":["forget"],`+before+`}`)+","+
		change("aws_eip.same", `{"actions":["no-op"],`+before+`}`)+","+
		change("aws_eip.new", `{"actions":["create"],"before":null,"after":{}}`)+`]}`), &p); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range planObjects(&p) {
		if r.Type != "aws_eip" || r.ARN != "arn:a" || r.ID != "eipalloc-0a1b2c3d4e5f60001" {
			t.Errorf("row %+v", r)
		}
		got = append(got, r.Address)
	}
	if want := []string{"aws_eip.updated", "aws_eip.deleted", "aws_eip.imported"}; !reflect.DeepEqual(got, want) {
		t.Errorf("objects of the plan %v, want %v", got, want)
	}
}
