package server

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// overviewKept is the longest an overview is used again. A write ends
	// it sooner; this bounds how late a failed run leaves the last day and
	// a plan that expires soon shows as an alert.
	overviewKept = time.Minute
	// maxOverviews bounds the sets of teams whose overviews are kept.
	maxOverviews = 64
)

// overviews keeps the last overview of each set of teams, since the
// sidebar of every page reads one. What a caller may read follows from
// its teams alone, and the config that says so never changes while writ
// serve runs.
type overviews struct {
	mu      sync.Mutex
	byTeams map[string]*overviewKeeper
}

// overviewKeeper is the overview of one set of teams. Whoever put a token
// in turn reads and sets the rest.
type overviewKeeper struct {
	turn chan struct{}
	doc  *OverviewDoc
	// changes is the store's count from before doc was read, and until is
	// when doc is no longer right even if nothing changes.
	changes int64
	until   time.Time
}

func (o *overviews) keeper(teams []string) *overviewKeeper {
	teams = slices.Clone(teams)
	slices.Sort(teams)
	key := strings.Join(slices.Compact(teams), "\x00")
	o.mu.Lock()
	defer o.mu.Unlock()
	k := o.byTeams[key]
	if k == nil {
		if o.byTeams == nil || len(o.byTeams) >= maxOverviews {
			o.byTeams = map[string]*overviewKeeper{}
		}
		k = &overviewKeeper{turn: make(chan struct{}, 1)}
		o.byTeams[key] = k
	}
	return k
}

// overviewOf is the overview of teams. It holds every write that returned
// before the call: the kept one when nothing changed since it was read,
// and otherwise a new one, which callers that wait for it share. The
// caller must not change it.
func (s *Server) overviewOf(ctx context.Context, teams []string) (*OverviewDoc, error) {
	asked := s.store.Changes()
	k := s.overviews.keeper(teams)
	select {
	case k.turn <- struct{}{}:
		defer func() { <-k.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	now := s.now()
	if k.doc != nil && k.changes >= asked && now.Before(k.until) {
		return k.doc, nil
	}
	changes := s.store.Changes()
	doc, until, err := s.readOverview(ctx, teams)
	if err != nil {
		return nil, err
	}
	if last := now.Add(overviewKept); until.IsZero() || until.After(last) {
		until = last
	}
	k.doc, k.changes, k.until = doc, changes, until
	return doc, nil
}

// seenBy is d with the plans of viewer marked as theirs.
func (d *OverviewDoc) seenBy(viewer string) OverviewDoc {
	doc := *d
	live := func(plans []LivePlan) []LivePlan {
		plans = slices.Clone(plans)
		for i := range plans {
			plans[i].Plan.Yours = isYours(plans[i].Plan.people, viewer)
		}
		return plans
	}
	doc.Applying, doc.Planning = live(d.Applying), live(d.Planning)
	doc.Pending = slices.Clone(d.Pending)
	for i := range doc.Pending {
		doc.Pending[i].Yours = isYours(doc.Pending[i].people, viewer)
	}
	return doc
}
