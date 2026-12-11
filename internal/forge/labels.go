package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Label is a label Writ sets on a merge request or pull request. Color
// is six hex digits with no #.
type Label struct {
	Name, Color, Description string
}

// labelPageSize and maxLabelPages bound the labels a pull request's read
// takes: 1000.
const (
	labelPageSize = 100
	maxLabelPages = 10
)

// labelDiff is what makes have, a merge request's labels, hold want's
// labels among those that start with prefix: the labels to add, and
// those to remove. A label without prefix is never removed. With fold,
// names match whatever their case, as GitHub's do.
func labelDiff(have []string, prefix string, want []Label, fold bool) ([]Label, []string) {
	same := func(a, b string) bool { return a == b || fold && strings.EqualFold(a, b) }
	var add []Label
	for _, l := range want {
		if !slices.ContainsFunc(have, func(h string) bool { return same(h, l.Name) }) {
			add = append(add, l)
		}
	}
	var remove []string
	for _, h := range have {
		if strings.HasPrefix(h, prefix) && !slices.ContainsFunc(want, func(l Label) bool { return same(l.Name, h) }) {
			remove = append(remove, h)
		}
	}
	return add, remove
}

func checkLabels(prefix string, want []Label) error {
	if prefix == "" {
		return errors.New("labels need a prefix, so writ serve never removes a label of another")
	}
	for _, l := range want {
		if !strings.HasPrefix(l.Name, prefix) || strings.Contains(l.Name, ",") {
			return fmt.Errorf("label %q must start with %q and have no comma", l.Name, prefix)
		}
	}
	return nil
}

// SetLabels reads the merge request's labels, creates each project label
// it adds that neither the project nor its groups have, and sends what
// to add and remove in one update of the merge request.
func (g *GitLab) SetLabels(ctx context.Context, projectID string, number int64, prefix string, want []Label) error {
	if err := checkLabels(prefix, want); err != nil {
		return err
	}
	what := "label merge request " + strconv.FormatInt(number, 10)
	return g.rest.call(func(tok string) error {
		var mr struct {
			Labels []string `json:"labels"`
		}
		if _, err := g.rest.getJSON(ctx, tok, what+": read its labels", mrPath(projectID, number), nil, maxDoc, &mr); err != nil {
			return err
		}
		add, remove := labelDiff(mr.Labels, prefix, want, false)
		if len(add) == 0 && len(remove) == 0 {
			return nil
		}
		for _, l := range add {
			var out struct{}
			p := projectPath(projectID) + "/labels/" + url.PathEscape(l.Name)
			_, err := g.rest.getJSON(ctx, tok, what+": read label "+l.Name, p, url.Values{"include_ancestor_groups": {"true"}}, maxDoc, &out)
			if errors.Is(err, ErrNotFound) {
				body := map[string]string{"name": l.Name, "color": "#" + l.Color, "description": l.Description}
				_, err = g.rest.callJSON(ctx, tok, what+": create label "+l.Name, http.MethodPost, projectPath(projectID)+"/labels", nil, body, maxDoc, &out)
				// 409 is a label another call created since the read.
				if fe, ok := errors.AsType[*Error](err); ok && fe.Status == http.StatusConflict {
					err = nil
				}
			}
			if err != nil {
				return err
			}
		}
		body := map[string]string{}
		if len(add) > 0 {
			var names []string
			for _, l := range add {
				names = append(names, l.Name)
			}
			body["add_labels"] = strings.Join(names, ",")
		}
		if len(remove) > 0 {
			body["remove_labels"] = strings.Join(remove, ",")
		}
		var out struct{}
		_, err := g.rest.callJSON(ctx, tok, what+": update its labels", http.MethodPut, mrPath(projectID, number), nil, body, maxDoc, &out)
		return err
	})
}

// SetLabels reads the pull request's labels, creates each repository
// label it adds that the repository lacks, adds them in one call, and
// removes the others with prefix one call each.
func (g *GitHub) SetLabels(ctx context.Context, projectID string, number int64, prefix string, want []Label) error {
	if err := checkLabels(prefix, want); err != nil {
		return err
	}
	n := strconv.FormatInt(number, 10)
	what := "label pull request " + n
	issue := repoPath(projectID) + "/issues/" + n + "/labels"
	return g.rest.call(func(tok string) error {
		var have []string
		for page := 1; ; page++ {
			if page > maxLabelPages {
				return fmt.Errorf("%s: it has over %d labels, so writ serve did not read them all", what, labelPageSize*maxLabelPages)
			}
			var list []struct {
				Name string `json:"name"`
			}
			q := url.Values{"per_page": {strconv.Itoa(labelPageSize)}, "page": {strconv.Itoa(page)}}
			if _, err := g.rest.getJSON(ctx, tok, what+": read its labels", issue, q, maxDoc, &list); err != nil {
				return err
			}
			for _, l := range list {
				have = append(have, l.Name)
			}
			if len(list) < labelPageSize {
				break
			}
		}
		add, remove := labelDiff(have, prefix, want, true)
		var out []struct {
			Name string `json:"name"`
		}
		if len(add) > 0 {
			var names []string
			for _, l := range add {
				var label struct{}
				p := repoPath(projectID) + "/labels/" + url.PathEscape(l.Name)
				_, err := g.rest.getJSON(ctx, tok, what+": read label "+l.Name, p, nil, maxDoc, &label)
				if errors.Is(err, ErrNotFound) {
					body := map[string]string{"name": l.Name, "color": l.Color, "description": l.Description}
					_, err = g.rest.callJSON(ctx, tok, what+": create label "+l.Name, http.MethodPost, repoPath(projectID)+"/labels", nil, body, maxDoc, &label)
					// 422 is a label another call created since the read.
					if fe, ok := errors.AsType[*Error](err); ok && fe.Status == http.StatusUnprocessableEntity {
						err = nil
					}
				}
				if err != nil {
					return err
				}
				names = append(names, l.Name)
			}
			if _, err := g.rest.callJSON(ctx, tok, what+": add labels", http.MethodPost, issue, nil, map[string][]string{"labels": names}, maxDoc, &out); err != nil {
				return err
			}
		}
		for _, name := range remove {
			_, err := g.rest.callJSON(ctx, tok, what+": remove label "+name, http.MethodDelete, issue+"/"+url.PathEscape(name), nil, nil, maxDoc, &out)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		return nil
	})
}
