package pluginx

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/extract"
	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/pkg/pluginapi"
)

func TestLoadUnsupportedPlatform(t *testing.T) {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" || runtime.GOOS == "freebsd" {
		t.Skip("platform supports plugins; skipping rejection test")
	}
	_, err := Load("whatever.so", extract.NewRegistry())
	if err == nil {
		t.Fatal("loading a plugin on an unsupported platform must fail")
	}
	if !strings.Contains(err.Error(), "not supported") {
		t.Errorf("error should explain the platform: %v", err)
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.so"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.dylib"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "c.txt"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "d.so"), []byte("x"), 0o644)

	got, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("discovered: %v", got)
	}
	// missing dir is tolerated
	if got, err := Discover(filepath.Join(t.TempDir(), "nope")); err != nil || len(got) != 0 {
		t.Errorf("missing dir: %v %v", got, err)
	}
}

func TestPluginScannerAdapter(t *testing.T) {
	sc := &pluginScanner{ext: pluginapi.Extension{Lang: "lua"}}
	if sc.Lang() != lang.Lang("lua") {
		t.Error("Lang()")
	}
	res, err := sc.Extract("x.lua", []byte("-- hi\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Lines != 2 || res.Bytes != 6 {
		t.Errorf("meta: %+v", res)
	}
	if len(res.Symbols) != 0 {
		t.Errorf("empty extension must return no symbols: %+v", res.Symbols)
	}
}

func TestPluginScannerConvertsSymbols(t *testing.T) {
	sc := &pluginScanner{ext: pluginapi.Extension{
		Lang: "lua",
		New: func() pluginapi.Scanner {
			return fakeScanner{syms: []pluginapi.Symbol{
				{Name: "run", Kind: "func", Lang: "lua", File: "x.lua", Line: 3, Exported: true},
				{Name: "", Kind: "var", Line: 9}, // blank names dropped
			}}
		},
	}}
	res, err := sc.Extract("x.lua", []byte("a\nb\nc\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Symbols) != 1 {
		t.Fatalf("symbols: %+v", res.Symbols)
	}
	s := res.Symbols[0]
	if s.Name != "run" || s.Line != 3 || s.Kind.String() != "func" || !s.Exported {
		t.Errorf("converted symbol: %+v", s)
	}
	if s.ID != "x.lua|3|run" {
		t.Errorf("ID: %s", s.ID)
	}
}

type fakeScanner struct{ syms []pluginapi.Symbol }

func (f fakeScanner) Extract(path string, data []byte) ([]pluginapi.Symbol, error) {
	return f.syms, nil
}
