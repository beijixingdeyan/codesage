package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/codesage/codesage/internal/extract"
	"github.com/codesage/codesage/internal/ignore"
)

// TestIncrementalSkip verifies that unchanged files are skipped via Known.
func TestIncrementalSkip(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("a.go", "package a\nfunc Alpha() {}\n")
	mustWrite("sub/b.go", "package b\nfunc Beta() {}\n")

	// Build Known from the same stat source the engine uses.
	know := map[string]Stamp{}
	for _, rel := range []string{"a.go", "sub/b.go"} {
		info, err := os.Stat(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		know[rel] = Stamp{MTime: info.ModTime().UnixNano(), Size: info.Size()}
	}

	out := make(chan *Item, 8)
	go func() {
		defer close(out)
		_, _ = Scan(context.Background(), Options{
			Root:     dir,
			Workers:  2,
			Matcher:  ignore.New(nil),
			Registry: extract.NewRegistry(),
			Known:    know,
		}, out)
	}()
	var got []*Item
	for it := range out {
		got = append(got, it)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 re-indexed files, got %d (%v)", len(got), got)
	}
}
