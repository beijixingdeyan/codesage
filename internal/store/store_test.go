package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/codesage/codesage/internal/graph"
	"github.com/codesage/codesage/internal/symtab"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOpenCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "state")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if s.Dir() != dir {
		t.Errorf("Dir = %s", s.Dir())
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	s := newTestStore(t)
	g := graph.New()
	g.AddSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1, Exported: true})
	g.AddFile(&symtab.FileInfo{Path: "a.go", Lang: "go", Lines: 1, Imports: []string{"fmt"}})
	if err := s.SaveSnapshot(g); err != nil {
		t.Fatal(err)
	}

	got, err := s.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("nil snapshot")
	}
	if got.Len() != 1 {
		t.Errorf("symbols: %d", got.Len())
	}
	if len(got.Importers("fmt")) != 1 {
		t.Error("imports must round trip")
	}
}

func TestLoadSnapshotMissing(t *testing.T) {
	s := newTestStore(t)
	got, err := s.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Error("missing snapshot must return nil")
	}
}

func TestJournalRoundTrip(t *testing.T) {
	s := newTestStore(t)
	if err := s.AppendSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendFile(&symtab.FileInfo{Path: "a.go", Lang: "go", Bytes: 10}); err != nil {
		t.Fatal(err)
	}

	g := graph.New()
	n, err := s.Replay(g)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("replayed ops = %d", n)
	}
	if g.Len() != 1 || g.FileCount() != 1 {
		t.Errorf("graph after replay: %d syms, %d files", g.Len(), g.FileCount())
	}
}

func TestReplayEmptyJournal(t *testing.T) {
	s := newTestStore(t)
	g := graph.New()
	n, err := s.Replay(g)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("empty journal ops = %d", n)
	}
}

func TestJournalThenSnapshotCompaction(t *testing.T) {
	s := newTestStore(t)
	g := graph.New()
	for i := 0; i < 3; i++ {
		if err := s.AppendSymbol(&symtab.Symbol{ID: "f.go|1|S", Name: "S", Kind: symtab.KindFunc, Lang: "go", File: "f.go", Line: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Compact(g); err != nil {
		t.Fatal(err)
	}
	// replay after compact must be a no-op (journal truncated)
	if n, err := s.Replay(graph.New()); err != nil || n != 0 {
		t.Errorf("post-compact replay: %d, %v", n, err)
	}
}

func TestCorruptJournalReturnsError(t *testing.T) {
	s := newTestStore(t)
	if err := s.AppendSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1}); err != nil {
		t.Fatal(err)
	}
	// corrupt the tail
	f, err := os.OpenFile(s.jrnlPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte{0xde, 0xad, 0xbe, 0xef, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := s.Replay(graph.New()); err == nil {
		t.Error("corrupt journal must error")
	}
}

func TestSize(t *testing.T) {
	s := newTestStore(t)
	if err := s.AppendSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1}); err != nil {
		t.Fatal(err)
	}
	if sz, err := s.Size(); err != nil || sz <= 0 {
		t.Errorf("Size = %d, %v", sz, err)
	}
}

func TestPaths(t *testing.T) {
	s := newTestStore(t)
	snap, jrnl := s.Paths()
	if snap == "" || jrnl == "" || snap == jrnl {
		t.Errorf("Paths = %q %q", snap, jrnl)
	}
}

func TestAppendReplacesSnapshotFile(t *testing.T) {
	s := newTestStore(t)
	g := graph.New()
	g.AddSymbol(&symtab.Symbol{ID: "a.go|1|A", Name: "A", Kind: symtab.KindFunc, Lang: "go", File: "a.go", Line: 1})
	if err := s.SaveSnapshot(g); err != nil {
		t.Fatal(err)
	}
	// second snapshot with different content
	g2 := graph.New()
	g2.AddSymbol(&symtab.Symbol{ID: "b.go|1|B", Name: "B", Kind: symtab.KindFunc, Lang: "go", File: "b.go", Line: 1})
	if err := s.SaveSnapshot(g2); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got.Len() != 1 || got.AllSymbols()[0].Name != "B" {
		t.Errorf("snapshot must be replaced: %d", got.Len())
	}
}
