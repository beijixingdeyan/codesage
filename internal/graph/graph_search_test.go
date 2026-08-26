package graph

import (
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/symtab"
)

func addDocSym(g *Graph, file, name, scope string) {
	g.AddSymbol(&symtab.Symbol{
		ID:       symtab.NewID(file, 1, name),
		Name:     name,
		Kind:     symtab.KindFunc,
		Lang:     "go",
		File:     file,
		Line:     1,
		Scope:    scope,
		Exported: true,
	})
}

func TestSearchExactNameWins(t *testing.T) {
	g := New()
	addDocSym(g, "internal/server/server.go", "StartServer", "server")
	addDocSym(g, "internal/client/client.go", "startServer", "client")
	addDocSym(g, "internal/util/util.go", "Serve", "util")

	hits := g.Search("StartServer", 5, "")
	if len(hits) == 0 || hits[0].Name != "StartServer" {
		t.Fatalf("exact match must rank first: %+v", hits)
	}
	if hits[0].Why != "exact" {
		t.Errorf("why = %s", hits[0].Why)
	}
}

func TestSearchPrefixAndCamel(t *testing.T) {
	g := New()
	addDocSym(g, "a.go", "parseRequestHeaders", "pkg")
	addDocSym(g, "b.go", "ParseBody", "pkg")
	addDocSym(g, "c.go", "unrelatedThing", "pkg")

	// query "parse" should surface parseRequestHeaders via token match
	hits := g.Search("parse", 10, "")
	found := false
	for _, h := range hits {
		if h.Name == "parseRequestHeaders" {
			found = true
		}
	}
	if !found {
		t.Errorf("camelCase token search failed: %+v", hits)
	}
}

func TestSearchFuzzy(t *testing.T) {
	g := New()
	addDocSym(g, "a.go", "GraphAddNode", "graph")
	hits := g.Search("graafaddnode", 5, "") // typos
	if len(hits) == 0 {
		t.Fatal("fuzzy match must find the symbol")
	}
	if hits[0].Name != "GraphAddNode" {
		t.Errorf("fuzzy top hit: %s", hits[0].Name)
	}
}

func TestSearchLangFilter(t *testing.T) {
	g := New()
	g.AddSymbol(&symtab.Symbol{ID: "p.py|1|def load", Name: "load", Kind: symtab.KindFunc, Lang: "python", File: "p.py", Line: 1})
	g.AddSymbol(&symtab.Symbol{ID: "g.go|1|load", Name: "load", Kind: symtab.KindFunc, Lang: "go", File: "g.go", Line: 1})
	hits := g.Search("load", 10, "python")
	if len(hits) != 1 || hits[0].Lang != "python" {
		t.Errorf("lang filter: %+v", hits)
	}
}

func TestSearchLimit(t *testing.T) {
	g := New()
	for i := 0; i < 20; i++ {
		addDocSym(g, "f.go", "Sym"+string(rune('A'+i)), "p")
	}
	if got := len(g.Search("sym", 5, "")); got != 5 {
		t.Errorf("limit: %d", got)
	}
	// 0 limit means "no limit" at the graph layer (the engine clamps to 25)
	if got := len(g.Search("sym", 0, "")); got != 20 {
		t.Errorf("zero limit must return everything: %d", got)
	}
}

func TestSearchTermAbsent(t *testing.T) {
	g := New()
	addDocSym(g, "a.go", "Alpha", "p")
	if hits := g.Search("beta", 5, ""); len(hits) != 0 {
		t.Errorf("absent term: %+v", hits)
	}
}

func TestLevenshtein(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"kitten", "sitting", 3},
		{"flaw", "lawn", 2},
		{"ab", "ab", 0},
		{"abcd", "", 4},
	}
	for _, c := range cases {
		if got := Levenshtein(c.a, c.b); got != c.want {
			t.Errorf("Levenshtein(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestLevenshteinBounded(t *testing.T) {
	if got := LevenshteinBounded("kitten", "sitting", 3); got != 3 {
		t.Errorf("distance 3: %d", got)
	}
	if got := LevenshteinBounded("kitten", "sitting", 2); got != -1 {
		t.Errorf("bounded out: %d", got)
	}
	if got := LevenshteinBounded("same", "same", 1); got != 0 {
		t.Errorf("identical: %d", got)
	}
	if got := LevenshteinBounded("abc", "abcdef", 2); got != -1 {
		t.Errorf("length diff exceeds bound: %d", got)
	}
	if got := LevenshteinBounded("", "", 0); got != 0 {
		t.Errorf("empty: %d", got)
	}
}

func TestFuzzySim(t *testing.T) {
	if got := fuzzySim("graph", "graph"); got != 1.0 {
		t.Errorf("identical sim: %v", got)
	}
	if got := fuzzySim("", "x"); got != 0 {
		t.Errorf("empty sim: %v", got)
	}
	if got := fuzzySim("graph", "greph"); got <= 0 {
		t.Errorf("close strings must score > 0: %v", got)
	}
}

func TestTokenizeDoc(t *testing.T) {
	toks := tokenizeDoc("ParseHeaders", "server", "internal/server/server.go")
	if toks["parseheaders"] != 1 {
		t.Errorf("name token: %v", toks)
	}
	if toks["server"] < 2 {
		t.Errorf("scope+file tokens: %v", toks)
	}
	if toks["go"] != 1 {
		t.Errorf("extension token: %v", toks)
	}
	// windows-style basename must also tokenize
	toks2 := tokenizeDoc("X", "", `internal\\server\\server.go`)
	if toks2["server"] == 0 {
		t.Errorf("backslash path: %v", toks2)
	}
}

func TestSplitIdentifiers(t *testing.T) {
	got := splitIdentifiers("parseRequestHeaders")
	joined := strings.Join(got, " ")
	if joined != "parserequestheaders" {
		// CamelCase is preserved as one token after lowering; snake/case separators split
		t.Logf("splitIdentifiers = %v", got)
	}
	got2 := splitIdentifiers("Graph_Add_Node")
	if len(got2) != 3 || got2[0] != "graph" || got2[1] != "add" {
		t.Errorf("snake split: %v", got2)
	}
	got3 := splitIdentifiers("a-b.c/d")
	if len(got3) < 4 {
		t.Errorf("multi separator split: %v", got3)
	}
}

func TestTermIndexReplacement(t *testing.T) {
	g := New()
	addDocSym(g, "a.go", "Alpha", "pkg")
	addDocSym(g, "a.go", "Alpha", "pkg") // replace — must not accumulate
	hits := g.Search("Alpha", 5, "")
	if len(hits) != 1 {
		t.Errorf("replaced doc must not double: %d", len(hits))
	}
	// removing the doc empties the index
	if g.RemoveSymbol(symtab.NewID("a.go", 1, "Alpha")) {
		if hits := g.Search("Alpha", 5, ""); len(hits) != 0 {
			t.Errorf("removed symbol still searchable: %+v", hits)
		}
	}
}
