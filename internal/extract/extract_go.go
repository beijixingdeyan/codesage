package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

// goScanner extracts symbols from Go files using the real parser — the only
// extractor with 100% exact semantics (no heuristics needed).
type goScanner struct{}

// Lang implements Scanner.
func (goScanner) Lang() lang.Lang { return lang.Go }

// Extract implements Scanner. It performs two passes over the AST:
// 1) collect package-level declarations (functions, types, vars, consts);
// 2) harvest call/use references from each function body.
func (goScanner) Extract(path string, data []byte) (*symtab.Result, error) {
	res := &symtab.Result{Path: path, Lang: symtab.Lang(lang.Go), Bytes: int64(len(data)), Lines: countLines(data)}

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, data,
		parser.ParseComments|parser.SkipObjectResolution|parser.AllErrors)
	if err != nil {
		// AllErrors → partial AST is still returned; keep partial results and
		// surface the syntax problems to the caller.
		res.Errors = append(res.Errors, err.Error())
	}
	if f == nil || f.Name == nil {
		return res, nil
	}

	pkgName := f.Name.Name
	pos := fset.Position

	res.Symbols = append(res.Symbols, symtab.Symbol{
		ID:       symtab.NewID(path, 1, "package "+pkgName),
		Name:     pkgName,
		Kind:     symtab.KindPackage,
		Lang:     symtab.Lang(lang.Go),
		File:     path,
		Line:     1,
		Col:      1,
		Scope:    "",
		Exported: true,
	})

	for _, imp := range f.Imports {
		if imp.Path == nil {
			continue
		}
		impPath := strings.Trim(imp.Path.Value, `"`)
		res.Imports = append(res.Imports, impPath)
		p := pos(imp.Pos())
		res.Symbols = append(res.Symbols, symtab.Symbol{
			ID:       symtab.NewID(path, p.Line, impPath),
			Name:     impPath,
			Kind:     symtab.KindImport,
			Lang:     symtab.Lang(lang.Go),
			File:     path,
			Line:     p.Line,
			Col:      p.Column,
			Exported: true,
		})
	}

	// top tracks package-level names for reference resolution.
	top := make(map[string]bool)
	fnBySym := make(map[int]*ast.FuncDecl) // index into res.Symbols

	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			s := funcDeclToSymbol(d, path, pkgName, pos)
			idx := len(res.Symbols)
			res.Symbols = append(res.Symbols, s)
			fnBySym[idx] = d
			top[strings.ToLower(s.Name)] = true
		case *ast.GenDecl:
			for _, s := range genDeclToSymbols(d, path, pkgName, pos) {
				res.Symbols = append(res.Symbols, s)
				top[strings.ToLower(s.Name)] = true
			}
		}
	}

	// Attach fields/methods as children of their enclosing type.
	res.Symbols = attachChildren(res.Symbols)

	// Pass 2: references.
	for idx, fn := range fnBySym {
		res.Symbols[idx].Refs = collectGoRefs(fn, top, pos)
	}

	return res, nil
}

func funcDeclToSymbol(fn *ast.FuncDecl, path, pkgName string, pos func(token.Pos) token.Position) symtab.Symbol {
	name := fn.Name.Name
	kind := symtab.KindFunc
	scope := pkgName
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		scope = typeName(fn.Recv.List[0].Type)
		kind = symtab.KindMethod
	}
	start := pos(fn.Pos())
	end := pos(fn.End())
	return symtab.Symbol{
		ID:       symtab.NewID(path, start.Line, name),
		Name:     name,
		Kind:     kind,
		Lang:     symtab.Lang(lang.Go),
		File:     path,
		Line:     start.Line,
		Col:      start.Column,
		EndLine:  end.Line,
		EndCol:   end.Column,
		Scope:    scope,
		Doc:      docText(fn.Doc),
		Exported: token.IsExported(name),
	}
}

