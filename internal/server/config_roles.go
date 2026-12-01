package server

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/awsrole"
)

// StackRoles are the roles of the stacks of an env that match Stacks
// (see authz.ParsePattern), in place of the env's own. A stack takes the
// first StackRoles of its env that matches it, and the env's roles when
// none does. A stack that one matches never gets the env's roles: an
// empty PlanRole or ApplyRole gives its runs of that kind no credentials.
type StackRoles struct {
	Stacks              []string
	PlanRole, ApplyRole string
}

// roleFor is the ARN of the role of kind that runs of stack in e get, ""
// for none.
func (e Env) roleFor(stack string, kind roleKind) string {
	plan, apply := e.PlanRole, e.ApplyRole
	if sr, ok := e.stackRoles(stack); ok {
		plan, apply = sr.PlanRole, sr.ApplyRole
	}
	if kind == applyRole {
		return apply
	}
	return plan
}

// stackRoles is the first StackRoles of e that matches stack.
func (e Env) stackRoles(stack string) (StackRoles, bool) {
	for _, sr := range e.StackRoles {
		for _, p := range sr.Stacks {
			if authz.MatchStack(p, stack) {
				return sr, true
			}
		}
	}
	return StackRoles{}, false
}

// hasRole reports whether e or any of its StackRoles names a role.
func (e Env) hasRole() bool {
	if e.PlanRole != "" || e.ApplyRole != "" {
		return true
	}
	for _, sr := range e.StackRoles {
		if sr.PlanRole != "" || sr.ApplyRole != "" {
			return true
		}
	}
	return false
}

// stackRoles reads the stack_roles blocks of env name. A block needs
// stacks and at least one role, and each role the env names, so a stack
// it matches never falls back to an env's role that is broader than the
// block meant. A pattern an earlier pattern already covers is refused,
// as the first match wins and the block would never apply to it.
func (d *decoder) stackRoles(env *Env, bs []*hclsyntax.Block) {
	var earlier []string
	for i, blk := range bs {
		what := fmt.Sprintf("env %s: stack_roles %d", env.Name, i+1)
		r := d.attrs(blk, what, "stacks", "plan_role", "apply_role")
		var sr StackRoles
		role := func(key, envRole string) string {
			x, ok := r[key]
			if !ok {
				if envRole != "" {
					d.errorf(blk, "%s needs %s: the env names %s %s, and a stack the block matches never falls back to it; set the role its stacks get", what, key, key, envRole)
				}
				return ""
			}
			arn := d.str(x.value, what+" "+key)
			if err := awsrole.CheckRoleARN(arn); err != nil {
				d.errorf(x.value, "%s: %s: %v", what, key, err)
			}
			return arn
		}
		sr.PlanRole, sr.ApplyRole = role("plan_role", env.PlanRole), role("apply_role", env.ApplyRole)
		if _, p := r["plan_role"]; !p {
			if _, a := r["apply_role"]; !a && env.PlanRole == "" && env.ApplyRole == "" {
				d.errorf(blk, "%s needs plan_role, apply_role, or both", what)
			}
		}
		f, ok := r["stacks"]
		if !ok {
			d.errorf(blk, "%s needs stacks, the stack patterns it gives its roles to", what)
			continue
		}
		sr.Stacks = d.strs(f.value, what+" stacks")
		if len(sr.Stacks) == 0 {
			d.errorf(f.value, "%s lists no stack pattern", what)
		}
		for _, p := range sr.Stacks {
			if err := authz.ParsePattern(p); err != nil {
				d.errorf(f.value, "%s: stack pattern %q %v", what, p, err)
				continue
			}
			if by := shadowedBy(earlier, p); by != "" {
				d.errorf(f.value, "%s: stack pattern %q is covered by %q, listed before it: the first block that matches a stack gives it its roles, so this pattern would never apply; move the narrower block first", what, p, by)
			}
			earlier = append(earlier, p)
		}
		env.StackRoles = append(env.StackRoles, sr)
	}
}

// shadowedBy is an earlier pattern that matches every stack p matches, ""
// when none is known to: the same pattern, a pattern of ** alone, or one
// that matches p when p has no glob, so p names one stack. Other overlaps
// are allowed, and the first match wins.
func shadowedBy(earlier []string, p string) string {
	literal := !strings.ContainsAny(p, `*?[\`)
	for _, e := range earlier {
		if e == p || e == "**" || literal && authz.MatchStack(e, p) {
			return e
		}
	}
	return ""
}
