package graph

import (
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/symtab"
)

func sym(id string) *symtab.Symbol {
	name := id
	parts := strings.Split(id, "|")
	if len(parts) == 3 {
		name = parts[2]
	}
	return &symtab.Symbol{
		ID:       id,
		Name:     name,
		Kind:     symtab.KindFunc,
		Lang:     "go",
		File:     "f.go",
		Line:     1,
		Exported: strings.ToUpper(name[:1]) == name[:1],
	}
}

func TestAddSymbolAndLookup(t *testing.T) {
	g := New()
	a := sym("f.go|1|Alpha")
	b := sym("f.go|2|Beta")
	g.AddSymbol(a)
	g.AddSymbol(b)

	if g.Len() != 2 {
		t.Errorf("Len = %d", g.Len())
	}
	if got, ok := g.Symbol(a.ID); !ok || got.Name != "Alpha" {
		t.Error("Symbol() by ID")
	}
	if got := g.SymbolsNamed("Alpha", false); len(got) != 1 || got[0].Name != "Alpha" {
		t.Errorf("SymbolsNamed: %+v", got)
	}
	// case-insensitive
	if got := g.SymbolsNamed("alpha", true); len(got) != 1 {
		t.Errorf("ci lookup: %d", len(got))
	}
	// exact-only lookup falls back to case-insensitive by design
	if got := g.SymbolsNamed("alpha", false); len(got) != 1 {
		t.Errorf("exact lookup falls back to ci: %d", len(got))
	}
}

func TestReplaceSymbolReindexes(t *testing.T) {
	g := New()
	x := sym("f.go|1|X")
	g.AddSymbol(x)
	g.AddSymbol(&symtab.Symbol{ // identical ID replacement
		ID: x.ID, Name: "X", Kind: symtab.KindStruct, Lang: "go", File: "f.go", Line: 1, Exported: true,
	})
	if g.Len() != 1 {
		t.Errorf("replace must not duplicate: %d", g.Len())
	}
	if got, _ := g.Symbol(x.ID); got.Kind != symtab.KindStruct {
		t.Error("replace must update the node")
	}
}

func TestRemoveSymbolAndEdges(t *testing.T) {
	g := New()
	caller := sym("a.go|1|Caller")
	callee := sym("b.go|2|Callee")
	caller.Refs = []symtab.Ref{{Kind: symtab.RefCall, To: "Callee"}}
	g.AddSymbol(callee)
	g.AddSymbol(caller)

	if got := g.Callers(callee.ID, 1); len(got) != 1 || got[0].Name != "Caller" {
		t.Errorf("callers: %+v", got)
	}
	if got := g.Callees(caller.ID, 1); len(got) != 1 || got[0].Name != "Callee" {
		t.Errorf("callees: %+v", got)
	}
	if !g.RemoveSymbol(caller.ID) {
		t.Fatal("RemoveSymbol failed")
	}
	if g.RemoveSymbol("missing") {
		t.Error("removing missing must return false")
	}
	if got := g.Callers(callee.ID, 1); len(got) != 0 {
		t.Errorf("edges must be withdrawn: %+v", got)
	}
}

func TestCallersCalleesDepth(t *testing.T) {
	g := New()
	a := sym("f.go|1|A")
	b := sym("f.go|2|B")
	c := sym("f.go|3|C")
	d := sym("f.go|4|D")
	a.Refs = []symtab.Ref{{Kind: symtab.RefCall, To: "B"}}
	b.Refs = []symtab.Ref{{Kind: symtab.RefCall, To: "C"}}
	c.Refs = []symtab.Ref{{Kind: symtab.RefCall, To: "D"}}
	for _, s := range []*symtab.Symbol{a, b, c, d} {
		g.AddSymbol(s)
	}
	// depth 1 from D: C only
	callers1 := g.Callers(d.ID, 1)
	if len(callers1) != 1 || callers1[0].Name != "C" {
		t.Errorf("depth1 callers: %+v", callers1)
	}
	// depth 2 from D: C, B
	callers2 := g.Callers(d.ID, 2)
	if len(callers2) != 2 {
		t.Errorf("depth2 callers: %+v", callers2)
	}
	// depth 3: C, B, A
	if got := g.Callers(d.ID, 3); len(got) != 3 {
		t.Errorf("depth3 callers: %+v", got)
	}
	// default depth clamps to 1
	if got := g.Callers(d.ID, 0); len(got) != 1 {
		t.Errorf("zero depth: %+v", got)
	}
}

func TestFilesAndDirs(t *testing.T) {
	g := New()
	g.AddFile(&symtab.FileInfo{Path: "a/b.go", Lang: "go", Lines: 3, Bytes: 100})
	g.AddFile(&symtab.FileInfo{Path: "a/c.go", Lang: "go", Bytes: 50})
	g.MarkDir("a")
	g.MarkDir("a/b")

	if g.FileCount() != 2 {
		t.Errorf("FileCount = %d", g.FileCount())
	}
	if got, ok := g.File("a/b.go"); !ok || got.Lines != 3 {
		t.Error("File()")
	}
	if _, ok := g.File("nope"); ok {
		t.Error("File() must miss")
	}
	if got := g.HasFile("a/c.go"); !got {
		t.Error("HasFile")
	}
	files := g.Files()
	if len(files) != 2 || files[0].Path != "a/b.go" {
		t.Errorf("Files sorted: %+v", files)
	}
	dirs := g.Dirs()
	if len(dirs) != 2 || dirs[0] != "a" {
		t.Errorf("Dirs sorted: %v", dirs)
	}
}