func genDeclToSymbols(d *ast.GenDecl, path, pkgName string, pos func(token.Pos) token.Position) []symtab.Symbol {
	var out []symtab.Symbol
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			start := pos(s.Pos())
			kind := symtab.KindType
			switch s.Type.(type) {
			case *ast.StructType:
				kind = symtab.KindStruct
			case *ast.InterfaceType:
				kind = symtab.KindInterface
			}
			doc := docText(s.Doc)
			if doc == "" {
				// fall back to the GenDecl-level comment (common when the
				// comment sits directly above `type ...`)
				doc = docText(d.Doc)
			}
			typeSym := symtab.Symbol{
				ID:       symtab.NewID(path, start.Line, s.Name.Name),
				Name:     s.Name.Name,
				Kind:     kind,
				Lang:     symtab.Lang(lang.Go),
				File:     path,
				Line:     start.Line,
				Col:      start.Column,
				Scope:    pkgName,
				Doc:      doc,
				Exported: token.IsExported(s.Name.Name),
			}
			out = append(out, typeSym)

			// Member harvesting for struct/interface.
			switch t := s.Type.(type) {
			case *ast.StructType:
				for _, f := range t.Fields.List {
					for _, n := range f.Names {
						p := pos(n.Pos())
						out = append(out, symtab.Symbol{
							ID:       symtab.NewID(path, p.Line, n.Name),
							Name:     n.Name,
							Kind:     symtab.KindField,
							Lang:     symtab.Lang(lang.Go),
							File:     path,
							Line:     p.Line,
							Col:      p.Column,
							Scope:    s.Name.Name,
							Exported: token.IsExported(n.Name),
						})
					}
				}
			case *ast.InterfaceType:
				for _, m := range t.Methods.List {
					if len(m.Names) == 0 {
						continue // embedded interface
					}
					for _, n := range m.Names {
						p := pos(n.Pos())
						out = append(out, symtab.Symbol{
							ID:       symtab.NewID(path, p.Line, n.Name),
							Name:     n.Name,
							Kind:     symtab.KindMethod,
							Lang:     symtab.Lang(lang.Go),
							File:     path,
							Line:     p.Line,
							Col:      p.Column,
							Scope:    s.Name.Name,
							Exported: token.IsExported(n.Name),
						})
					}
				}
			}
		case *ast.ValueSpec:
			kind := symtab.KindVar
			if d.Tok == token.CONST {
				kind = symtab.KindConst
			}
			for _, n := range s.Names {
				if n.Name == "_" {
					continue // blank identifier is not a symbol
				}
				p := pos(n.Pos())
				out = append(out, symtab.Symbol{
					ID:       symtab.NewID(path, p.Line, n.Name),
					Name:     n.Name,
					Kind:     kind,
					Lang:     symtab.Lang(lang.Go),
					File:     path,
					Line:     p.Line,
					Col:      p.Column,
					Scope:    pkgName,
					Exported: token.IsExported(n.Name),
				})
			}
		}
	}
	return out
}

// typeName strips pointers/parens/arrays from a receiver type expression.
func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.ParenExpr:
		return typeName(t.X)
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	default:
		return ""
	}
}

// docText returns the first doc comment line, cleaned.
func docText(g *ast.CommentGroup) string {
	if g == nil || len(g.List) == 0 {
		return ""
	}
	line := g.List[0].Text
	line = strings.TrimSpace(strings.TrimPrefix(line, "//"))
	line = strings.TrimSpace(strings.TrimPrefix(line, "/*"))
	line = strings.TrimSpace(strings.TrimSuffix(line, "*/"))
	return limitLen(line, 200)
}

// attachChildren links method/field symbols to their enclosing type symbol.
func attachChildren(syms []symtab.Symbol) []symtab.Symbol {
	typeIdx := make(map[string][]int) // type name → symbol indexes
	for i := range syms {
		s := &syms[i]
		switch s.Kind {
		case symtab.KindStruct, symtab.KindInterface, symtab.KindType, symtab.KindClass:
			if s.Scope == "" {
				typeIdx[s.Name] = append(typeIdx[s.Name], i)
			}
		}
	}
	for i := range syms {
		s := &syms[i]
		if (s.Kind == symtab.KindMethod || s.Kind == symtab.KindField) && s.Scope != "" {
			for _, ti := range typeIdx[s.Scope] {
				ts := &syms[ti]
				ts.Children = appendIfMissing(ts.Children, s.ID)
			}
		}
	}
	return syms
}

