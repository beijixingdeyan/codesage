package index_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
)

// TestIncrementalSecondRun indexes a tree, then re-indexes with incremental
// and expects no file to be re-extracted.
func TestIncrementalSecondRun(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package a\nfunc Alpha() int { return 1 }\n")
	write("b.go", "package b\nfunc Beta() { Alpha() }\n")

	cfg := config.Default()
	cfg.Root = root
	cfg.SnapshotDir = filepath.Join(root, ".codesage")

	eng, err := index.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	st1, err := eng.Index(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if st1.Files != 2 {
		t.Fatalf("first run: want 2 files, got %d", st1.Files)
	}
	if err := eng.Save(); err != nil {
		t.Fatal(err)
	}

	// Fresh engine over the snapshot — this is what `codesage index --incremental`
	// does in a new process.
	eng2, err := index.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if n := eng2.Graph.Len(); n != st1.Symbols {
		t.Fatalf("snapshot restore: want %d symbols, got %d", st1.Symbols, n)
	}
	st2, err := eng2.Index(context.Background(), root, true)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Changed != 0 {
		t.Fatalf("incremental: want 0 changed files, got %d", st2.Changed)
	}
	if st2.Files != 2 {
		t.Fatalf("incremental: want 2 files total, got %d", st2.Files)
	}
}
