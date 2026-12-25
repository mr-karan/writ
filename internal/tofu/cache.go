package tofu

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// LockFile is the dependency lock file that marks a stack's directory and
// pins its providers.
const LockFile = ".terraform.lock.hcl"

// Provider is one provider a lock file pins.
type Provider struct {
	// Source is the provider's full address, such as
	// registry.opentofu.org/hashicorp/random.
	Source  string
	Version string
	// Hashes are the lock's hashes of the provider's packages, such as
	// zh:<hex> for the SHA-256 of a release archive.
	Hashes []string
}

var (
	sourceRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*/[a-z0-9][a-z0-9_-]*/[a-z0-9][a-z0-9_-]*$`)
	versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
)

// LockedProviders reads the providers a lock file pins, sorted by source.
// A source or version of a shape tofu does not write is an error, so both
// may be written into HCL unquoted by anything but double quotes.
func LockedProviders(lock []byte) ([]Provider, error) {
	f, diags := hclsyntax.ParseConfig(lock, LockFile, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("read %s: %s", LockFile, diags.Error())
	}
	var out []Provider
	for _, b := range f.Body.(*hclsyntax.Body).Blocks {
		if b.Type != "provider" {
			continue
		}
		if len(b.Labels) != 1 || !sourceRE.MatchString(b.Labels[0]) {
			return nil, fmt.Errorf("%s: a provider block needs one label, the provider's full address, such as \"registry.opentofu.org/hashicorp/random\"", LockFile)
		}
		attr, ok := b.Body.Attributes["version"]
		if !ok {
			return nil, fmt.Errorf("%s: provider %s has no version", LockFile, b.Labels[0])
		}
		v, ok := literalString(attr.Expr)
		if !ok || !versionRE.MatchString(v) {
			return nil, fmt.Errorf("%s: provider %s has a version that is not a version such as \"3.7.2\"", LockFile, b.Labels[0])
		}
		p := Provider{Source: b.Labels[0], Version: v}
		if attr, ok := b.Body.Attributes["hashes"]; ok {
			list, ok := attr.Expr.(*hclsyntax.TupleConsExpr)
			if !ok {
				return nil, fmt.Errorf("%s: provider %s has hashes that are not a list", LockFile, b.Labels[0])
			}
			for _, e := range list.Exprs {
				h, ok := literalString(e)
				if !ok {
					return nil, fmt.Errorf("%s: provider %s has a hash that is not a string", LockFile, b.Labels[0])
				}
				p.Hashes = append(p.Hashes, h)
			}
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Provider) int { return strings.Compare(a.Source, b.Source) })
	return out, nil
}

// literalString is the value of a quoted string with no interpolation.
func literalString(e hclsyntax.Expression) (string, bool) {
	t, ok := e.(*hclsyntax.TemplateExpr)
	if !ok || !t.IsStringLiteral() {
		return "", false
	}
	v, diags := t.Value(nil)
	if diags.HasErrors() || !v.IsKnown() || v.IsNull() {
		return "", false
	}
	return v.AsString(), true
}

// Fill installs the providers lock pins into the plugin cache, as writ's
// own user, so that a run as another user finds them there and only reads
// the cache, and returns the lock file the run's init reads, Stack.Lock. It
// runs `tofu init` on a configuration it writes itself, which requires
// exactly those providers, so no code of a stack runs as writ, and tofu
// checks each provider against the lock's hashes. Then it takes group and
// other write access from everything in the cache, and gives them read
// access, which writ's umask may have withheld. One Fill runs at a time,
// and no run's init overlaps it.
//
// The lock file is the stack's, so it chooses the registry tofu init asks
// and, through the registry, every host it downloads from. With n, tofu
// init runs in a network namespace of its own whose ports n serves, as a
// run's steps do, and env, which points its clients at those ports, is
// its environment. With a nil n it runs on writ serve's own network.
//
// A provider the lock pins with no hashes, as FromTerraform leaves one,
// gets the hashes tofu records as it installs it, after it checks the
// registry's signature, and the returned lock holds them; without them a
// run's init would not trust the cache. The Runner keeps them, so a later
// Fill of the same version reads the cache instead of the registry, and
// every run of that version, a plan and its apply among them, gets the same
// hashes. A lock whose every provider has hashes is returned as it is.
//
// A Fill that repeats one that succeeded, while the cache holds its
// packages as that one left them, starts no tofu and holds up no run's
// init. That lets no other package in: the init and every later step of
// the run still check each package they read against the lock's hashes.
func (r *Runner) Fill(ctx context.Context, lock []byte, n *Net, env []string) ([]byte, error) {
	providers, err := LockedProviders(lock)
	if err != nil {
		return nil, err
	}
	var main strings.Builder
	main.WriteString("terraform {\n  required_providers {\n")
	for i, p := range providers {
		fmt.Fprintf(&main, "    p%d = { source = %q, version = %q }\n", i, p.Source, p.Version)
	}
	main.WriteString("  }\n}\n")
	ctx, cancel := context.WithTimeout(ctx, r.opts.Timeout)
	defer cancel()
	r.cache.RLock()
	lock, _, filled, err := r.recall(ctx, providers, lock, n, env)
	r.cache.RUnlock()
	if err != nil || filled {
		return lock, err
	}
	r.cache.Lock()
	defer r.cache.Unlock()
	// Runs that start together often have the same lock file, and the first
	// of them may have filled the cache while this one waited.
	lock, unhashed, filled, err := r.recall(ctx, providers, lock, n, env)
	if err != nil || filled {
		return lock, err
	}
	sc, err := r.makeScratch([]string{"."}, []file{
		{name: "main.tf", data: []byte(main.String()), mode: 0o600},
		{name: LockFile, data: lock, mode: 0o600},
	}, ".", env, nil)
	if err != nil {
		return nil, err
	}
	defer sc.remove()
	sc.fill, sc.net = true, n
	// tofu records hashes only in a lock file it may write, so an init
	// that must record some runs without -lockfile=readonly. The
	// configuration pins each version, so the hashes are all it can
	// change, and recordHashes holds it to that.
	args := []string{"init", "-input=false"}
	if len(unhashed) == 0 {
		args = append(args, "-lockfile=readonly")
	}
	args = append(args, "-backend=false", "-no-color")
	if _, err := r.step(ctx, sc, false, "init", args...); err != nil {
		return nil, err
	}
	if len(unhashed) > 0 {
		if lock, err = r.recordHashes(sc, providers, unhashed); err != nil {
			return nil, err
		}
	}
	if err := shareCache(r.opts.PluginCache); err != nil {
		return nil, err
	}
	r.remember(newFillKey(lock, n, env), providers)
	return lock, nil
}

// recall gives each of providers that lock pins with no hashes the ones
// the Runner keeps, and returns lock with them and the index of each
// provider that still has none. filled is whether a Fill with the lock it
// returns would change nothing. The caller holds r.cache, whose wait heeds
// no context, so a ctx that ended is an error when filled would be true:
// no tofu starts then to refuse it, and an apply must not begin after its
// start limit.
func (r *Runner) recall(ctx context.Context, providers []Provider, lock []byte, n *Net, env []string) (_ []byte, unhashed []int, filled bool, err error) {
	recalled := false
	for i, p := range providers {
		if len(p.Hashes) > 0 {
			continue
		}
		if h, ok := r.hashes[p.Source+" "+p.Version]; ok {
			providers[i].Hashes, recalled = h, true
		} else {
			unhashed = append(unhashed, i)
		}
	}
	if recalled || len(unhashed) > 0 {
		if lock, err = formatLock(providers); err != nil {
			return nil, nil, false, err
		}
	}
	if len(unhashed) > 0 || !r.filled(newFillKey(lock, n, env), providers) {
		return lock, unhashed, false, nil
	}
	if err := context.Cause(ctx); err != nil {
		return nil, nil, false, err
	}
	return lock, nil, true, nil
}

// fillKey names what decides the outcome of a Fill, but for the Runner's
// own binary and cache: lock is the SHA-256 of the lock file it returned,
// and how that of everything else.
type fillKey struct{ lock, how [sha256.Size]byte }

// newFillKey is the key of a Fill of lock with n and env. The handlers of
// n are each run's own, so only its ports are in the key: a handler
// decides which hosts an install reaches, and never which package the
// lock's hashes let in.
func newFillKey(lock []byte, n *Net, env []string) fillKey {
	var ports []int
	if n != nil {
		ports = n.ports()
	}
	how := fmt.Sprintf("%q %q %q %t %d %q", runtime.GOOS, runtime.GOARCH, Version, n != nil, ports, env)
	return fillKey{lock: sha256.Sum256(lock), how: sha256.Sum256([]byte(how))}
}

// maxFills bounds the Fills a Runner remembers, each about 100 bytes. A
// stack chooses its lock file, so nothing else bounds them.
const maxFills = 4096

// filled reports whether a Fill of k succeeded and the cache still holds
// the packages of providers as it left them. An operator may clear the
// cache while writ runs, and then the next Fill installs them again.
func (r *Runner) filled(k fillKey, providers []Provider) bool {
	r.fillsMu.Lock()
	want, ok := r.fills[k]
	r.fillsMu.Unlock()
	if !ok {
		return false
	}
	got, err := r.packages(providers)
	return err == nil && got == want
}

// remember keeps that a Fill of k succeeded, with what the packages of
// providers look like. It keeps nothing when it cannot read them all.
func (r *Runner) remember(k fillKey, providers []Provider) {
	got, err := r.packages(providers)
	if err != nil {
		return
	}
	r.fillsMu.Lock()
	defer r.fillsMu.Unlock()
	if r.fills == nil {
		r.fills = map[fillKey][sha256.Size]byte{}
	}
	if _, ok := r.fills[k]; !ok && len(r.fills) >= maxFills {
		for old := range r.fills {
			delete(r.fills, old)
			break
		}
	}
	r.fills[k] = got
}

// forget drops every Fill that returned lock. A run's init that fails may
// have found a package whose content no longer matches its hashes, which
// filled does not read, and only a whole Fill repairs that.
func (r *Runner) forget(lock []byte) {
	sum := sha256.Sum256(lock)
	r.fillsMu.Lock()
	defer r.fillsMu.Unlock()
	maps.DeleteFunc(r.fills, func(k fillKey, _ [sha256.Size]byte) bool { return k.lock == sum })
}

// packageDir is where tofu keeps p's package for this platform in cache.
func packageDir(cache string, p Provider) string {
	return filepath.Join(cache, filepath.FromSlash(p.Source), p.Version, runtime.GOOS+"_"+runtime.GOARCH)
}

// packages is a digest of the name, mode, size, and modification time of
// every file of the packages of providers in the cache. It opens no file,
// and a package that is not there is an error.
func (r *Runner) packages(providers []Provider) (sum [sha256.Size]byte, err error) {
	h := sha256.New()
	for _, p := range providers {
		err := filepath.WalkDir(packageDir(r.opts.PluginCache, p), func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%q %v %d %d\n", name, info.Mode(), info.Size(), info.ModTime().UnixNano())
			return nil
		})
		if err != nil {
			return sum, err
		}
	}
	return [sha256.Size]byte(h.Sum(nil)), nil
}

// recordHashes reads the lock file that Fill's init wrote, keeps the hashes
// it recorded for providers[i] of each i in unhashed, and returns the lock
// file of providers with them.
func (r *Runner) recordHashes(sc *scratch, providers []Provider, unhashed []int) ([]byte, error) {
	written, err := sc.read(LockFile, r.opts.MaxOutput)
	if err != nil {
		return nil, err
	}
	got, err := LockedProviders(written)
	if err != nil {
		return nil, fmt.Errorf("tofu init wrote a lock file writ cannot read: %w", err)
	}
	same := slices.EqualFunc(got, providers, func(a, b Provider) bool { return a.Source == b.Source && a.Version == b.Version })
	if !same {
		return nil, fmt.Errorf("tofu init wrote a lock file that pins other providers or versions than the one it was given")
	}
	for _, i := range unhashed {
		if len(got[i].Hashes) == 0 {
			return nil, fmt.Errorf("tofu init recorded no hashes of provider %s %s", got[i].Source, got[i].Version)
		}
	}
	for _, i := range unhashed {
		providers[i].Hashes = got[i].Hashes
	}
	text, err := formatLock(providers)
	if err != nil {
		return nil, err
	}
	if r.hashes == nil {
		r.hashes = map[string][]string{}
	}
	for _, i := range unhashed {
		r.hashes[got[i].Source+" "+got[i].Version] = got[i].Hashes
	}
	return text, nil
}

// shareCache makes every directory and file of the plugin cache readable
// by every user and writable only by its owner. It follows no symbolic
// link.
func shareCache(dir string) error {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		want := perm &^ 0o022
		switch {
		case info.IsDir():
			want |= 0o555
		case info.Mode().IsRegular():
			want |= 0o444
			if perm&0o100 != 0 {
				want |= 0o111
			}
		default:
			return nil
		}
		if want == perm {
			return nil
		}
		return os.Chmod(p, want)
	})
	if err != nil {
		return fmt.Errorf("tofu: share the plugin cache with the runs: %w", err)
	}
	return nil
}
