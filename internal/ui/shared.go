package ui

import "github.com/mr-karan/writ/internal/server"

// maxShared bounds the shared resources one page lists.
const maxShared = 20

// sharedView is the resources of a page that another stack manages too.
// Links maps an address to the change of the page's plan, nil on a page
// with no plan.
type sharedView struct {
	Count int
	Rows  []server.SharedResource
	More  int
	Links map[string]string
	// Docs says how to leave a shared resource to one stack.
	Docs string
}

func newSharedView(rs []server.SharedResource, links map[string]string) sharedView {
	shown := rs[:min(len(rs), maxShared)]
	return sharedView{Count: len(rs), Rows: shown, More: len(rs) - len(shown), Links: links,
		Docs: docsURL + "use/plan-and-apply/#two-stacks-manage-one-resource"}
}
