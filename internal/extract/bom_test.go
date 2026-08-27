package extract

import (
	"testing"

	"github.com/codesage/codesage/internal/symtab"
)

// TestExtractOneStripsBOM guards the nightly-realistic case: source files
// saved as "UTF-8 with BOM" (common on Windows editors) must still yield
// their first-declaration symbols, and Go files must not fail parsing.
func TestExtractOneStripsBOM(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	cases := []struct {
		name string
		path string
		src  string
		want string // symbol that must be present
	}{
		{
			name: "python-class-first-line",
			path: "cart.py",
			src:  "class Cart:\n    def add(self, item):\n        self.items = []\n",
			want: "Cart",
		},
		{
			name: "js-class-first-line",
			path: "logger.js",
			src:  "class Logger {\n  log(m) { console.log(m); }\n}\n",
			want: "Logger",
		},
		{
			name: "rust-struct-first-line",
			path: "counter.rs",
			src:  "pub struct Counter {\n    value: u64,\n}\n",
			want: "Counter",
		},
		{
			name: "go-func-first-line",
			path: "greet.go",
			src:  "package main\nfunc Greet() string { return \"hi\" }\n",
			want: "Greet",
		},
	}
	reg := NewRegistry()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hasBOM := append(append([]byte{}, bom...), []byte(c.src)...)
			res, err := reg.ExtractOne(c.path, hasBOM)
			if err != nil {
				t.Fatalf("ExtractOne: %v", err)
			}
			if res == nil {
				t.Fatal("nil result")
			}
			for _, s := range res.Symbols {
				if s.Name == c.want {
					return
				}
			}
			var names []string
			for _, s := range res.Symbols {
				names = append(names, string(s.Kind)+":"+s.Name)
			}
			t.Fatalf("symbol %q missing; extracted %v", c.want, names)
		})
	}
}

// TestStripBOM is a tiny unit check for the helper itself.
func TestStripBOM(t *testing.T) {
	if got := stripBOM([]byte{0xEF, 0xBB, 0xBF, 'a'}); len(got) != 1 || got[0] != 'a' {
		t.Fatalf("stripBOM did not strip: %v", got)
	}
	if got := stripBOM([]byte{'a'}); len(got) != 1 || got[0] != 'a' {
		t.Fatalf("stripBOM mutated BOM-less data: %v", got)
	}
	if got := stripBOM(nil); got != nil {
		t.Fatalf("stripBOM(nil) = %v, want nil", got)
	}

	// symbols extracted from a BOM-less python file must keep their kinds.
	reg := NewRegistry()
	res, err := reg.ExtractOne("x.py", []byte("class Cart:\n    def add(self):\n        pass\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.Symbols {
		if s.Name == "Cart" && s.Kind == symtab.KindClass {
			return
		}
	}
	t.Fatalf("expected class Cart, got %v", res.Symbols)
}