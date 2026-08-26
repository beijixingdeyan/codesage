package pluginapi

import (
	"strings"
	"testing"
)

type testScanner struct{}

func (testScanner) Extract(path string, data []byte) ([]Symbol, error) {
	return []Symbol{{Name: "f", Kind: "func", File: path, Line: 1}}, nil
}

func TestPluginShape(t *testing.T) {
	var p Plugin
	p.Name = "demo"
	p.Version = "1.0.0"
	p.Extensions = []Extension{
		{Lang: "lua", Match: func(path string) bool { return strings.HasSuffix(path, ".lua") }, New: func() Scanner { return testScanner{} }},
	}
	var hooked bool
	p.Hooks = []Hook{func(Stats) error { hooked = true; return nil }}

	if p.Name != "demo" || len(p.Extensions) != 1 || len(p.Hooks) != 1 {
		t.Errorf("plugin: %+v", p)
	}
	ext := p.Extensions[0]
	if !ext.Match("x.lua") || ext.Match("x.go") {
		t.Error("Match")
	}
	syms, err := ext.New().Extract("x.lua", []byte("--"))
	if err != nil || len(syms) != 1 || syms[0].Name != "f" {
		t.Errorf("scanner: %v %v", syms, err)
	}
	if err := p.Hooks[0](Stats{Files: 1, Symbols: 2, Bytes: 10, Root: "."}); err != nil {
		t.Fatal(err)
	}
	if !hooked {
		t.Error("hook did not run")
	}
}

func TestSymbolFields(t *testing.T) {
	s := Symbol{Name: "n", Kind: "method", Lang: "go", File: "f.go", Line: 3, EndLine: 9, Scope: "T", Doc: "doc", Exported: true}
	if s.EndLine != 9 || !s.Exported {
		t.Errorf("symbol: %+v", s)
	}
}
