package query

import (
	"testing"

	"github.com/codesage/codesage/internal/graph"
	"github.com/codesage/codesage/internal/symtab"
)

func buildGraph(t *testing.T) *graph.Graph {
	t.Helper()
	g := graph.New()
	add := func(name string, line int, exported bool) {
		g.AddSymbol(&symtab.Symbol{
			ID:       symtab.NewID("a.go", line, name),
			Name:     name,
			Kind:     symtab.KindFunc,
			Lang:     "go",
			File:     "a.go",
			Line:     line,
			Exported: exported,
		})
	}
	add("ParseHeaders", 1, true)
	add("parseHeader", 2, false)
	add("Render", 3, true)
	add("Graph", 4, true)
	add("GraphQL", 5, true)
	return g
}

func TestRun(t *testing.T) {
	g := buildGraph(t)
	res := Run(g, Query{Text: "ParseHeaders", Limit: 5})
	if res.Total == 0 {
		t.Fatal("no hits")
	}
	if res.Hits[0].Name != "ParseHeaders" {
		t.Errorf("top hit = %s", res.Hits[0].Name)
	}
	if res.Query != "ParseHeaders" || res.Duration == "" {
		t.Error("result metadata")
	}
}

func TestRunLangFilter(t *testing.T) {
	g := buildGraph(t)
	res := Run(g, Query{Text: "Parse", Limit: 10, Lang: "python"})
	if res.Total != 0 {
		t.Errorf("python filter must drop go hits: %+v", res.Hits)
	}
	res2 := Run(g, Query{Text: "Parse", Limit: 10, Lang: "go"})
	if res2.Total == 0 {
		t.Error("go filter must keep hits")
	}
}

func TestSuggestions(t *testing.T) {
	g := buildGraph(t)
	got := Suggestions(g, "par", 5)
	if len(got) == 0 {
		t.Fatal("no suggestions")
	}
	// exported first
	if got[0] != "ParseHeaders" {
		t.Errorf("exported must rank first: %v", got)
	}
	if !contains(got, "parseHeader") {
		t.Errorf("case-insensitive prefix: %v", got)
	}
	// limit respected
	if len(Suggestions(g, "p", 1)) != 1 {
		t.Error("limit must be honored")
	}
	// empty needle
	if len(Suggestions(g, "zzzz", 5)) != 0 {
		t.Error("no matches must return empty")
	}
}

func TestSuggestionsLimitDefault(t *testing.T) {
	g := buildGraph(t)
	if got := Suggestions(g, "p", 0); len(got) > 15 {
		t.Errorf("default limit: %d", len(got))
	}
}

func TestLanguages(t *testing.T) {
	g := buildGraph(t)
	langs := Languages(g)
	if len(langs) != 1 || langs[0] != "go" {
		t.Errorf("Languages = %v", langs)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
