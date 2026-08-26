package graph

import (
	"fmt"
	"testing"

	"github.com/codesage/codesage/internal/symtab"
)

func benchGraph(b *testing.B, n int) *Graph {
	g := New()
	for i := 0; i < n; i++ {
		g.AddSymbol(&symtab.Symbol{
			ID:   symtab.NewID("f.go", i+1, fmt.Sprintf("fn%d", i)),
			Name: fmt.Sprintf("fn%d", i),
			Kind: symtab.KindFunc,
			Lang: symtab.Lang("go"),
			File: "f.go",
			Line: i + 1,
		})
	}
	return g
}

func BenchmarkAddSymbol(b *testing.B) {
	g := New()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.AddSymbol(&symtab.Symbol{
			ID:   symtab.NewID("f.go", i+1, fmt.Sprintf("fn%d", i)),
			Name: fmt.Sprintf("fn%d", i),
			Kind: symtab.KindFunc,
			Lang: symtab.Lang("go"),
			File: "f.go",
			Line: i + 1,
		})
	}
}

func BenchmarkResolvePending(b *testing.B) {
	g := benchGraph(b, 200)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.ResolvePending()
	}
}

func BenchmarkSearchExact(b *testing.B) {
	g := benchGraph(b, 2000)
	// seed the term index with one walk
	g.Search("fn100", 10, "")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := g.Search("fn100", 10, ""); len(got) == 0 {
			b.Fatal("no hit")
		}
	}
}

func BenchmarkCallersDeep(b *testing.B) {
	g := New()
	// chain: fn0 → fn1 → ... → fn299
	for i := 0; i < 300; i++ {
		sym := &symtab.Symbol{
			ID:   symtab.NewID("f.go", i+1, fmt.Sprintf("fn%d", i)),
			Name: fmt.Sprintf("fn%d", i),
			Kind: symtab.KindFunc,
			Lang: symtab.Lang("go"),
			File: "f.go",
			Line: i + 1,
		}
		if i < 299 {
			sym.Refs = []symtab.Ref{{Kind: symtab.RefCall, To: "fn" + fmt.Sprint(i+1)}}
		}
		g.AddSymbol(sym)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := g.Callers(symtab.NewID("f.go", 300, "fn299"), 5); len(got) == 0 {
			b.Fatal("no callers")
		}
	}
}
