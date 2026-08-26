// Package lang detects the programming language of a source file from its
// extension, filename or shebang line.
package lang

import (
	"path/filepath"
	"strings"
)

// Lang identifies a programming language. It is deliberately a string so
// plugin-provided languages extend the set without new Go code.
type Lang string

// Well-known languages understood by the built-in extractors.
const (
	Go         Lang = "go"
	Python     Lang = "python"
	JavaScript Lang = "javascript"
	TypeScript Lang = "typescript"
	Java       Lang = "java"
	Rust       Lang = "rust"
	C          Lang = "c"
	Cpp        Lang = "cpp"
	CSharp     Lang = "csharp"
	Ruby       Lang = "ruby"
	PHP        Lang = "php"
	Kotlin     Lang = "kotlin"
	Swift      Lang = "swift"
	Unknown    Lang = ""
)

// CodeExtensions maps file extensions to languages. Keys are normalized
// without the leading dot and lower-cased.
var CodeExtensions = map[string]Lang{
	"go":    Go,
	"py":    Python,
	"pyi":   Python,
	"js":    JavaScript,
	"mjs":   JavaScript,
	"cjs":   JavaScript,
	"jsx":   JavaScript,
	"ts":    TypeScript,
	"tsx":   TypeScript,
	"java":  Java,
	"rs":    Rust,
	"c":     C,
	"h":     C,
	"cc":    Cpp,
	"cpp":   Cpp,
	"cxx":   Cpp,
	"hpp":   Cpp,
	"hh":    Cpp,
	"cs":    CSharp,
	"rb":    Ruby,
	"php":   PHP,
	"kt":    Kotlin,
	"kts":   Kotlin,
	"swift": Swift,
}

// shebangScanners map interpreter names in a shebang line to a language.
var shebangScanners = map[string]Lang{
	"python":  Python,
	"python3": Python,
	"python2": Python,
	"node":    JavaScript,
	"nodejs":  JavaScript,
	"ruby":    Ruby,
	"php":     PHP,
}

// Detect returns the language for path. Unknown extensions fall back to the
// shebang hint (for extension-less scripts).
func Detect(path string, head []byte) Lang {
	base := filepath.Base(path)

	// Extension first (most reliable).
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(base)), ".")
	if l, ok := CodeExtensions[ext]; ok {
		return l
	}

	// Special filenames.
	switch base {
	case "Makefile", "makefile", "GNUmakefile":
		return Unknown
	case "CMakeLists.txt":
		return Unknown
	case "Dockerfile":
		return Unknown
	case "go.mod", "go.sum":
		return Unknown
	}

	// Shebang fallback for extension-less scripts.
	if len(head) >= 2 && head[0] == '#' && head[1] == '!' {
		s := string(head[2:min(len(head), 160)])
		s = strings.TrimSpace(s)
		// strip optional "/usr/bin/env " prefix
		if i := strings.LastIndex(s, "/"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSpace(strings.TrimPrefix(s, "env "))
		if i := strings.IndexAny(s, " \t"); i >= 0 {
			s = s[:i]
		}
		s = strings.SplitN(s, ".", 2)[0] // python3 -> python
		if l, ok := shebangScanners[s]; ok {
			return l
		}
	}
	return Unknown
}

// IsKnown reports whether the language has a built-in extractor.
func IsKnown(l Lang) bool {
	switch l {
	case Go, Python, JavaScript, TypeScript, Java, Rust, C, Cpp, CSharp, Ruby, PHP, Kotlin, Swift:
		return true
	}
	return false
}

// DisplayName returns a human-friendly language name.
func DisplayName(l Lang) string {
	if l == Unknown {
		return "unknown"
	}
	return string(l)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
