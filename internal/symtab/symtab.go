// Package symtab defines the immutable symbol model shared by extractors,
// the knowledge graph, the store and the HTTP API.
package symtab

import "fmt"

// Lang mirrors lang.Lang without importing it, keeping this package free of
// cyclic dependencies. Extractors convert values as needed.
type Lang string

// Kind classifies a symbol.
type Kind uint8

// Symbol kinds. Keep the list small but expressive enough to power
// callers/callees analysis and IDEs.
const (
	KindUnknown   Kind = iota
	KindPackage        // go: package foo; python: module
	KindImport         // import statements
	KindType           // type alias / typedef
	KindStruct         // struct / record
	KindInterface      // interface / trait / protocol
	KindEnum           // enum
	KindClass          // class (OOP languages)
	KindFunc           // free function / top-level function
	KindMethod         // method of a type/class
	KindVar            // variable / binding
	KindConst          // constant
	KindField          // struct field / class attribute
	KindMacro          // c/cpp macro, rust macro
)

// String returns a stable lowercase name for JSON/serialization.
func (k Kind) String() string {
	switch k {
	case KindPackage:
		return "package"
	case KindImport:
		return "import"
	case KindType:
		return "type"
	case KindStruct:
		return "struct"
	case KindInterface:
		return "interface"
	case KindEnum:
		return "enum"
	case KindClass:
		return "class"
	case KindFunc:
		return "func"
	case KindMethod:
		return "method"
	case KindVar:
		return "var"
	case KindConst:
		return "const"
	case KindField:
		return "field"
	case KindMacro:
		return "macro"
	default:
		return "unknown"
	}
}

// ParseKind converts a string back to a Kind (for plugin values).
func ParseKind(s string) Kind {
	for k := KindUnknown; k <= KindMacro; k++ {
		if k.String() == s {
			return k
		}
	}
	return KindUnknown
}

// MarshalJSON renders kinds as stable strings ("struct", "method", ...).
func (k Kind) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("%q", k.String())), nil
}

// UnmarshalJSON accepts both string and numeric kinds.
func (k *Kind) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) >= 2 && s[0] == '"' {
		*k = ParseKind(s[1 : len(s)-1])
		return nil
	}
	var n uint8
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil {
		return err
	}
	*k = Kind(n)
	return nil
}

// RefKind classifies a reference edge.
type RefKind uint8

const (
	RefCall   RefKind = iota // function/method call site
	RefUse                   // identifier use
	RefImport                // import edge
	RefExtend                // inheritance/impl edge
)

// String returns a stable name for RefKind.
func (r RefKind) String() string {
	switch r {
	case RefCall:
		return "call"
	case RefUse:
		return "use"
	case RefImport:
		return "import"
	case RefExtend:
		return "extend"
	default:
		return "unknown"
	}
}

// Ref is a single outgoing reference from a symbol to something else.
type Ref struct {
	Kind RefKind
	To   string // target symbol name (resolution happens in the graph)
	Line int
	Col  int
}

// Symbol is one indexed entity: a function, type, class, variable, ...
type Symbol struct {
	ID       string // stable unique id: "<lang>|<file>|<name>|<line>"
	Name     string
	Kind     Kind
	Lang     Lang
	File     string // path relative to the indexed root
	Line     int    // 1-based start line
	Col      int    // 1-based start column
	EndLine  int
	EndCol   int
	Scope    string   // enclosing package / type / class name
	Doc      string   // attached docstring / doc comment (first line)
	Exported bool     // capitalized / exported visibility
	Refs     []Ref    // outgoing references
	Children []string // child symbol IDs (fields, methods, nested types)
}

// NewID builds a deterministic symbol id.
func NewID(file string, line int, name string) string {
	return fmt.Sprintf("%s|%d|%s", file, line, name)
}

// FileInfo describes an indexed source file.
type FileInfo struct {
	Path    string
	Lang    Lang
	Lines   int
	Bytes   int64
	Symbols int
	Imports []string // imported package/module names (for importers queries)
	Errors  []string
}

// Result is the outcome of extracting one file.
type Result struct {
	Path    string
	Lang    Lang
	Lines   int
	Bytes   int64
	Symbols []Symbol
	Imports []string // imported package/module names
	Errors  []string
}

// Language counts, used for stats.
func (r *Result) language() Lang { return r.Lang }
