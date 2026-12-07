package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tfcode"
)

// CIOptions are the flags of `writ ci gitlab` and `writ ci github`.
type CIOptions struct {
	Repo string
	// Envs narrows the environments; empty means every one the control
	// plane serves for the repository's stacks.
	Envs []string
	// Component is the GitLab CI/CD component to include, with its
	// version, and Image the image whose PATH holds writ.
	Component string
	Image     string
	// WritVersion is the release a GitHub Actions job installs, and RunsOn
	// the runner label its job runs on, "" for github.com's default.
	WritVersion string
	RunsOn      string
}

// DefaultComponent is the GitLab CI/CD component writ ci gitlab includes,
// on the instance that runs the pipeline.
const DefaultComponent = "$CI_SERVER_FQDN/platform/writ-ci/writ-plan@0.1.0"

// ciKind is how writ ci writes one kind of forge's CI config.
type ciKind struct {
	// what names the kind's repositories, for a refusal.
	what  string
	write func(ctx context.Context, a *App, r *remote, d server.RepoDoc, o CIOptions, p ciPlan) error
}

var ciKinds = map[string]ciKind{
	"gitlab": {what: "a GitLab project", write: writeGitLabCI},
	"github": {what: "a GitHub repository", write: writeGitHubCI},
}

// ciPlan is the plans a repository's CI runs: one job for each stack and
// environment the control plane serves.
type ciPlan struct {
	jobs         []ciJob
	stacks, envs []string
}

type ciJob struct{ stack, env string }

// CI is `writ ci KIND`: it prints the CI config a repository at a forge
// of kind needs to plan each stack and environment the control plane
// serves, and the team and grant the control plane's
// config needs for the repository, by its numeric id.
func (a *App) CI(ctx context.Context, kind string, o CIOptions) error {
	k, ok := ciKinds[kind]
	if !ok {
		return usagef("ci takes gitlab or github, got %q", kind)
	}
	r, err := a.remote(ctx)
	if err != nil {
		return err
	}
	doc, err := r.get(ctx, "/v1/repos/"+url.PathEscape(o.Repo), remoteTimeout)
	if re, ok := errors.AsType[*remoteError](err); ok {
		return a.remoteFailed(false, re.doc)
	}
	if err != nil {
		return err
	}
	var d server.RepoDoc
	if err := json.Unmarshal(doc, &d); err != nil || d.Format != server.FormatRepo {
		return fmt.Errorf("writ serve sent a body that is not %s", server.FormatRepo)
	}
	if d.Repo.Kind != kind {
		return usagef("repository %s is a %s repository, not %s", o.Repo, d.Repo.Kind, k.what)
	}
	var p ciPlan
	for _, s := range d.Stacks {
		for _, env := range s.Served {
			if len(o.Envs) > 0 && !slices.Contains(o.Envs, env) {
				continue
			}
			p.jobs = append(p.jobs, ciJob{s.Stack, env})
			if !slices.Contains(p.envs, env) {
				p.envs = append(p.envs, env)
			}
			if !slices.Contains(p.stacks, s.Stack) {
				p.stacks = append(p.stacks, s.Stack)
			}
		}
	}
	if len(p.jobs) == 0 {
		return usagef("repository %s has no stack this control plane serves%s; see writ repo show %s", o.Repo, envWords(o.Envs), o.Repo)
	}
	for _, v := range slices.Concat([]string{d.Repo.ProjectID, strings.ReplaceAll(o.Repo, "-", "_")}, p.stacks, p.envs) {
		if !hclRoundTrips(v) {
			return usagef("%q cannot be written as an HCL string that reads back unchanged, so writ ci %s cannot write a rule for it", v, kind)
		}
	}
	return k.write(ctx, a, r, d, o, p)
}

// quotedList is xs as an HCL list's items.
func quotedList(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = tfcode.Quoted(x)
	}
	return strings.Join(out, ", ")
}

// writeGitLabCI prints the lines a repository's .gitlab-ci.yml needs, a
// plan job for each stack and environment and its Writ access.
func writeGitLabCI(_ context.Context, a *App, r *remote, d server.RepoDoc, o CIOptions, p ciPlan) error {
	if path, version, ok := strings.Cut(o.Component, "/writ-plan@"); !ok || path == "" || version == "" {
		return usagef("--component %s does not name the writ-plan component, PATH/writ-plan@VERSION", o.Component)
	}
	out := a.humanOutput()
	fmt.Fprintln(out, "# .gitlab-ci.yml: preview each stack and environment in merge requests.")
	fmt.Fprintln(out, "stages: [writ-plan]")
	fmt.Fprintln(out, "include:")
	component := func(ref string, inputs ...string) {
		fmt.Fprintf(out, "  - component: %s\n    inputs:\n", ref)
		for i := 0; i+1 < len(inputs); i += 2 {
			fmt.Fprintf(out, "      %s: %s\n", inputs[i], inputs[i+1])
		}
	}
	for _, j := range p.jobs {
		component(o.Component, "server", r.base, "env", j.env, "stack", j.stack, "image", o.Image)
	}
	name := strings.ReplaceAll(o.Repo, "-", "_")
	stacks, envs := quotedList(p.stacks), quotedList(p.envs)
	id := tfcode.Quoted(d.Repo.ProjectID)
	fmt.Fprintf(out, "\n# Writ config for the merge request pipelines of project %s.\n", d.Repo.ProjectID)
	fmt.Fprintf(out, "team %s {\n  issuer = \"gitlab\"\n  match  = { project_id = [%s], pipeline_source = [\"merge_request_event\"] }\n}\n", tfcode.Quoted(name+"_mr"), id)
	fmt.Fprintf(out, "grant {\n  teams  = [%s]\n  stacks = [%s]\n  envs   = [%s]\n  can    = [\"read\", \"plan\"]\n}\n", tfcode.Quoted(name+"_mr"), stacks, envs)
	fmt.Fprintln(out, "# Grant apply on these stacks to a team of a people issuer.")
	fmt.Fprintf(out, "\n# Project settings of %s: protect %s, and turn on \"Pipelines must succeed\".\n", d.Repo.Project, d.Repo.DefaultBranch)
	if r.dev {
		fmt.Fprintf(out, "# %s is the dev control plane, on loopback: a GitLab runner cannot reach it.\n", r.base)
	}
	return nil
}

// hclRoundTrips reports whether tfcode.Quoted(s) decodes back to s byte for
// byte. HCL normalizes Unicode and replaces invalid UTF-8, so a branch
// such as "e" plus a combining accent would otherwise match a different
// branch.
func hclRoundTrips(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	f, diags := hclsyntax.ParseConfig([]byte("x = "+tfcode.Quoted(s)+"\n"), "ci.hcl", hcl.InitialPos)
	if diags.HasErrors() {
		return false
	}
	v, diags := f.Body.(*hclsyntax.Body).Attributes["x"].Expr.Value(nil)
	return !diags.HasErrors() && v.AsString() == s
}

func envWords(envs []string) string {
	if len(envs) == 0 {
		return ""
	}
	return " in " + strings.Join(envs, ", ")
}
