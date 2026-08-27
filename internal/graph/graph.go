// Package graph implements the in-memory knowledge graph of a codebase:
// symbols, files, caller/callee edges, imports and a ranked search index
// (TF-IDF + fuzzy name matching), all with zero third-party dependencies.
package graph

import (
	"sort"
	"strings"
	"sync"

	"github.com/codesage/codesage/internal/symtab"
)

// Hit is one ranked search result.
type Hit struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Lang     string  `json:"lang"`
	File     string  `json:"file"`
	Line     int     `json:"line"`
	Scope    string  `json:"scope,omitempty"`
	Exported bool    `json:"exported"`
	Score    float64 `json:"score"`
	Why      string  `json:"why,omitempty"`
}

// Stats describes the indexed corpus.
type Stats struct {
	Files       int            `json:"files"`
	Symbols     int            `json:"symbols"`
	Languages   map[string]int `json:"languages"`
	TopImports  []NameCount    `json:"topImports"`
	ByKind      map[string]int `json:"byKind"`
	Exported    int            `json:"exported"`
	Directories int            `json:"directories"`
}

// NameCount is a generic name→count pair for stats output.
type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Graph is a thread-safe symbol graph.
type Graph struct {
	mu        sync.RWMutex
	nodes     map[string]*symtab.Symbol
	byName    map[string][]string // lower-name → ids
	byExact   map[string][]string // exact name → ids
	files     map[string]*symtab.FileInfo
	dirs      map[string]struct{}
	callers   map[string][]string // calleeID → callerIDs
	callees   map[string][]string // callerID → calleeIDs
	importsTo map[string][]string // import string → file paths
	importsBy map[string][]string // file path → import strings

	term  *termIndex // search index
	delta int        // mutations since last term rebuild

	pendingRefs []pendingRef // refs whose targets were not yet indexed
}

// pendingRef remembers an unresolved "from → name" reference so edges can be
// completed once the target symbol arrives (add order is arbitrary).
type pendingRef struct {
	from string // caller symbol id
	to   string // unresolved target name
}

// New creates an empty graph.
func New() *Graph {
	return &Graph{
		nodes:     make(map[string]*symtab.Symbol),
		byName:    make(map[string][]string),
		byExact:   make(map[string][]string),
		files:     make(map[string]*symtab.FileInfo),
		dirs:      make(map[string]struct{}),
		callers:   make(map[string][]string),
		callees:   make(map[string][]string),
		importsTo: make(map[string][]string),
		importsBy: make(map[string][]string),
		term:      newTermIndex(),
	}
}

// Len returns the number of symbols.
func (g *Graph) Len() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.nodes)
}

// FileCount returns the number of indexed files.
func (g *Graph) FileCount() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.files)
}

// Has reports whether a node with the exact id exists in the graph.
func (g *Graph) Has(id string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.nodes[id]
	return ok
}

// AddFile records or replaces a file entry.
func (g *Graph) AddFile(fi *symtab.FileInfo) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[fi.Path] = fi
}

// HasFile reports whether path was indexed.
func (g *Graph) HasFile(path string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	_, ok := g.files[path]
	return ok
}

// File returns the FileInfo for path.
func (g *Graph) File(path string) (*symtab.FileInfo, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	fi, ok := g.files[path]
	return fi, ok
}

