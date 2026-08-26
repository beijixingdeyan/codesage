package extract

import (
	"regexp"
	"strings"

	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

// genericScanner extracts symbols from non-Go languages with a config-driven,
// line-oriented heuristic scanner. It is intentionally pragmatic: it trades
// perfect accuracy for zero dependencies and good-enough coverage of the
// symbols developers actually search for.
type genericScanner struct {
	spec *genSpec
}

// Lang implements Scanner.
func (g genericScanner) Lang() lang.Lang { return g.spec.lang }

// Extract implements Scanner.
func (g genericScanner) Extract(path string, data []byte) (*symtab.Result, error) {
	spec := g.spec
	res := &symtab.Result{
		Path:  path,
		Lang:  symtab.Lang(spec.lang),
		Bytes: int64(len(data)),
		Lines: countLines(data),
	}

	lines := splitLines(data)
	st := &scanState{spec: spec}
	var scopes scopeStack
	depth := 0 // cumulative brace depth (brace-scoped languages only)
	lastDoc := ""
	fileImports := make(map[string]bool)

	emit := func(s symtab.Symbol, line int) {
		if s.Name == "" {
			return
		}
		if line >= 0 && lastDoc != "" {
			switch s.Kind {
			case symtab.KindFunc, symtab.KindMethod, symtab.KindClass,
				symtab.KindStruct, symtab.KindInterface, symtab.KindEnum:
				s.Doc = lastDoc
			}
		}
		res.Symbols = append(res.Symbols, s)
	}

	for i, raw := range lines {
		code, pure := st.cleanLine(raw)
		trimmed := strings.TrimSpace(code)
		if i == 0 && spec.lang == lang.PHP {
			// strip the <?php opener so declaration regexes see the code
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "<?php"))
		}
		indent := leadingIndent(raw)

		if pure {
			if c := docFromComment(spec, trimmed); c != "" {
				lastDoc = c
			}
			continue
		}

		// --- scope bookkeeping (before classifying this line) ---
		if spec.brace {
			depth += braceDelta(trimmed)
			// a scope stays open while the current brace depth is at least the
			// depth at which the scope opened (its body).
			for {
				top := scopes.top()
				if top == nil || depth >= top.braceDepth {
					break
				}
				scopes.pop()
			}
		} else {
			// indentation-scoped: a scope stays open while the current line is
			// deeper than the scope declaration; same-or-shallower exits it.
			for {
				top := scopes.top()
				if top == nil || top.indent < indent {
					break
				}
				scopes.pop()
			}
		}

		// --- imports / uses / includes (also indexed as symbols) ---
		// Match on the raw line first: the string-blanker removes quotes, and
		// many import forms (require 'x', from "y") rely on them.
		im := spec.matchImport(raw)
		if im == "" {
			im = spec.matchImport(trimmed)
		}
		if im != "" {
			if !fileImports[im] {
				fileImports[im] = true
				res.Imports = append(res.Imports, im)
			}
			emit(symtab.Symbol{
				ID:       symtab.NewID(path, i+1, im),
				Name:     im,
				Kind:     symtab.KindImport,
				Lang:     symtab.Lang(spec.lang),
				File:     path,
				Line:     i + 1,
				Scope:    scopes.topName(),
				Exported: true,
			}, -1)
			lastDoc = ""
			continue
		}

		// --- macros (c/cpp #define) ---
		if spec.macroRe != nil && spec.macroKind != symtab.KindUnknown {
			if name, ok := reFind(spec.macroRe, trimmed); ok {
				emit(symtab.Symbol{
					ID:       symtab.NewID(path, i+1, name),
					Name:     name,
					Kind:     spec.macroKind,
					Lang:     symtab.Lang(spec.lang),
					File:     path,
					Line:     i + 1,
					Scope:    scopes.topName(),
					Exported: exportedByConvention(spec, name),
				}, -1)
				lastDoc = ""
				continue
			}
		}

		// --- class-like declarations (push a scope) ---
		if cls, ok := spec.matchClass(trimmed); ok {
			s := symtab.Symbol{
				ID:       symtab.NewID(path, i+1, cls.name),
				Name:     cls.name,
				Kind:     cls.kind,
				Lang:     symtab.Lang(spec.lang),
				File:     path,
				Line:     i + 1,
				Scope:    scopes.topName(),
				Exported: exportedByConvention(spec, cls.name),
			}
			emit(s, i)
			if spec.brace && !strings.HasSuffix(trimmed, ";") && !strings.HasSuffix(trimmed, "}") {
				// multi-line body expected: remember the scope depth
				d := depth
				if !strings.Contains(trimmed, "{") {
					d++ // body brace likely on the next line
				}
				scopes.push(scopeEntry{name: cls.name, kind: cls.kind, braceDepth: d})
			} else if !spec.brace {
				scopes.push(scopeEntry{name: cls.name, kind: cls.kind, indent: indent})
			}
			lastDoc = ""
			continue
		}

		// --- functions / methods ---
		if fn, ok := spec.matchFunc(trimmed); ok {
			kind := fn.kind
			if kind == symtab.KindUnknown {
				kind = symtab.KindFunc
			}
			if top := scopes.top(); top != nil && isTypeScope(top.kind) {
				kind = symtab.KindMethod
			}
			s := symtab.Symbol{
				ID:       symtab.NewID(path, i+1, fn.name),
				Name:     fn.name,
				Kind:     kind,
				Lang:     symtab.Lang(spec.lang),
				File:     path,
				Line:     i + 1,
				Scope:    scopes.topName(),
				Exported: exportedByConvention(spec, fn.name),
			}
			if fn.scope != "" {
				// qualified method: Type::method (c++)
				s.Scope = fn.scope
				s.Kind = symtab.KindMethod
			} else if spec.ctorDetect && kind == symtab.KindFunc {
				// java-style constructor: same name as enclosing class
				if top := scopes.top(); top != nil && fn.name == top.name {
					s.Kind = symtab.KindMethod
					s.Scope = top.name
				}
			}
			emit(s, i)
			// push the function scope so locals inside are recognized and
			// skipped by the variable harvester; one-line bodies need no scope
			if spec.brace && !strings.HasSuffix(trimmed, "}") {
				d := depth
				if !strings.Contains(trimmed, "{") {
					d++
				}
				scopes.push(scopeEntry{name: fn.name, kind: kind, braceDepth: d})
			} else if !spec.brace {
				scopes.push(scopeEntry{name: fn.name, kind: kind, indent: indent})
			}
			lastDoc = ""
			continue
		}

		// --- impl blocks (rust): push a scope so fns become methods ---
		if spec.implRe != nil {
			if target, ok := spec.matchImpl(trimmed); ok {
				d := depth
				if spec.brace && !strings.Contains(trimmed, "{") {
					d++
				}
				scopes.push(scopeEntry{name: target, kind: symtab.KindStruct, braceDepth: d})
				lastDoc = ""
				continue
			}
		}

		// --- variables / constants / fields ---
		if v, ok := spec.matchVar(trimmed); ok {
			kind := v.kind
			if kind == symtab.KindUnknown {
				kind = symtab.KindVar
			}
			top := scopes.top()
			inType := top != nil && isTypeScope(top.kind)
			if top != nil && !inType {
				// inside an open function (or any non-type) body: ordinary
				// locals and closures are not meaningful symbols
				continue
			}
			if kind == symtab.KindVar {
				if inType {
					kind = symtab.KindField
				} else if spec.varNeedsScope {
					continue // Java/C# style: bare name = statement noise
				}
			}
			if kind == symtab.KindField && top != nil {
				// only harvest fields directly inside the type body
				switch {
				case spec.brace && depth > top.braceDepth:
					continue // inside a method body
				case !spec.brace && spec.attrIndentStep > 0:
					if indent <= top.indent || indent > top.indent+spec.attrIndentStep {
						continue
					}
				}
			}
			s := symtab.Symbol{
				ID:       symtab.NewID(path, i+1, v.name),
				Name:     v.name,
				Kind:     kind,
				Lang:     symtab.Lang(spec.lang),
				File:     path,
				Line:     i + 1,
				Scope:    scopes.topName(),
				Exported: exportedByConvention(spec, v.name),
			}
			emit(s, i)
			lastDoc = ""
			continue
		}

		lastDoc = ""
	}

	// Attach fields/methods to their type symbols (shared with the Go path).
	res.Symbols = attachChildren(res.Symbols)
	return res, nil
}

