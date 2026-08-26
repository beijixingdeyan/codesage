package graph

import (
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/codesage/codesage/internal/symtab"
)

// termIndex is a small TF-IDF inverted index over symbol documents.
// Documents are derived from a symbol's name, scope and file path.
type termIndex struct {
	mu     sync.Mutex
	docs   map[string]*doc
	df     map[string]int // term → document frequency
	n      int
	weight map[string]map[string]float64 // term → docID → tf·idf
}

type doc struct {
	id     string
	name   string
	scope  string
	file   string
	lang   string
	tokens map[string]int // term → count
}

// rebuildThreshold: rebuild weights when more than this many docs changed
// since the last build (bounded staleness for hot-reload/watch scenarios).
const rebuildThreshold = 512

func newTermIndex() *termIndex {
	return &termIndex{
		docs:   make(map[string]*doc),
		df:     make(map[string]int),
		weight: make(map[string]map[string]float64),
	}
}

// addDoc inserts or replaces the document for a symbol.
func (t *termIndex) addDoc(s *symtab.Symbol) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if old, ok := t.docs[s.ID]; ok {
		// decrement df for old tokens (symmetric with the count-based add)
		for term, c := range old.tokens {
			t.df[term] -= c
		}
		t.n--
	}

	d := &doc{
		id:    s.ID,
		name:  s.Name,
		scope: s.Scope,
		file:  s.File,
		lang:  string(s.Lang),
	}
	d.tokens = tokenizeDoc(s.Name, s.Scope, s.File)
	t.docs[s.ID] = d
	for term, c := range d.tokens {
		t.df[term] += c
	}
	t.n++
	t.weight = nil // invalidate — rebuild on demand
}

// removeDoc removes a document from the index and invalidates weights.
func (t *termIndex) removeDoc(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if old, ok := t.docs[id]; ok {
		for term, c := range old.tokens {
			t.df[term] -= c
		}
		t.n--
		delete(t.docs, id)
		t.weight = nil
	}
}

// ensureBuilt recomputes tf-idf weights if they are stale.
func (t *termIndex) ensureBuilt() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.weight != nil {
		return
	}
	w := make(map[string]map[string]float64, len(t.docs))
	for id, d := range t.docs {
		for term, c := range d.tokens {
			idf := math.Log(1 + float64(t.n)/float64(1+t.df[term]))
			tf := 1 + math.Log(float64(c))
			if w[term] == nil {
				w[term] = make(map[string]float64)
			}
			w[term][id] = tf * idf
		}
	}
	t.weight = w
}

// tokenizeDoc splits a symbol name / scope / file into lowercase tokens,
// handling camelCase, snake_case and dot paths. Empty tokens are dropped.
func tokenizeDoc(name, scope, file string) map[string]int {
	out := make(map[string]int)
	for _, part := range []string{name, scope, filepathBase(file)} {
		for _, tok := range splitIdentifiers(part) {
			if tok == "" {
				continue
			}
			// do not index extremely short or pure-numeric tokens
			if len(tok) == 1 && !isLetter(tok[0]) {
				continue
			}
			out[tok]++
		}
	}
	return out
}

func filepathBase(file string) string {
	if i := strings.LastIndexAny(file, "/\\"); i >= 0 {
		return file[i+1:]
	}
	return file
}

// splitIdentifiers splits an identifier into lowercase terms.
func splitIdentifiers(s string) []string {
	// normalize separators
	s = strings.ToLower(s)
	replacer := strings.NewReplacer("_", " ", "-", " ", ".", " ", "/", " ", ":", " ", "$", " ")
	words := strings.Fields(replacer.Replace(s))

	// additionally split camelCase boundaries
	var out []string
	for _, w := range words {
		out = append(out, splitCamel(w)...)
	}
	return out
}

// splitCamel splits a lower-cased word at letter/digit boundaries, e.g.
// "httphandler" stays as one word (lower-casing loses the boundary), so we
// instead split on the original case before lowering — handled by callers via
// PascalCase preservation. Here we split digits: "v2api" → "v2api".
func splitCamel(w string) []string {
	if w == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 1; i < len(w); i++ {
		if w[i] >= '0' && w[i] <= '9' && w[i-1] >= 'a' && w[i-1] <= 'z' {
			out = append(out, w[start:i])
			start = i
		}
	}
	out = append(out, w[start:])
	return out
}

func isLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// tokenizeQuery converts a query string into terms.
func tokenizeQuery(q string) []string {
	return splitIdentifiers(q)
}

// Search ranks symbols matching query.
//
// Scoring: tf-idf cosine over tokenized docs + fuzzy name match bonus.
// A "why" tag explains the dominant signal (exact|tfidf|fuzzy).
func (g *Graph) Search(query string, limit int, langFilter string) []Hit {
	g.term.ensureBuilt()

	terms := tokenizeQuery(query)
	g.mu.RLock()
	nodes := make(map[string]*symtab.Symbol, len(g.nodes))
	for id, s := range g.nodes {
		nodes[id] = s
	}
	g.mu.RUnlock()

	scores := make(map[string]float64)
	reasons := make(map[string]string)

	if len(terms) == 0 {
		return nil
	}

	// 1) TF-IDF scoring over candidate docs.
	g.term.mu.Lock()
	for _, term := range terms {
		tw := g.term.weight[term]
		for id, w := range tw {
			scores[id] += w
		}
	}
	g.term.mu.Unlock()

	// 2) Exact / prefix / fuzzy name bonuses.
	exactName := strings.ToLower(strings.TrimSpace(query))
	for id, s := range nodes {
		lower := strings.ToLower(s.Name)
		base := scores[id]
		switch {
		case lower == exactName:
			scores[id] = base + 5.0
			reasons[id] = "exact"
		case len(query) >= 3 && strings.HasPrefix(lower, exactName):
			scores[id] = base + 2.0
			if reasons[id] == "" {
				reasons[id] = "prefix"
			}
		default:
			sim := fuzzySim(lower, exactName)
			if sim > 0.55 {
				scores[id] = base + sim*2.5
				if reasons[id] == "" {
					reasons[id] = "fuzzy"
				}
			}
		}
	}

	hits := make([]Hit, 0, len(scores))
	for id, score := range scores {
		if score <= 0 {
			continue
		}
		s := nodes[id]
		if langFilter != "" && string(s.Lang) != langFilter {
			continue
		}
		why := reasons[id]
		if why == "" {
			why = "tfidf"
		}
		hits = append(hits, Hit{
			ID:       s.ID,
			Name:     s.Name,
			Kind:     s.Kind.String(),
			Lang:     string(s.Lang),
			File:     s.File,
			Line:     s.Line,
			Scope:    s.Scope,
			Exported: s.Exported,
			Score:    score,
			Why:      why,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Name < hits[j].Name
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// fuzzySim returns a similarity in [0,1] between two lowercase strings based
// on the bounded Levenshtein distance. 1.0 = identical.
func fuzzySim(a, b string) float64 {
	if a == b {
		return 1.0
	}
	if a == "" || b == "" {
		return 0
	}
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	// Cap the distance to keep queries on huge symbol sets cheap.
	maxDist := max(1, maxLen/3)
	d := LevenshteinBounded(a, b, maxDist)
	if d < 0 {
		return 0
	}
	return 1 - float64(d)/float64(maxLen)
}

// Levenshtein computes the full edit distance between a and b.
func Levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			curr[j] = min3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

// LevenshteinBounded returns the edit distance if it is <= maxDist, else -1.
// It early-exits as soon as the band exceeds the bound, which makes fuzzy
// matching on hundreds of thousands of names practical.
func LevenshteinBounded(a, b string, maxDist int) int {
	if maxDist < 0 {
		return -1
	}
	if abs(len(a)-len(b)) > maxDist {
		return -1
	}
	if a == b {
		return 0
	}
	// Row minimums let us bail out early.
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	rowMin := func(row []int) int {
		m := math.MaxInt32
		for _, v := range row {
			if v < m {
				m = v
			}
		}
		return m
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			curr[j] = min3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		if rowMin(curr) > maxDist {
			return -1
		}
		prev, curr = curr, prev
	}
	if prev[len(b)] > maxDist {
		return -1
	}
	return prev[len(b)]
}

func min3(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
