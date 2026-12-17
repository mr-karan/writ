package server

import (
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/oidc"
)

// planOwnerOf translates viewer's stable person ID into a SQL filter
// matching the exact rule of planIsYours: plans viewer started, or whose
// merge request viewer opened or merged on a forge sharing viewer's
// configured issuer identity.
func (s *Server) planOwnerOf(viewer string) *control.PlanOwner {
	owner := &control.PlanOwner{Person: viewer}
	identity, userID, ok := strings.Cut(viewer, "/user/")
	if !ok || identity == "" || userID == "" {
		return owner
	}
	var keys []string
	for _, issuer := range s.cfg.Issuers {
		if issuer.Identity != identity {
			continue
		}
		at := issuer.URL
		if issuer.Kind == oidc.GitHubActions {
			at = githubForgeOf(at)
		}
		if hk := hostKey(at); hk != "" && !slices.Contains(keys, hk) {
			keys = append(keys, hk)
		}
	}
	if len(keys) == 0 {
		return owner
	}
	owner.ForgeUserID = userID
	owner.ForgeHostRegexes = make([]string, len(keys))
	for i, hk := range keys {
		owner.ForgeHostRegexes[i] = forgeHostRegex(hk)
	}
	return owner
}

// forgeHostRegex builds a regex (valid in both RE2 and Postgres POSIX
// ERE) matching lower(forge_url) values whose hostKey equals hk.
func forgeHostRegex(hk string) string {
	host, port, err := net.SplitHostPort(hk)
	if err != nil {
		host, port = hk, ""
	}
	ipv6 := strings.Contains(host, ":")
	urlHost := host
	if ipv6 {
		urlHost = "[" + host + "]"
	}
	quoted := regexp.QuoteMeta(urlHost)
	dot := `\.?`
	if ipv6 {
		dot = ""
	}
	if port == "" {
		return `^(https://` + quoted + dot + `(:443)?|http://` + quoted + dot + `(:80)?)(/|$)`
	}
	return `^https?://` + quoted + dot + `:` + regexp.QuoteMeta(port) + `(/|$)`
}