// scopeEntry tracks an open class/type scope for method attribution.
type scopeEntry struct {
	name       string
	kind       symtab.Kind
	braceDepth int // brace depth at which the scope body lives
	indent     int // python/ruby: declaration indentation
}

type scopeStack []scopeEntry

func (s *scopeStack) push(e scopeEntry) { *s = append(*s, e) }
func (s *scopeStack) pop() {
	if len(*s) > 0 {
		*s = (*s)[:len(*s)-1]
	}
}
func (s *scopeStack) top() *scopeEntry {
	if len(*s) == 0 {
		return nil
	}
	return &(*s)[len(*s)-1]
}
func (s *scopeStack) topName() string {
	if t := s.top(); t != nil {
		return t.name
	}
	return ""
}

// braceDelta counts net '{' − '}' (strings/comments already removed).
func braceDelta(code string) int {
	d := 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '{':
			d++
		case '}':
			d--
		}
	}
	return d
}

func leadingIndent(line string) int {
	n := 0
	for _, r := range line {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func isTypeScope(k symtab.Kind) bool {
	switch k {
	case symtab.KindClass, symtab.KindStruct, symtab.KindInterface, symtab.KindEnum:
		return true
	}
	return false
}

// exportedByConvention guesses visibility from the identifier's first letter.
func exportedByConvention(spec *genSpec, name string) bool {
	if name == "" {
		return false
	}
	switch spec.lang {
	case lang.Python, lang.Ruby, lang.Go:
		return !strings.HasPrefix(name, "_")
	default:
		return name[0] >= 'A' && name[0] <= 'Z'
	}
}

// docFromComment extracts a doc candidate from a pure-comment line.
func docFromComment(spec *genSpec, trimmed string) string {
	if trimmed == "" {
		return ""
	}
	for _, c := range spec.lineCmts {
		if strings.HasPrefix(trimmed, c) {
			t := strings.TrimSpace(strings.TrimPrefix(trimmed, c))
			if t != "" {
				return limitLen(t, 200)
			}
		}
	}
	if len(spec.blockCmt) == 2 && strings.HasPrefix(trimmed, spec.blockCmt[0]) {
		return limitLen(strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, spec.blockCmt[0]), spec.blockCmt[1])), 200)
	}
	return ""
}

// splitLines splits data into lines without trailing newline.
func splitLines(data []byte) []string {
	s := string(data)
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// classRule maps a class-like keyword to a symbol kind.
type classRule struct {
	re   *regexp.Regexp
	kind symtab.Kind
}

func reFind(re *regexp.Regexp, s string) (string, bool) {
	m := re.FindStringSubmatch(s)
	if m == nil || len(m) < 2 {
		return "", false
	}
	return m[1], true
}
