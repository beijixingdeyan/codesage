// Package query provides a thin, opinionated search layer over the graph:
// ranked hits and prefix suggestions for editors/CLI completion.
package query

import (
	"sort"
	"strings"
	"time"

	"github.com/codesage/codesage/internal/graph"
)

// Query is a search request.
type Query struct {
	Text string `json:"q"`
	// Limit caps results (0 → default 25).
	Limit int `json:"limit,omitempty"`
	// Lang filters by language, e.g. "go".
	Lang string `json:"lang,omitempty"`
	// Fuzzy enables fuzzy name matching (always on for CLI; API default on).
	Fuzzy bool `json:"fuzzy,omitempty"`
}

// Result is a completed search.
type Result struct {
	Query    string      `json:"query"`
	Duration string      `json:"duration"`
	Total    int         `json:"total"`
	Hits     []graph.Hit `json:"hits"`
}

// Run executes the query against the graph.
func Run(g *graph.Graph, q Query) Result {
	start := time.Now()
	hits := g.Search(q.Text, q.Limit, q.Lang)
	return Result{
		Query:    q.Text,
		Duration: time.Since(start).Round(time.Microsecond).String(),
		Total:    len(hits),
		Hits:     hits,
	}
}

// Suggestions returns symbol names sharing a prefix with text (case- and
// camel-insensitive), for completion menus. Cheap: scans names only.
func Suggestions(g *graph.Graph, text string, limit int) []string {
	if limit <= 0 {
		limit = 15
	}
	needle := strings.ToLower(text)
	var out []string
	// Suggest exported symbols first, then everything else.
	seen := make(map[string]bool)
	add := func(s string) {
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, s := range g.AllSymbols() {
		if !s.Exported || len(out) >= limit*4 {
			continue
		}
		if strings.HasPrefix(strings.ToLower(s.Name), needle) {
			add(s.Name)
		}
	}
	if len(out) < limit {
		for _, s := range g.AllSymbols() {
			if len(out) >= limit*2 {
				break
			}
			if s.Exported {
				continue
			}
			if strings.HasPrefix(strings.ToLower(s.Name), needle) {
				add(s.Name)
			}
		}
	}
	sort.Strings(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Languages returns the distinct languages present in the graph, sorted.
func Languages(g *graph.Graph) []string {
	st := g.Stats()
	out := make([]string, 0, len(st.Languages))
	for l := range st.Languages {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}
