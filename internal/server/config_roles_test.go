package server

import (
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/awsrole"
	"github.com/mr-karan/writ/internal/diag"
)

const (
	envPlan    = "arn:aws:iam::111111111111:role/writ-plan"
	envApply   = "arn:aws:iam::111111111111:role/writ-apply"
	payPlan    = "arn:aws:iam::222222222222:role/writ-payments-plan"
	payApply   = "arn:aws:iam::222222222222:role/writ-payments-apply"
	ledgerPlan = "arn:aws:iam::333333333333:role/writ-ledger-plan"
)

// rolesConfig is minimal with aws, provider_uids, and env prod's body
// replaced by body.
func rolesConfig(t *testing.T, aws, body string) string {
	t.Helper()
	return edited(t, "env \"prod\" {\n  key = \"keys/prod.key\"\n}\n",
		"env \"prod\" {\n  key = \"keys/prod.key\"\n"+body+"\n}\naws {\n  region = \"eu-west-1\"\n"+aws+"\n}\nprovider_uids = \"61000-61063\"\n")
}

func TestParseAWSSession(t *testing.T) {
	t.Parallel()
	body := "plan_role = \"" + envPlan + "\""
	for _, tc := range []struct {
		name, aws string
		session   time.Duration
		tags      bool
	}{
		{"defaults", "", 15 * time.Minute, false},
		{"an hour", `session = "1h"`, time.Hour, false},
		{"session tags on", "session_tags = true", 15 * time.Minute, true},
		{"session tags off", "session_tags = false", 15 * time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := ParseConfig("/etc/writ/serve", []byte(rolesConfig(t, tc.aws, body)))
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			if cfg.AWS.Session != tc.session || cfg.AWS.SessionTags != tc.tags {
				t.Fatalf("aws %+v, want session %s and session_tags %v", cfg.AWS, tc.session, tc.tags)
			}
		})
	}
	_, diags := ParseConfig("/etc/writ/serve", []byte(rolesConfig(t, `session_tags = "yes"`, body)))
	if !strings.Contains(diagText(diags), "aws.session_tags must be true or false") {
		t.Fatalf("session_tags = \"yes\": %v", diags)
	}
}

// A stack takes the roles of the first stack_roles block of its env that
// matches it, and the env's roles when none does.
func TestStackRoles(t *testing.T) {
	t.Parallel()
	body := `plan_role = "` + envPlan + `"
  apply_role = "` + envApply + `"
  stack_roles {
    stacks     = ["payments/ledger"]
    plan_role  = "` + ledgerPlan + `"
    apply_role = "` + payApply + `"
  }
  stack_roles {
    stacks     = ["payments/**", "billing"]
    plan_role  = "` + payPlan + `"
    apply_role = "` + payApply + `"
  }`
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(rolesConfig(t, "", body)))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	prod := cfg.Envs["prod"]
	if len(prod.StackRoles) != 2 || !prod.hasRole() {
		t.Fatalf("stack roles %+v", prod.StackRoles)
	}
	for _, tc := range []struct {
		stack, plan, apply string
	}{
		{"payments/ledger", ledgerPlan, payApply},
		{"payments/cards", payPlan, payApply},
		{"payments/cards/eu", payPlan, payApply},
		{"payments", payPlan, payApply},
		{"billing", payPlan, payApply},
		{"billing/eu", envPlan, envApply},
		{"network", envPlan, envApply},
		{"paymentsx", envPlan, envApply},
	} {
		t.Run(tc.stack, func(t *testing.T) {
			if p, a := prod.roleFor(tc.stack, planRole), prod.roleFor(tc.stack, applyRole); p != tc.plan || a != tc.apply {
				t.Fatalf("plan %s, apply %s; want %s, %s", p, a, tc.plan, tc.apply)
			}
		})
	}
}

// An env with no roles of its own may give roles to some stacks alone; a
// stack no block matches gets none. That env needs aws and provider_uids
// as one with roles does.
func TestStackRolesWithoutEnvRoles(t *testing.T) {
	t.Parallel()
	body := "stack_roles {\n  stacks = [\"payments/**\"]\n  apply_role = \"" + payApply + "\"\n}"
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(rolesConfig(t, "", body)))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	prod := cfg.Envs["prod"]
	if prod.roleFor("payments/cards", applyRole) != payApply || prod.roleFor("payments/cards", planRole) != "" || prod.roleFor("network", applyRole) != "" {
		t.Fatalf("prod %+v", prod)
	}
	src := edited(t, "env \"prod\" {\n  key = \"keys/prod.key\"\n}\n", "env \"prod\" {\n  key = \"keys/prod.key\"\n"+body+"\n}\n")
	if _, diags := ParseConfig("/etc/writ/serve", []byte(src)); !strings.Contains(diagText(diags), "env prod names a role, so the config needs aws") {
		t.Fatalf("stack roles without aws: %v", diags)
	}
}