// collectGoRefs walks a function body and gathers call/use references to
// package-level names, skipping local variables, receiver/params and builtins.
func collectGoRefs(fn *ast.FuncDecl, top map[string]bool, pos func(token.Pos) token.Position) []symtab.Ref {
	locals := make(map[string]bool)
	if fn.Recv != nil {
		for _, f := range fn.Recv.List {
			collectIdents(f.Names, locals)
		}
	}
	if fn.Type.Params != nil {
		for _, f := range fn.Type.Params.List {
			collectIdents(f.Names, locals)
		}
	}
	if fn.Type.Results != nil {
		for _, f := range fn.Type.Results.List {
			collectIdents(f.Names, locals)
		}
	}

	var refs []symtab.Ref
	ast.Inspect(fn, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			// nested closure: its params are locals too (best effort)
			if x.Type.Params != nil {
				for _, f := range x.Type.Params.List {
					collectIdents(f.Names, locals)
				}
			}
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, e := range x.Lhs {
					if id, ok := unparen(e).(*ast.Ident); ok && id.Name != "_" {
						locals[id.Name] = true
					}
				}
			}
		case *ast.GenDecl:
			if x.Tok == token.VAR || x.Tok == token.CONST {
				for _, s := range x.Specs {
					if vs, ok := s.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							if n.Name != "_" {
								locals[n.Name] = true
							}
						}
					}
				}
			}
		case *ast.RangeStmt:
			if id, ok := x.Key.(*ast.Ident); ok && id.Name != "_" {
				locals[id.Name] = true
			}
			if id, ok := x.Value.(*ast.Ident); ok && id.Name != "_" {
				locals[id.Name] = true
			}
		case *ast.TypeSwitchStmt:
			if as, ok := x.Assign.(*ast.AssignStmt); ok && len(as.Lhs) > 0 {
				if id, ok := unparen(as.Lhs[0]).(*ast.Ident); ok && id.Name != "_" {
					locals[id.Name] = true
				}
			}
		case *ast.CallExpr:
			name := callTarget(x.Fun)
			if name != "" && !isBuiltin(name) {
				p := pos(x.Pos())
				refs = append(refs, symtab.Ref{
					Kind: symtab.RefCall,
					To:   name,
					Line: p.Line,
					Col:  p.Column,
				})
			}
		case *ast.Ident:
			if x.Name == "_" || locals[x.Name] || isBuiltin(x.Name) {
				return true
			}
			if top[strings.ToLower(x.Name)] {
				p := pos(x.Pos())
				refs = append(refs, symtab.Ref{
					Kind: symtab.RefUse,
					To:   x.Name,
					Line: p.Line,
					Col:  p.Column,
				})
			}
		}
		return true
	})
	return refs
}

func collectIdents(names []*ast.Ident, into map[string]bool) {
	for _, n := range names {
		if n != nil && n.Name != "_" {
			into[n.Name] = true
		}
	}
}

// unparen unwraps surrounding parentheses from an expression.
func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

// callTarget returns the callee name of a call expression: "foo(...)" → foo,
// "x.obj.Method(...)" → Method, "pkg.Func(...)" → Func.
func callTarget(fun ast.Expr) string {
	switch t := fun.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.IndexExpr:
		return callTarget(t.X)
	case *ast.IndexListExpr:
		return callTarget(t.X)
	default:
		return ""
	}
}

// isBuiltin reports common Go predeclared identifiers to reduce use-ref noise.
var builtins = map[string]bool{
	"make": true, "new": true, "len": true, "cap": true, "append": true,
	"copy": true, "delete": true, "panic": true, "recover": true,
	"print": true, "println": true, "string": true, "bool": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "byte": true, "rune": true, "float32": true, "float64": true,
	"complex64": true, "complex128": true, "error": true, "any": true,
	"nil": true, "true": true, "false": true, "iota": true, "comparable": true,
}

func isBuiltin(name string) bool { return builtins[name] }

func limitLen(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func appendIfMissing(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
