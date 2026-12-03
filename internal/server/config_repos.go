package server

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/control"
)

// repoParts reads forge and repo blocks, apply_from, poll_every, and
// poll_every_with_hook. Under --dev a repository may also
// be a local directory.
func (d *decoder) repoParts(top map[string]field, many map[string][]*hclsyntax.Block, cfg *Config, dev bool) {
	d.forges(many["forge"], cfg)
	if f, ok := top["poll_every"]; ok {
		cfg.PollEvery = d.duration(f.value, "poll_every")
		if cfg.PollEvery != 0 && cfg.PollEvery < time.Second {
			d.errorf(f.value, "poll_every must be at least 1s")
		}
	}
	cfg.PollEveryWithHook = max(DefaultPollEveryWithHook, cfg.PollEvery)
	if f, ok := top["poll_every_with_hook"]; ok {
		cfg.PollEveryWithHook = d.duration(f.value, "poll_every_with_hook")
		if cfg.PollEveryWithHook < cfg.PollEvery {
			d.errorf(f.value, "poll_every_with_hook must be at least poll_every, %s: a webhook only makes the poll rarer", cfg.PollEvery)
		}
	}
	cfg.ApplyFrom = ApplyFromAny
	if f, ok := top["apply_from"]; ok {
		cfg.ApplyFrom = d.applyFrom(f.value, "apply_from")
	}
	if f, ok := top["plan_default_branch"]; ok {
		cfg.PlanDefaultBranch = d.boolean(f.value, "plan_default_branch")
	}
	if len(many["repo"]) == 0 {
		return
	}
	cfg.PinRepos = true
	seen := map[string]bool{}
	for i, re := range many["repo"] {
		r := d.attrs(re, fmt.Sprintf("repo %d", i+1), "name", "forge", "project", "path", "prefix", "webhook_secret_file", "apply_from", "plan_default_branch", "write_token_file")
		var spec RepoSpec
		for _, k := range []string{"name", "forge", "project"} {
			if _, ok := r[k]; !ok {
				d.errorf(re, "repo %d needs %s", i+1, k)
			}
		}
		get := func(k string) string {
			if x, ok := r[k]; ok {
				return d.str(x.value, "repo "+k)
			}
			return ""
		}
		spec.Name, spec.Forge, spec.Project, spec.Path, spec.Prefix = get("name"), get("forge"), get("project"), get("path"), get("prefix")
		if x, ok := r["webhook_secret_file"]; ok {
			spec.WebhookSecretFile = d.path(x.value, "webhook_secret_file")
			if spec.Forge == string(control.Dir) {
				d.errorf(x.key, "repo %s: a local directory has no webhook; webhook_secret_file is for a repository at a forge", spec.Name)
			}
		}
		if x, ok := r["apply_from"]; ok {
			spec.ApplyFrom = d.applyFrom(x.value, "repo "+spec.Name+" apply_from")
		}
		if x, ok := r["plan_default_branch"]; ok {
			v := d.boolean(x.value, "repo "+spec.Name+" plan_default_branch")
			spec.PlanDefaultBranch = &v
		}
		if x, ok := r["write_token_file"]; ok {
			spec.WriteTokenFile = d.path(x.value, "write_token_file")
			if spec.Forge == string(control.Dir) {
				d.errorf(x.key, "repo %s: a local directory has no merge requests; write_token_file is for a repository at a forge", spec.Name)
			}
		}
		if spec.Name != "" && seen[spec.Name] {
			d.errorf(r["name"].value, "repos names %s twice", spec.Name)
		}
		seen[spec.Name] = true
		if err := checkRepoSpec(spec, cfg.Forges, dev); err != nil && spec.Name != "" {
			d.errorf(re, "repo %s: %v", spec.Name, err)
		}
		cfg.Repos = append(cfg.Repos, spec)
	}
}

// applyFrom reads an apply_from: any or default-branch.
func (d *decoder) applyFrom(e hclsyntax.Node, what string) ApplyFrom {
	switch v := ApplyFrom(d.str(e, what)); v {
	case ApplyFromAny, ApplyFromDefaultBranch:
		return v
	default:
		d.errorf(e, "%s must be \"any\" or \"default-branch\", got %q", what, string(v))
		return ""
	}
}

func (d *decoder) forges(bs []*hclsyntax.Block, cfg *Config) {
	for _, blk := range bs {
		name, key := blk.Labels[0], blk.LabelRanges[0]
		if !nameRE.MatchString(name) || name == string(control.Dir) {
			d.errorf(key, "forge name %q must be lowercase letters, digits, _ and -, and not dir", name)
		}
		r := d.attrs(blk, "forge "+name, "kind", "url", "read_token_file", "ca_file", "app_id", "key_file", "write_token_file")
		fg := Forge{Name: name}
		var fk forgeKind
		if k, ok := r["kind"]; ok {
			kind := d.str(k.value, "kind")
			if fk, ok = forgeKinds[control.RepoKind(kind)]; ok {
				fg.Kind = control.RepoKind(kind)
			} else {
				d.errorf(k.value, "forge %s: kind %q is not gitlab or github", name, kind)
			}
		} else {
			d.errorf(blk, "forge %s needs kind", name)
		}
		if u, ok := r["url"]; ok {
			fg.URL = strings.TrimSuffix(d.str(u.value, "url"), "/")
			pu, err := url.Parse(fg.URL)
			ok := err == nil && pu.Host != "" && pu.User == nil && pu.RawQuery == "" && pu.Fragment == "" && (pu.Path == "" || pu.Path == "/") &&
				(pu.Scheme == "https" || pu.Scheme == "http" && (loopback(pu.Host) || loopback(pu.Host+":80")))
			if !ok {
				d.errorf(u.value, "forge %s: url must be https://HOST, or http:// on a loopback address, got %q", name, fg.URL)
			}
		} else if fk.defaultURL != "" {
			fg.URL = fk.defaultURL
		} else {
			d.errorf(blk, "forge %s needs url", name)
		}
		if t, ok := r["read_token_file"]; ok {
			fg.ReadTokenFile = d.path(t.value, "read_token_file")
		} else if fk.tokenNeeds != "" {
			d.errorf(blk, "forge %s needs read_token_file, the file that holds a read-only token: %s", name, fk.tokenNeeds)
		} else {
			d.errorf(blk, "forge %s needs read_token_file, the file that holds a read-only token", name)
		}
		if c, ok := r["ca_file"]; ok {
			fg.CAFile = d.path(c.value, "ca_file")
		}
		if w, ok := r["write_token_file"]; ok {
			fg.WriteTokenFile = d.path(w.value, "write_token_file")
		}
		for _, k := range []string{"app_id", "key_file"} {
			if x, ok := r[k]; ok {
				d.errorf(x.key, "forge %s: %s is for a GitHub App, which is not built yet; a github forge reads with read_token_file", name, k)
			}
		}
		cfg.Forges = append(cfg.Forges, fg)
	}
	slices.SortFunc(cfg.Forges, func(a, b Forge) int { return strings.Compare(a.Name, b.Name) })
}
