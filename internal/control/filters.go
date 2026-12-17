package control

import "strings"

// likeContains escapes LIKE wildcards in s and wraps it in %...% for a
// case-insensitive substring check with ESCAPE '!'.
func likeContains(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return "%" + r.Replace(strings.ToLower(s)) + "%"
}

// PlanOwner filters plans to those a viewer started, opened the merge
// request for, or merged. Empty Person matches nothing.
type PlanOwner struct {
	Person string
	// ForgeUserID is the viewer's stable user ID on the forge(s) whose
	// issuer identity matches Person, "" when Person names no forge user.
	ForgeUserID string
	// ForgeHostRegexes match lower(merge_info.forge_url) for each
	// configured issuer host sharing Person's identity.
	ForgeHostRegexes []string
}

func (s *Store) planOwnerWhere(o *PlanOwner) (string, []any) {
	if o == nil || o.Person == "" {
		return "1 = 0", nil
	}
	if o.ForgeUserID == "" || len(o.ForgeHostRegexes) == 0 {
		return "p.author_person = ?", []any{o.Person}
	}
	var userID, authorUserID, forgeURL string
	if s.db.Postgres() {
		userID = "COALESCE(p.merge_info::jsonb ->> 'user_id', '')"
		authorUserID = "COALESCE(p.merge_info::jsonb ->> 'author_user_id', '')"
		forgeURL = "lower(COALESCE(p.merge_info::jsonb ->> 'forge_url', ''))"
	} else {
		userID = "COALESCE(json_extract(p.merge_info, '$.user_id'), '')"
		authorUserID = "COALESCE(json_extract(p.merge_info, '$.author_user_id'), '')"
		forgeURL = "lower(COALESCE(json_extract(p.merge_info, '$.forge_url'), ''))"
	}
	hosts := make([]string, len(o.ForgeHostRegexes))
	args := make([]any, 0, 3+len(o.ForgeHostRegexes))
	args = append(args, o.Person, o.ForgeUserID, o.ForgeUserID)
	for i, re := range o.ForgeHostRegexes {
		hosts[i] = s.db.Matches(forgeURL)
		args = append(args, re)
	}
	cond := "(p.author_person = ? OR ((" + userID + " = ? OR " + authorUserID + " = ?) AND (" + strings.Join(hosts, " OR ") + ")))"
	return cond, args
}
