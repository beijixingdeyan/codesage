package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func newCore(t *testing.T) *Core {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "m.go"), []byte(`package m
// Add sums.
func Add(a, b int) int { return a + b }
func sub(a, b int) int { return a - b }
`), 0o644)
	c, err := New(Options{Root: dir, SnapshotDir: filepath.Join(dir, ".state")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIndexAndQuery(t *testing.T) {
	c := newCore(t)
	st, err := c.Index(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 1 || st.Symbols == 0 {
		t.Errorf("index stats: %+v", st)
	}

	hits, err := c.Query("Add", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].Name != "Add" || hits[0].Kind != "func" {
		t.Errorf("query: %+v", hits)
	}
	if hits[0].Exported != true {
		t.Error("Add must be exported")
	}
}

func TestQueryBeforeIndex(t *testing.T) {
	c, err := New(Options{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query("x", 5); err != ErrNoIndex {
		t.Errorf("expected ErrNoIndex, got %v", err)
	}
}

func TestSymbolCallersCallees(t *testing.T) {
	c := newCore(t)
	if _, err := c.Index(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	syms := c.Symbol("sub")
	if len(syms) != 1 || syms[0].Name != "sub" || syms[0].Kind != "func" {
		t.Fatalf("symbol: %+v", syms)
	}
	// SymInfo intentionally drops the raw id; use the engine for traversal
	id := c.Engine().Graph.SymbolsNamed("sub", false)[0].ID
	if got := c.Callers(id, 1); len(got) != 0 {
		t.Errorf("callers of sub: %+v", got)
	}
	if got := c.Callees(id, 1); len(got) != 0 {
		t.Errorf("callees of sub: %+v", got)
	}
	// real graph: Add is called by nothing (no caller edges built)
	as := c.Symbol("Add")
	if len(as) == 0 {
		t.Fatal("Add symbol missing")
	}
	if got := c.Callers(c.Engine().Graph.SymbolsNamed("Add", false)[0].ID, 1); got == nil {
		t.Error("callers must be a (possibly empty) slice")
	}
}

func TestSaveAndIncremental(t *testing.T) {
	c := newCore(t)
	if _, err := c.Index(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	st, err := c.Incremental(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 1 {
		t.Errorf("incremental: %+v", st)
	}
}

func TestStatsAndEngine(t *testing.T) {
	c := newCore(t)
	if _, err := c.Index(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	st := c.Stats()
	if st.Files != 1 || st.Symbols == 0 {
		t.Errorf("stats: %+v", st)
	}
	if c.Engine() == nil {
		t.Error("Engine()")
	}
}

func TestDefaultAndOptions(t *testing.T) {
	if _, err := New(Options{}); err != nil {
		t.Errorf("New(empty) on current dir: %v", err)
	}
	if _, err := New(Options{Root: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Log("missing root tolerated (indexed lazily)")
	}
}