func TestStackRolesErrors(t *testing.T) {
	t.Parallel()
	envRoles := "plan_role = \"" + envPlan + "\"\n  apply_role = \"" + envApply + "\"\n"
	block := func(lines ...string) string {
		return "  stack_roles {\n    " + strings.Join(lines, "\n    ") + "\n  }\n"
	}
	both := []string{`plan_role = "` + payPlan + `"`, `apply_role = "` + payApply + `"`}
	stacks := func(s string) []string { return append([]string{"stacks = " + s}, both...) }
	for _, tc := range []struct{ name, body, want string }{
		{"no stacks", envRoles + block(both...), "env prod: stack_roles 1 needs stacks"},
		{"an empty list", envRoles + block(stacks("[]")...), "stack_roles 1 lists no stack pattern"},
		{"a bad pattern", envRoles + block(stacks(`["a/**/b/**"]`)...), `stack_roles 1: stack pattern "a/**/b/**" holds ** more than once`},
		{"a bad role", envRoles + block(`stacks = ["a"]`, `plan_role = "arn:aws:iam::1:role/p"`, `apply_role = "`+payApply+`"`), "stack_roles 1: plan_role: \"arn:aws:iam::1:role/p\" is not an IAM role's ARN"},
		{"no role at all", block(`stacks = ["a"]`), "stack_roles 1 needs plan_role, apply_role, or both"},
		{"no apply role where the env has one", envRoles + block(`stacks = ["a"]`, `plan_role = "`+payPlan+`"`), "stack_roles 1 needs apply_role: the env names apply_role " + envApply},
		{"no plan role where the env has one", envRoles + block(`stacks = ["a"]`, `apply_role = "`+payApply+`"`), "stack_roles 1 needs plan_role"},
		{"an unknown field", envRoles + block(append(stacks(`["a"]`), `session = "1h"`)...), "has no field session"},
		{"a label", envRoles + "  stack_roles \"pay\" {\n    stacks = [\"a\"]\n  }\n", "stack_roles takes no label"},
		{"the same pattern twice", envRoles + block(stacks(`["payments/**"]`)...) + block(stacks(`["payments/**"]`)...), `stack_roles 2: stack pattern "payments/**" is covered by "payments/**", listed before it`},
		{"a pattern after **", envRoles + block(stacks(`["**"]`)...) + block(stacks(`["payments/*"]`)...), `stack_roles 2: stack pattern "payments/*" is covered by "**"`},
		{"a stack after a glob that matches it", envRoles + block(stacks(`["payments/**"]`)...) + block(stacks(`["payments/ledger"]`)...), `stack pattern "payments/ledger" is covered by "payments/**", listed before it: the first block that matches a stack gives it its roles`},
		{"a stack listed twice in one block", envRoles + block(stacks(`["a", "a"]`)...), `stack_roles 1: stack pattern "a" is covered by "a"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, diags := ParseConfig("/etc/writ/serve", []byte(rolesConfig(t, "", tc.body)))
			if !diags.HasErrors() || !strings.Contains(diagText(diags), tc.want) {
				t.Fatalf("got %v, want %q", diags, tc.want)
			}
			for _, d := range diags {
				if d.Severity == diag.Error && d.Span.Start.Line == 0 {
					t.Errorf("error without a line: %s", d.Message)
				}
			}
		})
	}
	// Overlaps that are not known to shadow are allowed: the first match
	// wins.
	ok := envRoles + block(stacks(`["payments/ledger"]`)...) + block(stacks(`["payments/**"]`)...) + block(stacks(`["*/ledger"]`)...)
	if _, diags := ParseConfig("/etc/writ/serve", []byte(rolesConfig(t, "", ok))); diags.HasErrors() {
		t.Fatalf("a narrow block before a wide one: %v", diags)
	}
}

// Each run kind tags its session with the stack, env, and kind, and an
// apply with its plan. Every stack name and env name the config and the
// API accept fits the rules of STS, so no valid run is refused for its
// tags.
func TestRunTags(t *testing.T) {
	t.Parallel()
	longest := strings.Repeat("a-._/", MaxStackName/5) + "abc"
	if err := CheckStackName(longest); err != nil || len(longest) != MaxStackName {
		t.Fatalf("the longest stack name %q: %v", longest, err)
	}
	for _, tc := range []struct {
		spec runSpec
		want string
	}{
		{runSpec{stack: "network/vpc", env: "prod", kind: kindPlan}, "writ:stack=network/vpc writ:env=prod writ:run-kind=plan"},
		{runSpec{stack: "app", env: "prod", kind: kindApply, planID: "4c1f0e"}, "writ:stack=app writ:env=prod writ:run-kind=apply writ:plan=4c1f0e"},
		{runSpec{stack: "app", env: "staging_2", kind: kindDrift}, "writ:stack=app writ:env=staging_2 writ:run-kind=drift"},
		{runSpec{stack: "app", env: "prod", kind: kindIndex}, "writ:stack=app writ:env=prod writ:run-kind=index"},
		{runSpec{stack: "app", env: "prod", kind: kindAdopt}, "writ:stack=app writ:env=prod writ:run-kind=adopt"},
		{runSpec{stack: longest, env: "e" + strings.Repeat("x", 62), kind: kindApply, planID: strings.Repeat("f", 64)}, ""},
	} {
		t.Run(string(tc.spec.kind)+" "+tc.spec.stack, func(t *testing.T) {
			tags := tc.spec.tags()
			if err := awsrole.CheckTags(tags); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, tg := range tags {
				got = append(got, tg.Key+"="+tg.Value)
			}
			if tc.want != "" && strings.Join(got, " ") != tc.want {
				t.Fatalf("tags %q, want %q", got, tc.want)
			}
		})
	}
}