func TestImports(t *testing.T) {
	g := New()
	g.AddImportFile("a.go", []string{"fmt", "os", "fmt"})
	g.AddImportFile("b.go", []string{"fmt"})
	if got := g.Importers("fmt"); len(got) != 2 {
		t.Errorf("Importers(fmt): %v", got)
	}
	if got := g.Importers("os"); len(got) != 1 || got[0] != "a.go" {
		t.Errorf("Importers(os): %v", got)
	}
	// replace imports for a file
	g.AddImportFile("a.go", []string{"strings"})
	if got := g.Importers("fmt"); len(got) != 1 {
		t.Errorf("stale import must be dropped: %v", got)
	}
}

func TestRemoveFile(t *testing.T) {
	g := New()
	g.AddFile(&symtab.FileInfo{Path: "x.go", Lang: "go"})
	g.AddSymbol(&symtab.Symbol{ID: "x.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "x.go", Line: 1})
	g.AddSymbol(&symtab.Symbol{ID: "y.go|1|B", Name: "B", Kind: symtab.KindFunc, Lang: "go", File: "y.go", Line: 1})
	g.AddImportFile("x.go", []string{"fmt"})

	if n := g.RemoveFile("x.go"); n != 1 {
		t.Errorf("RemoveFile should remove 1 symbol, got %d", n)
	}
	if g.HasFile("x.go") {
		t.Error("file entry must be gone")
	}
	if len(g.Importers("fmt")) != 0 {
		t.Error("import edges must be gone")
	}
	if g.Len() != 1 {
		t.Errorf("remaining: %d", g.Len())
	}
}

func TestStats(t *testing.T) {
	g := New()
	g.AddSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1, Exported: true})
	g.AddSymbol(&symtab.Symbol{ID: "a.go|2|b", Name: "b", Kind: symtab.KindVar, Lang: "go", File: "a.go", Line: 2})
	g.AddFile(&symtab.FileInfo{Path: "a.go", Lang: "go", Lines: 2})
	st := g.Stats()
	if st.Symbols != 2 || st.Files != 1 || st.Exported != 1 || st.Directories != 0 {
		t.Errorf("stats: %+v", st)
	}
	if st.Languages["go"] != 2 {
		t.Errorf("language counts: %v", st.Languages)
	}
	if st.ByKind["func"] != 1 || st.ByKind["var"] != 1 {
		t.Errorf("kind counts: %v", st.ByKind)
	}
}

func TestDumpUnmarshalRoundTrip(t *testing.T) {
	g := New()
	g.AddSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1, Exported: true})
	g.AddSymbol(&symtab.Symbol{ID: "a.go|2|B", Name: "B", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 2})
	g.AddSymbol(&symtab.Symbol{ID: "b.go|1|Caller", Name: "Caller", Kind: symtab.KindFunc, Lang: "go", File: "b.go", Line: 1,
		Refs: []symtab.Ref{{Kind: symtab.RefCall, To: "A"}}}) // defined in a.go → cross-file edge
	g.AddFile(&symtab.FileInfo{Path: "a.go", Lang: "go", Imports: []string{"fmt"}})
	g.MarkDir("sub")

	g2 := Unmarshal(g.Marshal())
	if g2.Len() != 3 {
		t.Errorf("round trip symbols: %d", g2.Len())
	}
	if len(g2.Importers("fmt")) != 1 {
		t.Error("round trip must restore importers")
	}
	if len(g2.Dirs()) != 1 {
		t.Error("round trip must restore dirs")
	}
	if _, ok := g2.Symbol("a.go|1|A"); !ok {
		t.Error("round trip symbol lookup")
	}
	// cross-file callers survive the round trip (pending refs resolved)
	symA := g2.SymbolsNamed("A", false)
	if len(symA) == 0 {
		t.Fatal("A missing after round trip")
	}
	if callers := g2.Callers(symA[0].ID, 1); len(callers) != 1 || callers[0].Name != "Caller" {
		t.Errorf("cross-file callers after round trip: %+v", callers)
	}
}

func TestAllSymbolsSorted(t *testing.T) {
	g := New()
	g.AddSymbol(sym("z.go|9|Zed"))
	g.AddSymbol(sym("a.go|1|Aaa"))
	all := g.AllSymbols()
	if len(all) != 2 || all[0].ID != "a.go|1|Aaa" {
		t.Errorf("AllSymbols must sort by ID: %v", all)
	}
}

func TestEmptyGraphBehavior(t *testing.T) {
	g := New()
	if g.Len() != 0 || g.FileCount() != 0 {
		t.Error("empty graph")
	}
	st := g.Stats()
	if st.Symbols != 0 {
		t.Error("empty stats")
	}
	if hits := g.Search("x", 5, ""); len(hits) != 0 {
		t.Error("empty search")
	}
	if got := g.Callers("nope", 1); len(got) != 0 {
		t.Error("missing-id traversal must be empty")
	}
	if got := g.Callees("nope", 1); len(got) != 0 {
		t.Error("missing-id traversal must be empty")
	}
}
