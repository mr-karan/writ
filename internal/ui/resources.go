package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// resourceCategory is a category of a stack's resources. Key names its
// color (cat-KEY) and its icon in the sprite (i-KEY).
type resourceCategory struct{ Key, Name string }

// resourceCategories are the categories in the order a tie of counts
// takes. Other, which no rule names, is always last.
var resourceCategories = []resourceCategory{
	{"net", "Networking"}, {"cmp", "Compute"}, {"sto", "Storage"}, {"db", "Database"},
	{"iam", "IAM"}, {"dns", "DNS"}, {"cert", "Certificates"}, {"nomad", "Nomad"},
	{"mon", "Monitoring"}, {"msg", "Messaging"}, {"cfg", "Config"}, {"other", "Other"},
}

// resourceRule sorts a resource type into a category and a sub-group by
// its longest matching prefix. Group is "" in a category of one group.
type resourceRule struct{ Prefix, Category, Group string }

// resourceRules are the prefixes of the types, in the order of the
// sub-groups of each category. The longest prefix that a type starts
// with wins: aws_route53_zone is DNS though aws_route is VPC.
var resourceRules = rules(
	"net", "Load balancers", "aws_lb aws_alb aws_elb",
	"net", "Security groups", "aws_security_group aws_vpc_security_group_",
	"net", "VPC", "aws_vpc aws_subnet aws_route aws_internet_gateway aws_nat_gateway aws_eip aws_network_ aws_ec2_transit_gateway",
	"net", "CDN", "aws_cloudfront_ cloudflare_",
	"cmp", "Instances", "aws_instance aws_launch_template aws_autoscaling_ aws_ami aws_key_pair aws_placement_group",
	"cmp", "Functions", "aws_lambda_",
	"cmp", "Containers", "aws_ecs_ aws_ecr_ aws_eks_",
	"sto", "Buckets", "aws_s3_",
	"sto", "Volumes", "aws_ebs_ aws_volume_attachment aws_efs_",
	"db", "", "aws_db_ aws_rds_ aws_dynamodb_ aws_elasticache_ postgresql_ mysql_",
	"iam", "Roles", "aws_iam_role aws_iam_instance_profile",
	"iam", "Policies", "aws_iam_policy aws_iam_role_policy aws_iam_group_policy aws_iam_user_policy",
	"iam", "Users and groups", "aws_iam_user aws_iam_group aws_iam_access_key",
	"iam", "Other", "aws_iam_ aws_kms_",
	"dns", "", "aws_route53_ dns_",
	"cert", "", "aws_acm_ tls_ acme_",
	"nomad", "", "nomad_ consul_ vault_",
	"mon", "", "aws_cloudwatch_ aws_sns_topic_subscription grafana_",
	"msg", "", "aws_sqs_ aws_sns_ aws_kinesis_ aws_msk_",
	"cfg", "", "aws_ssm_ aws_secretsmanager_ random_ local_ null_ time_ terraform_data",
)

// rules reads triples of category, group, and prefixes split by spaces.
func rules(spec ...string) []resourceRule {
	var out []resourceRule
	for i := 0; i+2 < len(spec); i += 3 {
		for _, p := range strings.Fields(spec[i+2]) {
			out = append(out, resourceRule{Prefix: p, Category: spec[i], Group: spec[i+1]})
		}
	}
	return out
}

// ruleOf is the rule of the longest prefix typ starts with, and false
// when none does.
func ruleOf(typ string) (resourceRule, bool) {
	var best resourceRule
	for _, r := range resourceRules {
		if strings.HasPrefix(typ, r.Prefix) && len(r.Prefix) > len(best.Prefix) {
			best = r
		}
	}
	return best, best.Prefix != ""
}

// resourceRow is one resource of the index as the resources view shows it.
type resourceRow struct {
	server.IndexResource
	// Module is "root", or the module path, such as "module.a.module.b".
	Module string
	// Label is the type in words, without its provider prefix.
	Label string
	// Prefix is the part of Address before Name: the module path and the
	// type. Name is the resource's name and key, or the whole address
	// when it does not hold its type.
	Prefix, Name string
	// Short is the row's ID line: the name an ARN ends with when the ID
	// is that ARN, else the ID.
	Short string
	// Grouped is set in a view of sub-groups, whose rows show only Name.
	Grouped bool
	// ShowModule is set when the row shows its module as a chip: off the
	// root, and in a view that does not group by module.
	ShowModule bool
	// Drift is "", "outside", or "code": what the last drift check found
	// of the resource. outside wins over code. DriftHref links the drift
	// view when Drift is set.
	Drift, DriftHref string
	// StateHref links the page of the resource's attributes, for a stack
	// whose state is on writ serve's http backend.
	StateHref string
}

type resourceSub struct {
	// Name is "" when the group has one sub-group.
	Name  string
	Count figure
	Rows  []resourceRow
}

// resourceGroup is a card of the view: a category, a module, or for the
// flat view the one card of every row, whose Name is "".
type resourceGroup struct {
	resourceCategory
	// ID is the card's anchor, which the strip links. Module reports a
	// group of one module, whose Name is the module path.
	ID     string
	Module bool
	Count  figure
	// StartPage is the 1-based page where this category begins in the
	// service view, set on items of Strip.
	StartPage int
	Subs      []resourceSub
	Open      bool
}

// resourcesView is the resources view of a stack: the strip of
// categories, and the groups of the rows that match the filter.
type resourcesView struct {
	// Total counts the resources of the index, Shown those that match the
	// filter, and Marked those the last drift check names.
	Total, Shown, Marked figure
	Query                string
	// GroupBy is service, module, or flat.
	GroupBy string
	// Page and Pages are the 1-based page number and total pages of
	// matching resources, paged at resourcesPerPage.
	Page, Pages int
	// Strip is every category with a row shown, by count, with no Subs.
	Strip  []resourceGroup
	Groups []resourceGroup
}

// driftOutside is the kind of a drift change made outside OpenTofu, which
// marks a row over a change the code would make.
const driftOutside = "outside"

// openUpTo is how many resources a stack lists with its groups open.
const openUpTo = 60

// resourcesPerPage bounds the resources one stack page lists. The strip,
// search, grouping, and counts cover the whole matching set.
const resourcesPerPage = 200

// groupResources sorts the resources rs of a stack into the groups of by,
// keeping those whose address, type, or ID holds query, case folded, and
// returns the first page.
func groupResources(rs []server.IndexResource, check *server.DriftCheckInfo, query, by string) resourcesView {
	return groupResourcesPage(rs, check, query, by, 1)
}

