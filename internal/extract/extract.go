// Package extract turns source files into symbols. A pluggable registry maps
// languages to extractors; the built-in extractors cover the Go AST (exact)
// and a lexer-based heuristic extractor for a dozen other popular languages.
package extract

import (
	"bytes"
	"sync"

	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

// Scanner produces symbols from one source file. Implementations must be
// safe for concurrent use (the scan pipeline runs many workers).
type Scanner interface {
	// Lang identifies the language this scanner handles.
	Lang() lang.Lang
	// Extract analyzes file data (path is the relative indexed path) and
	// returns the extraction result. It must not retain data after return.
	Extract(path string, data []byte) (*symtab.Result, error)
}

// Registry is a thread-safe map of language → scanner.
type Registry struct {
	mu  sync.RWMutex
	reg map[lang.Lang]Scanner
}

// NewRegistry returns a registry pre-loaded with the built-in extractors.
func NewRegistry() *Registry {
	r := &Registry{reg: make(map[lang.Lang]Scanner)}
	r.reg[lang.Go] = goScanner{}
	r.reg[lang.Python] = genericScanner{spec: pythonSpec}
	r.reg[lang.JavaScript] = genericScanner{spec: jsSpec}
	r.reg[lang.TypeScript] = genericScanner{spec: jsSpec}
	r.reg[lang.Java] = genericScanner{spec: javaSpec}
	r.reg[lang.Rust] = genericScanner{spec: rustSpec}
	r.reg[lang.C] = genericScanner{spec: cSpec}
	r.reg[lang.Cpp] = genericScanner{spec: cppSpec}
	r.reg[lang.CSharp] = genericScanner{spec: csharpSpec}
	r.reg[lang.Ruby] = genericScanner{spec: rubySpec}
	r.reg[lang.PHP] = genericScanner{spec: phpSpec}
	r.reg[lang.Kotlin] = genericScanner{spec: kotlinSpec}
	r.reg[lang.Swift] = genericScanner{spec: swiftSpec}
	return r
}

// Register adds or replaces a scanner for a language.
func (r *Registry) Register(l lang.Lang, s Scanner) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reg[l] = s
}

// ScannerFor returns the scanner for a language, if any.
func (r *Registry) ScannerFor(l lang.Lang) (Scanner, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.reg[l]
	return s, ok
}

// Languages lists every registered language.
func (r *Registry) Languages() []lang.Lang {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]lang.Lang, 0, len(r.reg))
	for l := range r.reg {
		out = append(out, l)
	}
	return out
}

// ExtractOne detects the language of path and extracts symbols from data.
// Unsupported languages return a nil, nil result (skipped, not an error).
// A UTF-8 byte-order mark is stripped first: BOM-prefixed files (a common
// "UTF-8 with BOM" save from Windows editors) would otherwise break the
// first-declaration match in heuristic scanners and make Go's parser fail.
func (r *Registry) ExtractOne(path string, data []byte) (*symtab.Result, error) {
	l := lang.Detect(path, firstBytes(data, 200))
	if !lang.IsKnown(l) {
		return nil, nil
	}
	sc, ok := r.ScannerFor(l)
	if !ok {
		return nil, nil
	}
	return sc.Extract(path, stripBOM(data))
}

// stripBOM removes a leading UTF-8 byte-order mark, if present.
func stripBOM(data []byte) []byte {
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		return data[3:]
	}
	return data
}

func firstBytes(data []byte, n int) []byte {
	if len(data) < n {
		return data
	}
	return data[:n]
}

// countLines counts '\n' occurrences (files always get at least 1 line).
func countLines(data []byte) int {
	n := bytes.Count(data, []byte{'\n'})
	if n == 0 && len(data) == 0 {
		return 0
	}
	return n + 1
}
