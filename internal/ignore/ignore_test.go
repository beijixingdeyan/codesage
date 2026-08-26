package ignore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBasicMatch(t *testing.T) {
	m := New([]string{"*.log", "vendor/", "dist/**"})
	cases := []struct {
		path string
		dir  bool
		want bool
	}{
		{"app.log", false, true},
		{"logs/debug.log", false, true},
		{"vendor/pkg/x.go", false, true},
		{"vendor", true, true},
		{"dist/build/app.js", false, true},
		{"src/main.go", false, false},
		{"vendor2/x.go", false, false},
	}
	for _, c := range cases {
		if got := m.Match(c.path, c.dir); got != c.want {
			t.Errorf("Match(%q, dir=%v) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}

func TestNegation(t *testing.T) {
	m := New([]string{"*.min.js", "!keep.min.js"})
	if !m.Match("a.min.js", false) {
		t.Error("*.min.js must match")
	}
	if m.Match("keep.min.js", false) {
		t.Error("negation must re-include keep.min.js")
	}
}

func TestAnchorAndDirOnly(t *testing.T) {
	m := New([]string{"/rooted.txt", "build/", "*.tmp"})
	if !m.Match("rooted.txt", false) {
		t.Error("anchored pattern must match at root")
	}
	if m.Match("sub/rooted.txt", false) {
		t.Error("anchored pattern must not match nested paths")
	}
	if !m.Match("build", true) {
		t.Error("dir-only pattern must match the dir itself")
	}
	if m.Match("build", false) {
		t.Error("dir-only pattern must not match files with that name")
	}
	if m.Match("x/build/y", false) {
		t.Error("bare dir pattern should not match nested file")
	}
}

func TestGlobStar(t *testing.T) {
	m := New([]string{"**/generated/**"})
	if !m.Match("a/b/generated/c.txt", false) {
		t.Error("** must span directories")
	}
	if m.Match("generated.txt", false) {
		t.Error("pattern with slashes must not match bare name")
	}
}

func TestDefaultsCoverStandardDirs(t *testing.T) {
	m := New(Defaults)
	for _, d := range []string{".git/", ".codesage/", "node_modules/"} {
		if !m.Match(d, true) {
			t.Errorf("default should ignore %s", d)
		}
	}
}

func TestFromFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".customignore")
	if err := os.WriteFile(p, []byte("*.xyz\n/node_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(nil)
	if err := m.FromFile(p); err != nil {
		t.Fatal(err)
	}
	if !m.Match("a.xyz", false) {
		t.Error("file rule *.xyz must apply")
	}
	if !m.Match("node_modules/pkg", false) {
		t.Error("file rule /node_modules/ must apply")
	}
	if m.Match("src.go", false) {
		t.Error("unrelated path must not match")
	}
	// missing file is tolerated
	m2 := New(nil)
	if err := m2.FromFile(filepath.Join(dir, "does-not-exist")); err != nil {
		t.Errorf("missing ignore file should be tolerated, got %v", err)
	}
}

func TestEmptyMatcher(t *testing.T) {
	m := New(nil)
	if m.Match("anything.go", false) || m.Match("dir", true) {
		t.Error("empty matcher must match nothing")
	}
}

func TestStarMatchSemantics(t *testing.T) {
	m := New([]string{"*.test.go"})
	if !m.Match("x.test.go", false) {
		t.Error("*.test.go must match basename")
	}
	if m.Match("sub/x.test2.go", false) {
		t.Error("should not match partial")
	}
}
