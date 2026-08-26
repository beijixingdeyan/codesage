package extract

import (
	"regexp"
	"strings"

	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

// genSpec configures the heuristic extractor for one language.
type genSpec struct {
	lang     lang.Lang
	lineCmts []string // line comment markers, longest first
	blockCmt [2]string
	quotes   string   // quote characters opening string literals
	triples  []string // multi-line string delimiters (e.g. python """ ''')
	rawPrefs string   // letters allowed immediately before a quote (raw strings)
	brace    bool     // c-like brace scopes vs indentation scopes

	classRules    []classRule
	funcRe        *regexp.Regexp  // keyword-style: "def foo(", "fn foo("
	methodRe      *regexp.Regexp  // return-type style: "public void foo("
	methodExclude map[string]bool // names a method matcher must reject (js keywords)
	qmethodRe     *regexp.Regexp  // qualified: "Type::method(" (c++)
	varRe         *regexp.Regexp
	attrRe        *regexp.Regexp // class-attribute style declarations (optional)
	importRe      *regexp.Regexp
	importRe2     *regexp.Regexp // secondary import pattern (optional)
	macroRe       *regexp.Regexp
	macroKind     symtab.Kind
	implRe        *regexp.Regexp // rust impl blocks

	varNeedsScope  bool // only harvest vars/fields while inside a type scope
	attrIndentStep int  // python/ruby: class-body indentation step
	ctorDetect     bool // constructor detection (java/c#/c++): name == enclosing class
	arrowFunc      bool // "const x = (...) =>" counts as a function (js/ts)
}

// fnResult is a matched function/method declaration.
type fnResult struct {
	name  string
	kind  symtab.Kind // optional override
	scope string      // optional scope override (c++ Type::method)
}

// varResult is a matched variable/constant/field declaration.
type varResult struct {
	name string
	kind symtab.Kind
}

// matchClass tries class-like rules in order; first hit wins.
func (s *genSpec) matchClass(code string) (struct {
	name string
	kind symtab.Kind
}, bool) {
	for _, r := range s.classRules {
		if name, ok := reFind(r.re, code); ok {
			return struct {
				name string
				kind symtab.Kind
			}{name, r.kind}, true
		}
	}
	return struct {
		name string
		kind symtab.Kind
	}{}, false
}

// matchFunc finds function/method declarations.
func (s *genSpec) matchFunc(code string) (fnResult, bool) {
	if s.funcRe != nil {
		if name, ok := reFind(s.funcRe, code); ok {
			return fnResult{name: name}, true
		}
	}
	if s.qmethodRe != nil {
		m := s.qmethodRe.FindStringSubmatch(code)
		if m != nil {
			return fnResult{name: m[2], kind: symtab.KindMethod, scope: m[1]}, true
		}
	}
	if s.methodRe != nil {
		m := s.methodRe.FindStringSubmatch(code)
		if m != nil {
			if s.methodExclude[strings.ToLower(m[1])] {
				return fnResult{}, false
			}
			return fnResult{name: m[1]}, true
		}
	}
	return fnResult{}, false
}

// matchVar finds variable/constant/field declarations.
func (s *genSpec) matchVar(code string) (varResult, bool) {
	if s.attrRe != nil {
		if m := s.attrRe.FindStringSubmatch(code); m != nil {
			return varResult{name: m[1], kind: symtab.KindField}, true
		}
	}
	if s.varRe != nil {
		m := s.varRe.FindStringSubmatch(code)
		if m == nil {
			return varResult{}, false
		}
		name := m[1]
		kind := symtab.KindVar
		if len(m) > 2 && m[2] != "" {
			kind = symtab.KindConst
		}
		if s.arrowFunc && (strings.Contains(code, "=>") || strings.Contains(code, "function")) {
			kind = symtab.KindFunc
		}
		return varResult{name: name, kind: kind}, true
	}
	return varResult{}, false
}

// matchImport extracts an imported module/package path, if any.
func (s *genSpec) matchImport(code string) string {
	if s.importRe != nil {
		if m := s.importRe.FindStringSubmatch(code); m != nil {
			for i := 1; i < len(m); i++ {
				if m[i] != "" {
					return m[i]
				}
			}
		}
	}
	if s.importRe2 != nil {
		if m := s.importRe2.FindStringSubmatch(code); m != nil {
			for i := 1; i < len(m); i++ {
				if m[i] != "" {
					return m[i]
				}
			}
		}
	}
	return ""
}

// matchImpl extracts the implementation target of a rust `impl` block.
func (s *genSpec) matchImpl(code string) (string, bool) {
	if s.implRe == nil {
		return "", false
	}
	m := s.implRe.FindStringSubmatch(code)
	if m == nil {
		return "", false
	}
	if len(m) > 2 && m[2] != "" {
		return m[2], true
	}
	return m[1], true
}

// scanState tracks multi-line lexical state while scanning a file.
type scanState struct {
	spec    *genSpec
	inBlock bool
	triple  string
}

// cleanLine returns the "code view" of a raw source line with comments and
// string literals blanked out (kept as spaces so column-ish regexes still
// behave), plus whether the line contained no code at all.
func (st *scanState) cleanLine(raw string) (code string, pure bool) {
	spec := st.spec
	var b strings.Builder
	b.Grow(len(raw))
	i, n := 0, len(raw)
	for i < n {
		switch {
		case st.inBlock:
			bi := strings.Index(raw[i:], spec.blockCmt[1])
			if bi < 0 {
				i = n // remainder is comment
			} else {
				i += bi + len(spec.blockCmt[1])
				st.inBlock = false
			}
		case st.triple != "":
			ti := strings.Index(raw[i:], st.triple)
			if ti < 0 {
				i = n // string continues on a later line
			} else {
				i += ti + len(st.triple)
				st.triple = ""
			}
		case len(spec.blockCmt) == 2 && spec.blockCmt[0] != "":
			bi := strings.Index(raw[i:], spec.blockCmt[0])
			if bi < 0 {
				b.WriteByte(raw[i])
				i++
			} else {
				b.WriteString(blankOf(raw[i : i+bi]))
				i += bi + len(spec.blockCmt[0])
				st.inBlock = true
			}
		case len(spec.triples) > 0 && startOfTriple(raw, i, spec):
			// handled below by scanning to the closing delimiter or EOL
			i = skipTriple(raw, i, spec, st)
		case st.lineCommentAt(raw, i) != "":
			i = n // rest of line is a comment
		case spec.quoteAt(raw, i) != 0:
			i = skipString(raw, i, spec)
		default:
			b.WriteByte(raw[i])
			i++
		}
	}
	code = b.String()
	pure = strings.TrimSpace(code) == ""
	return code, pure
}

// blankOf replaces non-space chars with spaces, keeping offsets stable.
func blankOf(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\t' {
			b.WriteByte('\t')
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// startOfTriple reports whether a triple-quote delimiter starts at i.
func startOfTriple(raw string, i int, spec *genSpec) bool {
	for _, t := range spec.triples {
		if strings.HasPrefix(raw[i:], t) {
			return true
		}
	}
	return false
}

// skipTriple consumes a triple-quoted string (which may span lines).
func skipTriple(raw string, i int, spec *genSpec, st *scanState) int {
	for _, t := range spec.triples {
		if !strings.HasPrefix(raw[i:], t) {
			continue
		}
		cl := strings.Index(raw[i+len(t):], t)
		if cl < 0 {
			st.triple = t
			return len(raw)
		}
		return i + len(t) + cl + len(t)
	}
	return i
}

// lineCommentAt returns the comment marker starting at i, if any.
func (st *scanState) lineCommentAt(raw string, i int) string {
	for _, c := range st.spec.lineCmts {
		if strings.HasPrefix(raw[i:], c) {
			return c
		}
	}
	return ""
}

// quoteAt returns the quote byte at position i if it opens a string literal.
func (spec *genSpec) quoteAt(raw string, i int) byte {
	c := raw[i]
	if !strings.ContainsRune(spec.quotes, rune(c)) {
		return 0
	}
	return c
}

// skipString consumes a quoted string starting at i.
func skipString(raw string, i int, spec *genSpec) int {
	q := raw[i]
	j := i + 1
	rawStr := isRawPrefix(raw, i, spec)
	for j < len(raw) {
		if rawStr {
			if raw[j] == q {
				return j + 1
			}
			j++
			continue
		}
		if raw[j] == '\\' {
			j += 2
			continue
		}
		if raw[j] == q {
			return j + 1
		}
		j++
	}
	return len(raw)
}

// isRawPrefix reports whether the characters immediately before position i
// form a raw/prefixed string prefix (all letters in the run belong to
// spec.rawPrefs), e.g. r"..." or b'...' in python.
func isRawPrefix(raw string, i int, spec *genSpec) bool {
	if i <= 0 || spec.rawPrefs == "" {
		return false
	}
	j := i - 1
	start := j
	for start >= 0 && isLetterByte(raw[start]) {
		start--
	}
	run := string(raw[start+1 : j+1])
	if run == "" {
		return false
	}
	for _, c := range run {
		if !strings.ContainsRune(spec.rawPrefs, c) {
			return false
		}
	}
	return true
}

// isLetterByte reports ASCII letters.
func isLetterByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// mustRe compiles a regexp, panicking on programmer error (specs are static).
func mustRe(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }
