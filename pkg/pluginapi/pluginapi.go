// Package pluginapi defines the public ABI for codesage Go plugins.
//
// A plugin is a separate module built with -buildmode=plugin that exports a
// single variable:
//
//	var Plugin = pluginapi.Plugin{ ... }
//
// codesage loads it with `codesage plugins --load ./plugin.so`. Scanners add
// new languages; hooks observe indexing lifecycle events.
package pluginapi

// Symbol is the plugin-side symbol model (mirrors the internal symtab model
// without coupling plugins to internal packages).
type Symbol struct {
	Name     string
	Kind     string // "func" | "method" | "class" | ... see symtab.Kind
	Lang     string
	File     string
	Line     int
	EndLine  int
	Scope    string
	Doc      string
	Exported bool
}

// Scanner extracts symbols from one file of a plugin-provided language.
type Scanner interface {
	// Extract returns symbols found in data. path is the relative indexed
	// path; implementations must not retain data after returning.
	Extract(path string, data []byte) ([]Symbol, error)
}

// Extension declares one scanner a plugin provides.
type Extension struct {
	Lang  string
	Match func(path string) bool
	New   func() Scanner
}

// Hook runs after each indexing cycle. Returning an error is logged but does
// not abort indexing.
type Hook func(Stats) error

// Stats passed to hooks after an indexing pass.
type Stats struct {
	Files   int
	Symbols int
	Bytes   int64
	Root    string
}

// Plugin is the exported symbol every codesage plugin must define.
type Plugin struct {
	// Name is a human-readable plugin name.
	Name string
	// Version is a semantic version string.
	Version string
	// Extensions register language scanners.
	Extensions []Extension
	// Hooks run after indexing cycles.
	Hooks []Hook
}
