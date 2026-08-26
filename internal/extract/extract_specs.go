package extract

import (
	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

// assignGuard is a RE2-safe postfix for assignment patterns: after "=" plus
// optional spaces, require end-of-line or a non-"=" character, excluding "=="
// (comparisons) without lookarounds.
const assignGuard = `=\s*(?:[^=]|$)`

var (
	// pythonSpec — indentation-scoped, def/class keywords.
	pythonSpec = &genSpec{
		lang:           lang.Python,
		lineCmts:       []string{"#"},
		quotes:         `"'`,
		triples:        []string{`"""`, `'''`},
		rawPrefs:       "rbf",
		brace:          false,
		attrIndentStep: 4,
		classRules: []classRule{
			{re: mustRe(`^\s*(?:async\s+)?class\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
		},
		funcRe:   mustRe(`^\s*(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		varRe:    mustRe(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*(?::[^=]*?)?` + assignGuard),
		importRe: mustRe(`^\s*(?:from\s+([A-Za-z0-9_.]+)\s+import|import\s+([A-Za-z0-9_.]+)\b)`),
	}

	// jsSpec — used for both JavaScript and TypeScript.
	jsSpec = &genSpec{
		lang:     lang.JavaScript,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:export\s+)?type\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=`), kind: symtab.KindType},
		},
		funcRe:        mustRe(`^\s*(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`),
		methodRe:      mustRe(`^\s*(?:export\s+)?(?:async\s+)?(?:get\s+|set\s+|static\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s*\([^)]*\)\s*(?::[^{]*)?\{`),
		methodExclude: controlKeywords(),
		varRe:         mustRe(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:=|:)`),
		arrowFunc:     true,
		importRe:      mustRe(`^\s*(?:import|export)\s+.*?from\s+['"]([^'"]+)['"]`),
		importRe2:     mustRe(`^\s*import\s+['"]([^'"]+)['"]`),
	}

	// javaSpec — modifier-heavy, all declarations end inside class scopes.
	javaSpec = &genSpec{
		lang:     lang.Java,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*package\s+([A-Za-z_][A-Za-z0-9_.]*);?`), kind: symtab.KindPackage},
			{re: mustRe(`^\s*(?:public|protected|private|static|final|abstract|sealed|non-sealed|strictfp|record)?\s*class\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*(?:public\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*(?:public\s+)?enum\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:public\s+)?record\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`), kind: symtab.KindStruct},
		},
		methodRe:      mustRe(`^\s*(?:(?:public|protected|private|static|final|abstract|synchronized|native|default)\s+)*(?:[\w<>,.?\[\]\s]*\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s*\([^)]*\)\s*(?:throws\s+[\w.,\s]+)?(?:\{|;)`),
		methodExclude: controlKeywords(),
		varRe:         mustRe(`^\s*(?:(?:public|protected|private|static|final)\s+)*(?:[\w<>,?\[\].]+\s+)([A-Za-z_$][A-Za-z0-9_$]*)\s*` + assignGuard),
		varNeedsScope: true,
		ctorDetect:    true,
		importRe:      mustRe(`^\s*import\s+(?:static\s+)?([\w.]+);?`),
	}

	// cSpec — C: structs, functions, #define macros.
	cSpec = &genSpec{
		lang:     lang.C,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*(?:typedef\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
			{re: mustRe(`^\s*(?:typedef\s+)?union\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
			{re: mustRe(`^\s*typedef\s+(?:struct|union|enum)?\s*[\w\s*]+\s+([A-Za-z_][A-Za-z0-9_]*)\s*;`), kind: symtab.KindType},
		},
		methodRe:  mustRe(`^\s*(?:[\w:<>*&\s]+?)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*\)\s*(?:const\s*)?(?:\{|;)`),
		varRe:     mustRe(`^\s*(?:(?:static|const|volatile|register|extern|inline|unsigned|signed|long|short)\s*)?(?:[\w:<>*&\s]+)\s+([A-Za-z_][A-Za-z0-9_]*)\s*` + assignGuard),
		macroRe:   mustRe(`^\s*#define\s+([A-Za-z_][A-Za-z0-9_]*)`),
		macroKind: symtab.KindMacro,
		importRe:  mustRe(`^\s*#include\s*[<"]([^>"]+)[>"]`),
	}

	// cppSpec — C++: classes, namespaces, qualified methods.
	cppSpec = &genSpec{
		lang:     lang.Cpp,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*(?:class|union)\s+([A-Za-z_][A-Za-z0-9_]*)\b(?:[^;]|$)`), kind: symtab.KindClass},
			{re: mustRe(`^\s*(?:typedef\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
			{re: mustRe(`^\s*namespace\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindPackage},
			{re: mustRe(`^\s*enum\s+(?:class\s+)?([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:typedef|using)\s+([A-Za-z_][A-Za-z0-9_:<>]*?)\s*=\s*[\w:<>*&\s]+`), kind: symtab.KindType},
		},
		methodRe:      mustRe(`^\s*(?:[\w:<>*&\s]+?)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*\)\s*(?:const\s*)?(?:\{|;)`),
		methodExclude: controlKeywords(),
		qmethodRe:     mustRe(`^\s*([A-Za-z_][\w:<>]*?)::([A-Za-z_~][A-Za-z0-9_]*)\s*\(`),
		varRe:         mustRe(`^\s*(?:(?:static|const|volatile|register|extern|inline|unsigned|signed|long|short|mutable)\s*)?(?:[\w:<>*&\s]+)\s+([A-Za-z_][A-Za-z0-9_]*)\s*` + assignGuard),
		ctorDetect:    true,
		macroRe:       mustRe(`^\s*#define\s+([A-Za-z_][A-Za-z0-9_]*)`),
		macroKind:     symtab.KindMacro,
		importRe:      mustRe(`^\s*#include\s*[<"]([^>"]+)[>"]`),
	}

	// csharpSpec.
	csharpSpec = &genSpec{
		lang:     lang.CSharp,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*namespace\s+([A-Za-z_.][A-Za-z0-9_.]*)\b`), kind: symtab.KindPackage},
			{re: mustRe(`^\s*(?:public|protected|private|internal|static|sealed|abstract|partial|readonly|ref|unsafe)?\s*class\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*(?:public|internal|protected|private)?\s*interface\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*(?:public|internal|protected|private)?\s*enum\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:public|internal|protected|private|readonly|ref)?\s*struct\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
			{re: mustRe(`^\s*(?:public|internal|protected|private)?\s*record\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
		},
		methodRe:      mustRe(`^\s*(?:(?:public|protected|private|internal|static|virtual|override|abstract|sealed|async|readonly|ref|new|partial|unsafe)\s+)*(?:[\w<>,.?\[\]\s]*\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*\)\s*(?:=>|\{|;)`),
		methodExclude: controlKeywords(),
		varRe:         mustRe(`^\s*(?:(?:public|protected|private|internal|static|readonly|const|volatile)\s+)*(?:[\w<>,?\[\]]+\s+)([A-Za-z_][A-Za-z0-9_]*)\s*(?:=|;)`),
		varNeedsScope: true,
		ctorDetect:    true,
		importRe:      mustRe(`^\s*using\s+(?:static\s+)?([\w.]+);?`),
	}

	// rustSpec.
	rustSpec = &genSpec{
		lang:     lang.Rust,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		rawPrefs: "br",
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
			{re: mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?enum\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?trait\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?type\s+([A-Za-z_][A-Za-z0-9_]*)\s*=`), kind: symtab.KindType},
			{re: mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindPackage},
		},
		funcRe:    mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?(?:extern\s+"[^"]*"\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		implRe:    mustRe(`^\s*(?:unsafe\s+)?impl(?:<[^>]*>)?\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:for\s+([A-Za-z_][A-Za-z0-9_]*))?`),
		varRe:     mustRe(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:const|static|let\s+mut|let|mut\s+mut|mut)?\s*([A-Za-z_][A-Za-z0-9_]*)\s*:`),
		macroRe:   mustRe(`^\s*macro_rules!\s*([A-Za-z_][A-Za-z0-9_]*)`),
		macroKind: symtab.KindMacro,
		importRe:  mustRe(`^\s*use\s+([A-Za-z_][A-Za-z0-9_]*)(?:::(?:[A-Za-z0-9_]+|self|super|crate|std))?`),
	}

	// rubySpec — indentation-scoped.
	rubySpec = &genSpec{
		lang:           lang.Ruby,
		lineCmts:       []string{"#"},
		quotes:         `"'`,
		brace:          false,
		attrIndentStep: 2,
		classRules: []classRule{
			{re: mustRe(`^\s*class\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*module\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindPackage},
		},
		funcRe:   mustRe(`^\s*def\s+([A-Za-z_][A-Za-z0-9_]*(?:[?!]|=)?)\s*`),
		varRe:    mustRe(`^\s*([A-Z][A-Z0-9_]*)\s*` + assignGuard),
		importRe: mustRe(`^\s*(?:require|require_relative)\s+['"]([^'"]+)['"]`),
	}

	// phpSpec.
	phpSpec = &genSpec{
		lang:     lang.PHP,
		lineCmts: []string{"//", "#"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*namespace\s+([\\A-Za-z0-9_]+);?`), kind: symtab.KindPackage},
			{re: mustRe(`^\s*(?:abstract\s+|final\s+)?class\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*interface\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*trait\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*enum\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindEnum},
		},
		funcRe:        mustRe(`^\s*(?:public|protected|private|static|final|abstract)?\s*function\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		varRe:         mustRe(`^\s*(?:public|protected|private|static|readonly)?\s*\$([A-Za-z_][A-Za-z0-9_]*)\s*(?:=|;)`),
		varNeedsScope: true,
		importRe:      mustRe(`^\s*use\s+([A-Za-z0-9_\\]+);?`),
	}

	// kotlinSpec.
	kotlinSpec = &genSpec{
		lang:     lang.Kotlin,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		triples:  []string{`"""`},
		rawPrefs: "r",
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*package\s+([A-Za-z_][A-Za-z0-9_.]*)\b`), kind: symtab.KindPackage},
			{re: mustRe(`^\s*(?:data\s+|sealed\s+|inner\s+|value\s+|abstract\s+|open\s+|final\s+|private\s+|public\s+|internal\s+|protected\s+)*class\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*(?:public\s+|internal\s+)?interface\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*enum\s+class\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:public\s+|internal\s+)?(?:data\s+)?object\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
		},
		funcRe:   mustRe(`^\s*(?:public|private|protected|internal|suspend|inline|tailrec|operator|infix|override|open|abstract|external|final)?\s*fun\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		varRe:    mustRe(`^\s*(?:public|private|protected|internal|lateinit|const|static)?\s*(?:val|var)\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?::|=)`),
		importRe: mustRe(`^\s*import\s+([\w.]+)`),
	}

	// swiftSpec.
	swiftSpec = &genSpec{
		lang:     lang.Swift,
		lineCmts: []string{"//"},
		blockCmt: [2]string{"/*", "*/"},
		quotes:   `"'`,
		triples:  []string{`"""`},
		brace:    true,
		classRules: []classRule{
			{re: mustRe(`^\s*(?:public|private|internal|final|open|@objc|@MainActor)?\s*(?:class|actor)\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
			{re: mustRe(`^\s*(?:public|private|internal|final)?\s*struct\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindStruct},
			{re: mustRe(`^\s*(?:public|private|internal)?\s*enum\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindEnum},
			{re: mustRe(`^\s*(?:public|private|internal)?\s*protocol\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindInterface},
			{re: mustRe(`^\s*(?:public|private|internal)?\s*extension\s+([A-Za-z_][A-Za-z0-9_]*)\b`), kind: symtab.KindClass},
		},
		funcRe:   mustRe(`^\s*(?:public|private|internal|fileprivate|static|class|override|mutating|nonmutating|async)?\s*func\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		varRe:    mustRe(`^\s*(?:public|private|internal|fileprivate|static|class|override)?\s*(?:let|var)\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:=|:)`),
		importRe: mustRe(`^\s*import\s+([A-Za-z0-9_.]+)\b`),
	}
)

// controlKeywords are statement keywords that must never be treated as
// methods by the optionally-typed method matchers (js/ts/java/c#/c++).
func controlKeywords() map[string]bool {
	return map[string]bool{
		"if": true, "for": true, "while": true, "switch": true, "catch": true,
		"finally": true, "return": true, "new": true, "typeof": true, "instanceof": true,
		"case": true, "import": true, "export": true, "in": true, "of": true,
		"do": true, "else": true, "try": true, "throw": true, "yield": true,
		"await": true, "with": true, "debugger": true, "void": true, "delete": true,
		"foreach": true, "lock": true, "using": true, "synchronized": true,
		"default": true, "continue": true, "break": true, "ref": true, "out": true,
		"not": true, "and": true, "or": true, "is": true, "as": true, "when": true,
		"match": true, "unsafe": true, "checked": true, "unchecked": true,
	}
}
