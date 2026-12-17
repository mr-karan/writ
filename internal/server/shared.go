package server

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/mask"
)

// SharedResource is a resource of one stack@env that the state of another
// stack@env manages too: each undoes what the other changes, and either
// can destroy it.
type SharedResource struct {
	Address string `json:"address"`
	// With are the other owners the caller may read, and Hidden counts
	// the rest.
	With   []SharedWith `json:"with"`
	Hidden int          `json:"hidden,omitempty"`
}

// SharedWith is one other owner of a resource, and its address there.
type SharedWith struct {
	Stack   string `json:"stack"`
	Env     string `json:"env"`
	Address string `json:"address"`
}

// ownID matches the IDs that name one object of AWS across every account
// and region: a resource ID, such as sg-0a1b2c3d4e5f67890, the provider's
// hash of a security group's rule, which covers the group's ID, and a
// record of a Route 53 zone, which starts with the zone's ID.
var ownID = regexp.MustCompile(`^([a-z]+(-[a-z]+)*-[0-9a-f]{8}([0-9a-f]{9})?|sgrule-[0-9]+|Z[0-9A-Z]{9,}_.+)$`)

// objectOf names the object a resource manages, "" when its attributes do
// not tell it from another account's or cluster's. A name such as the ID
// of a Nomad policy or an IAM role is not enough: two clusters can each
// have their own. The ID stays in the key beside an ARN, because some
// types give every part of an object the object's ARN.
func objectOf(typ, arn, id string) string {
	switch {
	case strings.HasPrefix(arn, "arn:"):
	case !strings.HasPrefix(typ, "aws_"):
		return ""
	// A setting of a bucket has the bucket's name, which AWS gives once. An
	// object of a bucket has its key alone.
	case ownID.MatchString(id), strings.HasPrefix(typ, "aws_s3_bucket_") && typ != "aws_s3_bucket_object" && id != "":
		arn = ""
	default:
		return ""
	}
	return typ + "\x00" + arn + "\x00" + id
}

// sharedResources are those of rows, which stack@env manages, that the
// index of another stack@env holds too.
func (s *Server) sharedResources(ctx context.Context, viewer *principal, env, stack string, rows []control.IndexRow) ([]SharedResource, error) {
	at := map[string]int{}
	var out []SharedResource
	var ask []control.IndexRow
	for _, r := range rows {
		key := objectOf(r.Type, r.ARN, r.ID)
		if _, ok := at[key]; ok || key == "" {
			continue
		}
		at[key] = len(out)
		out = append(out, SharedResource{Address: r.Address, With: []SharedWith{}})
		ask = append(ask, r)
	}
	owned, err := s.store.IndexedElsewhere(ctx, env, stack, ask)
	if err != nil {
		return nil, err
	}
	for _, o := range owned {
		i, ok := at[objectOf(o.Type, o.ARN, o.ID)]
		switch {
		case !ok:
		case viewer != nil && s.cfg.Policy.Decide(viewer.teams, authz.Read, []string{o.Stack}, o.Env, nil).Allowed:
			out[i].With = append(out[i].With, SharedWith{Stack: o.Stack, Env: o.Env, Address: o.Address})
		default:
			out[i].Hidden++
		}
	}
	return slices.DeleteFunc(out, func(r SharedResource) bool { return len(r.With) == 0 && r.Hidden == 0 }), nil
}

// planObjects are the resources a plan would change or take over, as the
// index holds them. A forgotten one is left out: forgetting it is how a
// stack gives up a shared resource.
func planObjects(p *mask.Plan) []control.IndexRow {
	var rows []control.IndexRow
	for _, c := range p.ResourceChanges {
		kind, _, err := TofuChange(c)
		if err != nil || kind == "" || kind == "forget" {
			continue
		}
		values, ok := c.Change.Before.(map[string]any)
		if !ok {
			continue
		}
		arn, _ := values["arn"].(string)
		id, _ := values["id"].(string)
		rows = append(rows, control.IndexRow{Address: c.Address, Type: c.Type, ARN: arn, ID: id})
	}
	return rows
}
