package server

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/control"
)

// repoParts reads forge and repo blocks and poll_every. Under --dev a
// repository may also be a local directory.
func (d *decoder) repoParts(top map[string]field, many map[string][]*hclsyntax.Block, cfg *Config, dev bool) {
	labels := d.forges(many["forge"], cfg)
	defer d.checkLabels(cfg, labels)
	if f, ok := top["poll_every"]; ok {
		cfg.PollEvery = d.duration(f.value, "poll_every")
		if cfg.PollEvery != 0 && cfg.PollEvery < time.Second {
			d.errorf(f.value, "poll_every must be at least 1s")
		}
	}
	if len(many["repo"]) == 0 {
		return
	}
	cfg.PinRepos = true
	seen := map[string]bool{}
	for i, re := range many["repo"] {
		r, _ := d.body(re.Body, fmt.Sprintf("repo %d", i+1), shape{
			attrs: []string{"name", "forge", "project", "path", "prefix", "write_token_file"},
		})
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

// forges reads the forge blocks. It returns the merge_request_labels key
// of each forge that sets it to true, by forge name.
func (d *decoder) forges(bs []*hclsyntax.Block, cfg *Config) map[string]hcl.Range {
	labels := map[string]hcl.Range{}
	for _, blk := range bs {
		name, key := blk.Labels[0], blk.LabelRanges[0]
		if !nameRE.MatchString(name) || name == string(control.Dir) {
			d.errorf(key, "forge name %q must be lowercase letters, digits, _ and -, and not dir", name)
		}
		r := d.attrs(blk, "forge "+name, "kind", "url", "read_token_file", "ca_file", "write_token_file", "merge_request_labels")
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
		if l, ok := r["merge_request_labels"]; ok {
			switch d.literal(l.value) {
			case "true":
				fg.MergeRequestLabels = true
				labels[name] = l.key
			case "false":
			default:
				d.errorf(l.value, "forge %s: merge_request_labels must be true or false", name)
			}
		}
		cfg.Forges = append(cfg.Forges, fg)
	}
	slices.SortFunc(cfg.Forges, func(a, b Forge) int { return strings.Compare(a.Name, b.Name) })
	return labels
}

// checkLabels refuses merge_request_labels on a forge with no write
// token: neither its own write_token_file nor a pinned repository's.
func (d *decoder) checkLabels(cfg *Config, labels map[string]hcl.Range) {
	for _, f := range cfg.Forges {
		key, ok := labels[f.Name]
		if !ok || f.WriteTokenFile != "" || slices.ContainsFunc(cfg.Repos, func(r RepoSpec) bool { return r.Forge == f.Name && r.WriteTokenFile != "" }) {
			continue
		}
		d.errorf(key, "forge %s: merge_request_labels needs a write token; set write_token_file on the forge or on a repo of it", f.Name)
	}
}
