// Package pluginx loads native Go plugins (built with -buildmode=plugin)
// exposing the ABI in pkg/pluginapi. Go plugins are supported on
// linux/darwin/freebsd; on windows loading is rejected with a clear error.
package pluginx

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"plugin"
	"runtime"
	"sort"
	"strings"

	"github.com/codesage/codesage/internal/extract"
	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
	"github.com/codesage/codesage/pkg/pluginapi"
)

// Loaded describes a successfully installed plugin.
type Loaded struct {
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Version   string   `json:"version"`
	Languages []string `json:"languages"`
	Hooks     int      `json:"hooks"`
}

// Register registers a scanner adapter into an extractor registry.
type Register struct {
	Registry *extract.Registry
	Hooks    []pluginapi.Hook
}

// platform supports plugin loading?
func supported() bool {
	switch runtime.GOOS {
	case "linux", "darwin", "freebsd":
		return true
	}
	return false
}

// Load loads a single plugin binary and installs its extensions into reg.
// On unsupported platforms it returns a descriptive error.
func Load(path string, reg *extract.Registry) (*Loaded, error) {
	if !supported() {
		return nil, fmt.Errorf("plugins: Go plugins are not supported on %s (built -buildmode=plugin requires linux/darwin/freebsd); run the indexer there or use the HTTP API", runtime.GOOS)
	}
	p, err := plugin.Open(path)
	if err != nil {
		return nil, fmt.Errorf("plugins: open %s: %w", path, err)
	}
	sym, err := p.Lookup("Plugin")
	if err != nil {
		return nil, fmt.Errorf("plugins: %s does not export a Plugin variable: %w", path, err)
	}
	plg, ok := sym.(*pluginapi.Plugin)
	if !ok {
		return nil, fmt.Errorf("plugins: %s exports Plugin with an unexpected type %T", path, sym)
	}
	if strings.TrimSpace(plg.Name) == "" {
		return nil, fmt.Errorf("plugins: %s has an empty plugin name", path)
	}

	loaded := &Loaded{Name: plg.Name, Path: path, Version: plg.Version}
	for _, ext := range plg.Extensions {
		if strings.TrimSpace(ext.Lang) == "" || ext.New == nil || ext.Match == nil {
			continue
		}
		reg.Register(lang.Lang(ext.Lang), &pluginScanner{ext: ext})
		loaded.Languages = append(loaded.Languages, ext.Lang)
	}
	loaded.Hooks = len(plg.Hooks)
	return loaded, nil
}

// pluginScanner adapts a pluginapi.Extension to extract.Scanner.
type pluginScanner struct {
	ext pluginapi.Extension
}

// Lang implements extract.Scanner.
func (p *pluginScanner) Lang() lang.Lang { return lang.Lang(p.ext.Lang) }

// Extract implements extract.Scanner.
func (p *pluginScanner) Extract(path string, data []byte) (*symtab.Result, error) {
	result := &symtab.Result{
		Path:  path,
		Lang:  symtab.Lang(p.Lang()),
		Bytes: int64(len(data)),
		Lines: countLines(data),
	}
	if p.ext.New == nil {
		return result, nil
	}
	sc := p.ext.New()
	if sc == nil {
		return result, nil
	}
	syms, err := sc.Extract(path, data)
	if err != nil {
		return nil, err
	}
	for _, s := range syms {
		if s.Name == "" {
			continue
		}
		kind := symtab.ParseKind(s.Kind)
		result.Symbols = append(result.Symbols, symtab.Symbol{
			ID:       symtab.NewID(path, s.Line, s.Name),
			Name:     s.Name,
			Kind:     kind,
			Lang:     symtab.Lang(s.Lang),
			File:     path,
			Line:     s.Line,
			EndLine:  s.EndLine,
			Scope:    s.Scope,
			Doc:      s.Doc,
			Exported: s.Exported,
		})
	}
	return result, nil
}

func countLines(data []byte) int {
	n := 0
	for _, b := range data {
		if b == '\n' {
			n++
		}
	}
	if len(data) == 0 {
		return 0
	}
	return n + 1
}

// MatchAll is a helper for extensions that accept any path (e.g. based on
// content sniffing); it is not wired automatically — use ext.Match.
// Discover scans dir for plugin binaries (.so/.dylib) without loading them.
func Discover(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		switch filepath.Ext(p) {
		case ".so", ".dylib":
			out = append(out, p)
		}
		return nil
	})
	if err != nil && !strings.Contains(err.Error(), "no such file") {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}