// Files returns a shallow copy of all file entries.
func (g *Graph) Files() []*symtab.FileInfo {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]*symtab.FileInfo, 0, len(g.files))
	for _, fi := range g.files {
		out = append(out, fi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// AddSymbol inserts or replaces a symbol, maintaining name indexes and
// caller/callee edges derived from its references.
func (g *Graph) AddSymbol(s *symtab.Symbol) {
	g.mu.Lock()
	defer g.mu.Unlock()

	// Withdraw previous edges of this symbol if it is being replaced
	// (incremental re-index of a changed file).
	if old, ok := g.nodes[s.ID]; ok {
		g.withdrawEdgesLocked(old)
	}

	g.nodes[s.ID] = s
	lower := strings.ToLower(s.Name)
	g.byExact[s.Name] = appendUnique(g.byExact[s.Name], s.ID)
	g.byName[lower] = appendSortedUnique(g.byName[lower], s.ID)

	// Edge construction.
	for _, r := range s.Refs {
		if r.To == "" {
			continue
		}
		switch r.Kind {
		case symtab.RefCall, symtab.RefUse:
			targets := g.resolveLocked(r.To, s)
			if len(targets) == 0 {
				// target may arrive later (files are indexed in any order)
				g.pendingRefs = append(g.pendingRefs, pendingRef{from: s.ID, to: r.To})
				continue
			}
			for _, tid := range targets {
				g.callees[s.ID] = appendUnique(g.callees[s.ID], tid)
				g.callers[tid] = appendUnique(g.callers[tid], s.ID)
			}
		}
	}

	// Index tokens for search.
	g.term.addDoc(s)
	g.delta++
}

// resolveLocked finds candidate target ids for a reference inside scope s.
func (g *Graph) resolveLocked(name string, _ *symtab.Symbol) []string {
	if ids, ok := g.byExact[name]; ok {
		return ids
	}
	return g.byName[strings.ToLower(name)]
}

// AddImportFile records the set of imports for a file path, replacing any
// previous set (so re-indexing a changed file does not leak stale edges).
func (g *Graph) AddImportFile(path string, imports []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, old := range g.importsBy[path] {
		g.importsTo[old] = removeValue(g.importsTo[old], path)
	}
	g.importsBy[path] = dedupe(imports)
	for _, im := range imports {
		g.importsTo[im] = appendUnique(g.importsTo[im], path)
	}
}

// ResolvePending completes call/use edges whose target symbols were added
// after their callers. Returns the number of edges resolved. Call after bulk
// loads (snapshot restore, indexing pass). Idempotent.
func (g *Graph) ResolvePending() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	var rest []pendingRef
	for _, pr := range g.pendingRefs {
		src, ok := g.nodes[pr.from]
		if !ok {
			continue // source disappeared; drop the request
		}
		targets := g.resolveLocked(pr.to, src)
		if len(targets) == 0 {
			rest = append(rest, pr)
			continue
		}
		for _, tid := range targets {
			g.callees[pr.from] = appendUnique(g.callees[pr.from], tid)
			g.callers[tid] = appendUnique(g.callers[tid], pr.from)
		}
		n++
	}
	g.pendingRefs = rest
	return n
}

// Importers lists files importing the given module/package name.
func (g *Graph) Importers(name string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return append([]string(nil), g.importsTo[name]...)
}

// MarkDir records a directory path (for stats).
func (g *Graph) MarkDir(dir string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dirs[dir] = struct{}{}
}

// Symbol returns the symbol with the given id.
func (g *Graph) Symbol(id string) (*symtab.Symbol, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	s, ok := g.nodes[id]
	return s, ok
}

// RemoveSymbol deletes a symbol and every edge referencing it.
func (g *Graph) RemoveSymbol(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	old, ok := g.nodes[id]
	if !ok {
		return false
	}
	g.withdrawEdgesLocked(old)
	delete(g.nodes, id)
	g.term.removeDoc(id)
	g.delta++
	return true
}

// RemoveFile drops the file entry and all symbols belonging to it.
// Returns the number of symbols removed.
func (g *Graph) RemoveFile(path string) int {
	var ids []string
	g.mu.RLock()
	for id, s := range g.nodes {
		if s.File == path {
			ids = append(ids, id)
		}
	}
	g.mu.RUnlock()

	for _, id := range ids {
		g.RemoveSymbol(id)
	}
	g.mu.Lock()
	delete(g.files, path)
	for _, imps := range g.importsBy[path] {
		g.importsTo[imps] = removeValue(g.importsTo[imps], path)
	}
	delete(g.importsBy, path)
	g.mu.Unlock()
	return len(ids)
}

// Dirs returns sorted indexed directory paths.
func (g *Graph) Dirs() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]string, 0, len(g.dirs))
	for d := range g.dirs {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// SymbolsNamed returns all symbols with the exact name (optionally
// case-insensitive).
func (g *Graph) SymbolsNamed(name string, caseInsensitive bool) []*symtab.Symbol {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var ids []string
	if caseInsensitive {
		ids = g.byName[strings.ToLower(name)]
	} else {
		ids = g.byExact[name]
		if len(ids) == 0 {
			ids = g.byName[strings.ToLower(name)]
		}
	}
	out := make([]*symtab.Symbol, 0, len(ids))
	for _, id := range ids {
		if s, ok := g.nodes[id]; ok {
			out = append(out, s)
		}
	}
	return out
}

// AllSymbols returns a snapshot of every symbol.
func (g *Graph) AllSymbols() []*symtab.Symbol {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]*symtab.Symbol, 0, len(g.nodes))
	for _, s := range g.nodes {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Callers returns symbols that (transitively, up to depth) reference id.
func (g *Graph) Callers(id string, depth int) []*symtab.Symbol {
	g.ResolvePending() // complete edges first (idempotent)
	return g.breadth(id, depth, func(x string) []string {
		return g.snapshotCallers(x)
	})
}

// Callees returns symbols referenced by id, up to depth.
func (g *Graph) Callees(id string, depth int) []*symtab.Symbol {
	g.ResolvePending() // complete edges first (idempotent)
	return g.breadth(id, depth, func(x string) []string {
		return g.snapshotCallees(x)
	})
}

func (g *Graph) snapshotCallers(id string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return append([]string(nil), g.callers[id]...)
}

func (g *Graph) snapshotCallees(id string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return append([]string(nil), g.callees[id]...)
}

// breadth performs a BFS over edge maps, returning unique symbols.
func (g *Graph) breadth(start string, depth int, edges func(id string) []string) []*symtab.Symbol {
	if depth <= 0 {
		depth = 1
	}
	seen := map[string]bool{start: true}
	level := []string{start}
	var outIDs []string
	for d := 0; d < depth && len(level) > 0; d++ {
		var next []string
		for _, id := range level {
			for _, e := range edges(id) {
				if seen[e] {
					continue
				}
				seen[e] = true
				outIDs = append(outIDs, e)
				next = append(next, e)
			}
		}
		level = next
	}
	out := make([]*symtab.Symbol, 0, len(outIDs))
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, id := range outIDs {
		if s, ok := g.nodes[id]; ok {
			out = append(out, s)
		}
	}
	return out
}

// withdrawEdgesLocked removes every edge that references the given symbol.
func (g *Graph) withdrawEdgesLocked(s *symtab.Symbol) {
	// Remove s as a callee (i.e. s.ID in callers lists).
	for _, calleeID := range g.callees[s.ID] {
		g.callers[calleeID] = removeValue(g.callers[calleeID], s.ID)
		if len(g.callers[calleeID]) == 0 {
			delete(g.callers, calleeID)
		}
	}
	delete(g.callees, s.ID)

	// Remove s as a caller (i.e. s.ID in callees lists of its targets).
	for _, tid := range g.callers[s.ID] {
		g.callees[tid] = removeValue(g.callees[tid], s.ID)
		if len(g.callees[tid]) == 0 {
			delete(g.callees, tid)
		}
	}
	delete(g.callers, s.ID)

	// Clean name indexes (only if mapping to this id).
	g.byExact[s.Name] = removeValue(g.byExact[s.Name], s.ID)
	if len(g.byExact[s.Name]) == 0 {
		delete(g.byExact, s.Name)
	}
	lower := strings.ToLower(s.Name)
	g.byName[lower] = removeValue(g.byName[lower], s.ID)
	if len(g.byName[lower]) == 0 {
		delete(g.byName, lower)
	}
}

// Stats aggregates indexing statistics.
func (g *Graph) Stats() Stats {
	g.mu.RLock()
	defer g.mu.RUnlock()

	langs := make(map[string]int)
	kinds := make(map[string]int)
	exported := 0
	for _, s := range g.nodes {
		langs[string(s.Lang)]++
		kinds[s.Kind.String()]++
		if s.Exported {
			exported++
		}
	}

	importCounts := make(map[string]int)
	for _, imps := range g.importsBy {
		for _, im := range imps {
			importCounts[im]++
		}
	}
	top := make([]NameCount, 0, len(importCounts))
	for name, c := range importCounts {
		top = append(top, NameCount{Name: name, Count: c})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].Count > top[j].Count })
	if len(top) > 20 {
		top = top[:20]
	}

	return Stats{
		Files:       len(g.files),
		Symbols:     len(g.nodes),
		Languages:   langs,
		TopImports:  top,
		ByKind:      kinds,
		Exported:    exported,
		Directories: len(g.dirs),
	}
}

// Dump is the serializable representation of the graph.
type Dump struct {
	Symbols []*symtab.Symbol
	Files   []*symtab.FileInfo
	Dirs    []string
}

// Marshal returns a gob-friendly snapshot of the graph.
func (g *Graph) Marshal() Dump {
	return Dump{Symbols: g.AllSymbols(), Files: g.Files(), Dirs: g.Dirs()}
}

// Unmarshal rebuilds a graph from a snapshot produced by Marshal.
func Unmarshal(d Dump) *Graph {
	g := New()
	for _, s := range d.Symbols {
		if s != nil {
			g.AddSymbol(s)
		}
	}
	for _, fi := range d.Files {
		if fi != nil {
			g.files[fi.Path] = fi
			if len(fi.Imports) > 0 {
				g.AddImportFile(fi.Path, fi.Imports)
			}
		}
	}
	for _, dir := range d.Dirs {
		if dir != "" {
			g.dirs[dir] = struct{}{}
		}
	}
	g.ResolvePending() // fix cross-file edges regardless of snapshot order
	return g
}

// -- small slice helpers --------------------------------------------

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func appendSortedUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	list = append(list, v)
	sort.Strings(list)
	return list
}

func removeValue(list []string, v string) []string {
	out := list[:0]
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
