package extract

import (
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

func mustExtract(t *testing.T, path string, data string) *symtab.Result {
	t.Helper()
	r, err := NewRegistry().ExtractOne(path, []byte(data))
	if err != nil {
		t.Fatalf("extract %s: %v", path, err)
	}
	if r == nil {
		t.Fatalf("extract %s: nil result", path)
	}
	return r
}

func findName(t *testing.T, res *symtab.Result, name string) *symtab.Symbol {
	t.Helper()
	for i := range res.Symbols {
		if res.Symbols[i].Name == name {
			return &res.Symbols[i]
		}
	}
	t.Fatalf("symbol %q not found in %v", name, names(res))
	return nil
}

func names(res *symtab.Result) []string {
	var out []string
	for i := range res.Symbols {
		out = append(out, res.Symbols[i].Name)
	}
	return out
}

func hasName(res *symtab.Result, name string) bool {
	for i := range res.Symbols {
		if res.Symbols[i].Name == name {
			return true
		}
	}
	return false
}

func allNamed(t *testing.T, res *symtab.Result, want ...string) {
	t.Helper()
	for _, w := range want {
		if !hasName(res, w) {
			t.Errorf("missing %q; have %v", w, names(res))
		}
	}
}

func TestExtractGoBasics(t *testing.T) {
	src := `package main

import (
	"context"
	"fmt"
)

// Greeter greets.
type Greeter struct {
	Name string
}

func (g *Greeter) Greet(ctx context.Context) string {
	return "hi " + g.Name + fmt.Sprint(nil)
}

func NewGreeter(name string) *Greeter {
	return &Greeter{Name: name}
}

const Answer = 42

var Registry = map[string]int{}

func init() {}
`
	res := mustExtract(t, "main.go", src)
	if res.Path != "main.go" || res.Lang != symtab.Lang(lang.Go) {
		t.Errorf("result meta: %+v", res)
	}
	if res.Bytes <= 0 || res.Lines < 20 {
		t.Errorf("size meta: %d %d", res.Bytes, res.Lines)
	}
	allNamed(t, res, "main", "context", "fmt", "Greeter", "Greet", "NewGreeter", "Answer", "Registry", "init", "Name")

	g := findName(t, res, "Greeter")
	if g.Kind != symtab.KindStruct || !g.Exported {
		t.Errorf("Greeter: %+v", g)
	}
	if !strings.HasPrefix(g.Doc, "Greeter greets") {
		t.Errorf("doc: %q", g.Doc)
	}
	m := findName(t, res, "Greet")
	if m.Kind != symtab.KindMethod || m.Scope != "Greeter" {
		t.Errorf("Greet must be a method of Greeter: %+v", m)
	}
	if findName(t, res, "Answer").Kind != symtab.KindConst {
		t.Error("Answer must be a const")
	}
	if findName(t, res, "Registry").Kind != symtab.KindVar {
		t.Error("Registry must be a var")
	}
	if findName(t, res, "Name").Kind != symtab.KindField {
		t.Error("Name must be a field")
	}
	// Greet calls fmt.Sprint and uses context
	gm := findName(t, res, "Greet")
	hasCall := false
	for _, r := range gm.Refs {
		if r.Kind == symtab.RefCall && r.To == "Sprint" {
			hasCall = true
		}
	}
	if !hasCall {
		t.Errorf("Greet must call fmt.Sprint: %+v", gm.Refs)
	}
}

func TestExtractGoInterface(t *testing.T) {
	src := `package svc
type Store interface {
	Get(id string) (string, error)
	Put(id, val string) error
}
`
	res := mustExtract(t, "svc.go", src)
	it := findName(t, res, "Store")
	if it.Kind != symtab.KindInterface {
		t.Errorf("Store: %+v", it)
	}
	for _, m := range []string{"Get", "Put"} {
		meth := findName(t, res, m)
		if meth.Kind != symtab.KindMethod || meth.Scope != "Store" {
			t.Errorf("%s must be a method: %+v", m, meth)
		}
	}
}

func TestExtractGoUntypedConst(t *testing.T) {
	src := `package p
const (
	A = iota
	B
	_
	C
)
`
	res := mustExtract(t, "c.go", src)
	if findName(t, res, "A").Kind != symtab.KindConst {
		t.Error("A const")
	}
	if findName(t, res, "C").Kind != symtab.KindConst {
		t.Error("C const (after underscore)")
	}
	if hasName(res, "_") {
		t.Error("blank identifier must not be indexed")
	}
}

func TestExtractGoGenerics(t *testing.T) {
	src := `package util
func Map[T any](items []T, fn func(T) T) []T { return nil }
type Pair[K comparable, V any] struct { Key K; Val V }
`
	res := mustExtract(t, "gen.go", src)
	if findName(t, res, "Map").Kind != symtab.KindFunc {
		t.Error("generic func")
	}
	if findName(t, res, "Pair").Kind != symtab.KindStruct {
		t.Error("generic struct")
	}
}

func TestExtractGoRefsAndLocals(t *testing.T) {
	src := `package p
import "fmt"
func work(r *resource) {
	items := r.fetchAll()
	for _, it := range items {
		name := it.name()
		fmt.Println(name)
	}
	total := compute(total) + len(items)
	_ = items
}
`
	res := mustExtract(t, "w.go", src)
	w := findName(t, res, "work")
	calls := map[string]bool{}
	for _, rf := range w.Refs {
		if rf.Kind == symtab.RefCall {
			calls[rf.To] = true
		}
	}
	// real callees are recorded (resolution happens in the graph)
	for _, want := range []string{"fetchAll", "name", "compute", "Println"} {
		if !calls[want] {
			t.Errorf("call ref %q missing: %v", want, calls)
		}
	}
	// builtins and plain locals are never call targets
	for _, bad := range []string{"len", "append", "items", "it", "total", "r"} {
		if calls[bad] {
			t.Errorf("call ref %q must not exist", bad)
		}
	}
}

func TestExtractGoBadSource(t *testing.T) {
	_, err := NewRegistry().ExtractOne("bad.go", []byte("package p\nfunc {"))
	if err != nil {
		t.Fatalf("syntax errors must be tolerated, got %v", err)
	}
}

func TestExtractUnknownLanguageSkipped(t *testing.T) {
	r, err := NewRegistry().ExtractOne("notes.md", []byte("hello"))
	if err != nil || r != nil {
		t.Errorf("unknown language: %v %v", r, err)
	}
}

func TestRegistryLanguages(t *testing.T) {
	l := NewRegistry().Languages()
	if len(l) < 12 {
		t.Errorf("languages: %v", l)
	}
}

func TestRegistryRegisterAndScannerFor(t *testing.T) {
	r := NewRegistry()
	r.Register(lang.Go, goScanner{})
	if _, ok := r.ScannerFor(lang.Go); !ok {
		t.Error("ScannerFor(go)")
	}
	if _, ok := r.ScannerFor(lang.Unknown); ok {
		t.Error("Unknown must not have a scanner")
	}
}

func TestCountLines(t *testing.T) {
	if countLines([]byte{}) != 0 {
		t.Error("empty file = 0 lines")
	}
	if countLines([]byte("a\n")) != 2 {
		t.Error("trailing newline counts")
	}
	if countLines([]byte("x")) != 1 {
		t.Error("single line")
	}
}