// groupResourcesPage sorts the resources rs of a stack into the groups of
// by, keeping those whose address, type, or ID holds query, case folded,
// and returns pageNo (clamped to 1..Pages) of resourcesPerPage rows while
// keeping strip, grouping, and counts over the whole matching set.
func groupResourcesPage(rs []server.IndexResource, check *server.DriftCheckInfo, query, by string, pageNo int) resourcesView {
	drift := map[string]string{}
	if check != nil {
		for _, c := range check.Changes {
			if drift[c.Address] != driftOutside {
				drift[c.Address] = c.Kind
			}
		}
	}
	query = strings.TrimSpace(query)
	v := resourcesView{Total: exact(len(rs)), Query: query, GroupBy: by}
	q := strings.ToLower(query)
	var rows []resourceRow
	marked := 0
	for _, r := range rs {
		row := resourceRow{IndexResource: r, Module: moduleOf(r.Address), Label: labelOf(r.Type), Short: shortID(r), Grouped: by != "flat", Drift: drift[r.Address]}
		row.Prefix, row.Name = splitAddress(r.Address, row.Module, r.Type)
		row.ShowModule = row.Module != "root" && by != "module"
		if row.Drift != "" {
			marked++
		}
		if q == "" || strings.Contains(strings.ToLower(r.Address), q) || strings.Contains(strings.ToLower(r.Type), q) || strings.Contains(strings.ToLower(r.ID), q) {
			rows = append(rows, row)
		}
	}
	slices.SortStableFunc(rows, func(a, b resourceRow) int { return strings.Compare(a.Address, b.Address) })
	v.Shown, v.Marked = exact(len(rows)), exact(marked)
	v.Pages = max(1, (len(rows)+resourcesPerPage-1)/resourcesPerPage)
	v.Page = min(max(pageNo, 1), v.Pages)
	open := len(rs) <= openUpTo || query != ""

	byCat := map[string][]resourceRow{}
	for _, r := range rows {
		rule, _ := ruleOf(r.Type)
		byCat[cmp.Or(rule.Category, "other")] = append(byCat[cmp.Or(rule.Category, "other")], r)
	}
	for _, c := range resourceCategories {
		if n := len(byCat[c.Key]); n > 0 {
			v.Strip = append(v.Strip, resourceGroup{resourceCategory: c, ID: "cat-" + c.Key, Count: exact(n)})
		}
	}
	slices.SortStableFunc(v.Strip, func(a, b resourceGroup) int {
		if (a.Key == "other") != (b.Key == "other") {
			if a.Key == "other" {
				return 1
			}
			return -1
		}
		return b.Count.N - a.Count.N
	})
	catOffset := 0
	for i := range v.Strip {
		v.Strip[i].StartPage = catOffset/resourcesPerPage + 1
		catOffset += v.Strip[i].Count.N
	}

	var allGroups []resourceGroup
	switch by {
	case "module":
		mods := map[string][]resourceRow{}
		var names []string
		for _, r := range rows {
			if mods[r.Module] == nil {
				names = append(names, r.Module)
			}
			mods[r.Module] = append(mods[r.Module], r)
		}
		slices.SortFunc(names, func(a, b string) int {
			if (a == "root") != (b == "root") {
				if a == "root" {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		for i, m := range names {
			n := exact(len(mods[m]))
			allGroups = append(allGroups, resourceGroup{resourceCategory: resourceCategory{Key: "other", Name: m}, ID: "mod-" + strconv.Itoa(i), Module: true, Count: n, Subs: []resourceSub{{Count: n, Rows: mods[m]}}, Open: open})
		}
	case "flat":
		if len(rows) > 0 {
			n := exact(len(rows))
			allGroups = []resourceGroup{{Count: n, Subs: []resourceSub{{Count: n, Rows: rows}}, Open: true}}
		}
	default:
		for _, s := range v.Strip {
			g := s
			g.Open = open
			subs := map[string]int{}
			for _, rule := range resourceRules {
				if _, ok := subs[rule.Group]; !ok && rule.Category == g.Key {
					subs[rule.Group] = len(g.Subs)
					g.Subs = append(g.Subs, resourceSub{Name: rule.Group})
				}
			}
			if g.Key == "other" {
				g.Subs = []resourceSub{{}}
				subs[""] = 0
			}
			for _, r := range byCat[g.Key] {
				rule, _ := ruleOf(r.Type)
				g.Subs[subs[rule.Group]].Rows = append(g.Subs[subs[rule.Group]].Rows, r)
			}
			g.Subs = slices.DeleteFunc(g.Subs, func(s resourceSub) bool { return len(s.Rows) == 0 })
			for i := range g.Subs {
				g.Subs[i].Count = exact(len(g.Subs[i].Rows))
			}
			if len(g.Subs) == 1 {
				g.Subs[0].Name = ""
			}
			allGroups = append(allGroups, g)
		}
	}
	v.Groups = sliceResourceGroups(allGroups, (v.Page-1)*resourcesPerPage, min(v.Page*resourcesPerPage, len(rows)))
	return v
}

// sliceResourceGroups keeps only the rows in [start, end) across groups
// while retaining each group's and sub-group's whole-set Count.
func sliceResourceGroups(groups []resourceGroup, start, end int) []resourceGroup {
	if start >= end {
		return nil
	}
	var out []resourceGroup
	pos := 0
	for _, g := range groups {
		var kept []resourceSub
		for _, sub := range g.Subs {
			subStart, subEnd := pos, pos+len(sub.Rows)
			pos = subEnd
			lo, hi := max(start, subStart), min(end, subEnd)
			if lo < hi {
				kept = append(kept, resourceSub{
					Name:  sub.Name,
					Count: sub.Count,
					Rows:  sub.Rows[lo-subStart : hi-subStart],
				})
			}
		}
		if len(kept) > 0 {
			g.Subs = kept
			out = append(out, g)
		}
	}
	return out
}

// moduleOf is the module of an address: the address up to its last
// module.NAME segment, an index such as ["a.b"] included, or "root".
func moduleOf(addr string) string {
	end := 0
	for rest := addr; strings.HasPrefix(rest, "module."); {
		i := len("module.")
		for i < len(rest) && rest[i] != '.' && rest[i] != '[' {
			i++
		}
		if i < len(rest) && rest[i] == '[' {
			i = indexEnd(rest, i)
		}
		if i >= len(rest) || rest[i] != '.' {
			break
		}
		end += i
		rest = rest[i+1:]
		end++
	}
	if end == 0 {
		return "root"
	}
	return addr[:end-1]
}

// indexEnd is the position after the index that opens at s[i], '[', or
// len(s) when it does not close. A key in quotes may hold ']' and '.'.
func indexEnd(s string, i int) int {
	quoted := false
	for i++; i < len(s); i++ {
		switch {
		case quoted && s[i] == '\\':
			i++
		case s[i] == '"':
			quoted = !quoted
		case !quoted && s[i] == ']':
			return i + 1
		}
	}
	return len(s)
}

// splitAddress splits the address of a resource of type typ in module
// into its module and type, and its name and key. An address that does
// not hold its type where it should is all name.
func splitAddress(addr, module, typ string) (prefix, name string) {
	rest := addr
	if module != "root" {
		rest = strings.TrimPrefix(addr[len(module):], ".")
	}
	head := typ + "."
	if strings.HasPrefix(rest, "data.") {
		head = "data." + head
	}
	if typ == "" || !strings.HasPrefix(rest, head) || len(rest) == len(head) {
		return "", addr
	}
	cut := len(addr) - len(rest) + len(head)
	return addr[:cut], addr[cut:]
}

// shortID is the ID a row shows: when the ID is an ARN, the name the ARN
// ends with, else the ID.
func shortID(r server.IndexResource) string {
	if r.ID == r.ARN || r.ARN == "" {
		if name := arnName(r.ID); name != "" {
			return name
		}
	}
	return r.ID
}

// arnName is the last part of an ARN's resource that is not a generated
// hex id, such as acme-uat of loadbalancer/app/acme-uat/5c1e0a7d93b2f4e1,
// or "" when s is not an ARN. A resource whose only other part is its
// kind, such as certificate/0a1b2c3d, keeps its id.
func arnName(s string) string {
	parts := strings.SplitN(s, ":", 6)
	if len(parts) < 6 || parts[0] != "arn" {
		return ""
	}
	segs := strings.FieldsFunc(parts[5], func(r rune) bool { return r == '/' || r == ':' })
	if len(segs) == 0 {
		return ""
	}
	end := len(segs)
	for end > 1 && hexID(segs[end-1]) {
		end--
	}
	if end == 1 && len(segs) > 1 {
		end = len(segs)
	}
	return segs[end-1]
}

// hexID reports whether s looks generated: four or more lowercase hex
// digits, at least one a digit.
func hexID(s string) bool {
	digit := false
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			digit = true
		case c < 'a' || c > 'f':
			return false
		}
	}
	return digit && len(s) >= 4
}

// Where is the resource's region: the index's, or the one its ARN names.
func (r resourceRow) Where() string {
	if r.Region != "" {
		return r.Region
	}
	for _, s := range []string{r.ARN, r.ID} {
		if parts := strings.SplitN(s, ":", 6); len(parts) == 6 && parts[0] == "arn" && parts[3] != "" {
			return parts[3]
		}
	}
	return ""
}

// breaks splits s after each '/', ':', '.', and '[', the places a long
// address or ID may break across lines.
func breaks(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexAny(s, "/:.[")
		if i < 0 {
			return append(out, s)
		}
		out, s = append(out, s[:i+1]), s[i+1:]
	}
	return out
}

// shortProvider is a provider's source without the host of a public
// registry: hashicorp/aws.
func shortProvider(source string) string {
	for _, host := range []string{"registry.opentofu.org/", "registry.terraform.io/"} {
		if rest, ok := strings.CutPrefix(source, host); ok {
			return rest
		}
	}
	return source
}

// acronyms are the words of a type that a label writes in capitals.
var acronyms = map[string]bool{
	"iam": true, "lb": true, "alb": true, "acl": true, "ec2": true, "s3": true, "kms": true, "vpc": true,
	"eip": true, "nat": true, "ecr": true, "ssm": true, "sqs": true, "sns": true, "dns": true, "tls": true,
	"id": true, "arn": true, "csi": true, "db": true, "acm": true, "ebs": true, "efs": true, "ecs": true,
	"eks": true, "ip": true,
}

// labelOf is a type's words without its provider, an acronym in capitals
// and the first word capitalised: aws_lb_listener is "LB listener".
func labelOf(typ string) string {
	if _, rest, ok := strings.Cut(typ, "_"); ok && rest != "" {
		typ = rest
	}
	words := strings.Split(typ, "_")
	for i, w := range words {
		switch {
		case acronyms[w]:
			words[i] = strings.ToUpper(w)
		case i == 0 && w != "":
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// linkDrift sets the link to the drift view on each marked row.
// linkState links each row to the page of its attributes in the state of
// stack@env.
func (v *resourcesView) linkState(stack, env string) {
	for _, g := range v.Groups {
		for _, s := range g.Subs {
			for i := range s.Rows {
				s.Rows[i].StateHref = link("/ui/stack/resource", "stack", stack, "env", env, "address", s.Rows[i].Address)
			}
		}
	}
}

func (v *resourcesView) linkDrift(href string) {
	for _, g := range v.Groups {
		for _, s := range g.Subs {
			for i := range s.Rows {
				if s.Rows[i].Drift != "" {
					s.Rows[i].DriftHref = href
				}
			}
		}
	}
}
