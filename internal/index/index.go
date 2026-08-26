// Package index is the codesage engine: it orchestrates scanning, extraction,
// graph building, persistence and incremental watching.
package index

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/extract"
	"github.com/codesage/codesage/internal/graph"
	"github.com/codesage/codesage/internal/ignore"
	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/scan"
	"github.com/codesage/codesage/internal/store"
	"github.com/codesage/codesage/internal/symtab"
)

// journalCompactThreshold: after this many appended ops, rewrite snapshot.
const journalCompactThreshold = 50_000

// Event is a progress notification for streamed consumers (SSE, logs).
type Event struct {
	Type    string    `json:"type"` // "start" | "file" | "done" | "change"
	Path    string    `json:"path,omitempty"`
	Files   int       `json:"files"`
	Symbols int       `json:"symbols"`
	Took    string    `json:"took,omitempty"`
	TS      time.Time `json:"ts"`
}

// Stats is engine-level indexing stats.
type Stats struct {
	graph.Stats
	Root         string         `json:"root"`
	Snapshot     string         `json:"snapshot"`
	Bytes        int64          `json:"bytes"`
	Changed      int            `json:"changed"`
	Duration     time.Duration  `json:"duration"`
	FromSnapshot bool           `json:"fromSnapshot"`
	JournalOps   int            `json:"journalOps"`
	Errors       []string       `json:"errors,omitempty"`
	PerLanguage  map[string]int `json:"perLanguage,omitempty"`
}

// Job tracks an async index request server-side.
type Job struct {
	ID       string     `json:"id"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
	Status   string     `json:"status"` // running | done | failed
	Error    string     `json:"error,omitempty"`
	Files    int        `json:"files"`
	Symbols  int        `json:"symbols"`
}

// Engine owns the graph, store, registry and watcher state.
type Engine struct {
	cfg     config.Config
	store   *store.Store
	reg     *extract.Registry
	matcher *ignore.Matcher
	Graph   *graph.Graph

	mu         sync.Mutex
	stamps     map[string]scan.Stamp // rel path → stamp (incremental baseline)
	jobs       []*Job
	events     chan Event
	lastErrors []string // journal/scan errors collected since last stats snapshot
	ops        int      // journal ops since last compact

	statsMu sync.RWMutex
	last    Stats
}

// New prepares an engine: registry, ignore matcher, store, snapshot load.
func New(cfg config.Config) (*Engine, error) {
	reg := extract.NewRegistry()

	userRules := append([]string(nil), cfg.Exclude...)
	matcher := ignore.New(userRules)
	if cfg.IgnoreFile != "" {
		if err := matcher.FromFile(cfg.IgnoreFile); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("index: ignore file: %w", err)
		}
	}

	storeDir, err := cfg.ResolveSnapshotDir()
	if err != nil {
		return nil, err
	}
	st, err := store.Open(storeDir)
	if err != nil {
		return nil, err
	}

	e := &Engine{
		cfg:     cfg,
		store:   st,
		reg:     reg,
		matcher: matcher,
		Graph:   graph.New(),
		stamps:  make(map[string]scan.Stamp),
		events:  make(chan Event, 256),
	}

	// Restore previous index.
	snap, err := st.LoadSnapshot()
	if err != nil {
		return nil, fmt.Errorf("index: load snapshot: %w", err)
	}
	if snap != nil {
		e.Graph = snap
		e.statsMu.Lock()
		e.last.FromSnapshot = true
		e.statsMu.Unlock()
	}
	applied, err := st.Replay(e.Graph)
	if err != nil {
		return nil, fmt.Errorf("index: replay journal: %w", err)
	}
	e.statsMu.Lock()
	e.last.JournalOps = applied
	e.statsMu.Unlock()

	// Rebuild stamps from indexed files so watch mode can diff.
	for _, fi := range e.Graph.Files() {
		abs := filepath.Join(cfg.Root, filepath.FromSlash(fi.Path))
		if info, err := os.Stat(abs); err == nil {
			e.stamps[fi.Path] = scan.Stamp{MTime: info.ModTime().UnixNano(), Size: info.Size()}
		}
	}
	return e, nil
}

// Config returns the engine configuration snapshot.
func (e *Engine) Config() config.Config { return e.cfg }

// Registry exposes the extractor registry (plugin registration).
func (e *Engine) Registry() *extract.Registry { return e.reg }

// Store exposes the persistence layer.
func (e *Engine) Store() *store.Store { return e.store }

// Events returns the progress channel (non-closing; read-only).
func (e *Engine) Events() <-chan Event { return e.events }

// matcher for watch scans.
func (e *Engine) Matcher() *ignore.Matcher { return e.matcher }

// emit sends a progress event, never blocking consumers.
func (e *Engine) emit(ev Event) {
	select {
	case e.events <- ev:
	default:
	}
}

// Index runs a full or incremental scan of root.
func (e *Engine) Index(ctx context.Context, root string, incremental bool) (Stats, error) {
	job := e.startJob("index")
	defer e.finishJob(job, nil)

	start := time.Now()
	e.emit(Event{Type: "start", TS: time.Now()})

	known := map[string]scan.Stamp(nil)
	if incremental {
		e.mu.Lock()
		known = make(map[string]scan.Stamp, len(e.stamps))
		for k, v := range e.stamps {
			known[k] = v
		}
		e.mu.Unlock()
	}

	out := make(chan *scan.Item, 128)
	scanErr := make(chan error, 1)
	go func() {
		_, err := scan.Scan(ctx, scan.Options{
			Root:     root,
			Workers:  e.cfg.Workers,
			Matcher:  e.matcher,
			Registry: e.reg,
			Known:    known,
			OnResult: func(it *scan.Item) {
				e.ingest(it)
			},
		}, out)
		close(out) // signal the consumer that scanning finished
		scanErr <- err
	}()

	count := 0
	for it := range out {
		_ = it
		count++
		if count%100 == 0 {
			e.emit(Event{Type: "file", Files: count, Symbols: e.Graph.Len(), TS: time.Now()})
		}
	}
	scanErrVal := <-scanErr

	dur := time.Since(start)
	st := e.buildStats(root, dur, count, scanErrVal)

	// Persist: journal is already appended; compact when large.
	if err := e.maybeCompact(); err != nil {
		return st, err
	}

	e.emit(Event{Type: "done", Files: count, Symbols: e.Graph.Len(), Took: dur.Round(time.Millisecond).String(), TS: time.Now()})
	return st, scanErrVal
}

// process one scan item into the graph + store + stamps.
func (e *Engine) ingest(it *scan.Item) {
	if it.Result == nil {
		if it.Lang != "" {
			return
		}
		return
	}
	r := it.Result

	fi := &symtab.FileInfo{
		Path:    r.Path,
		Lang:    symtab.Lang(r.Lang),
		Lines:   r.Lines,
		Bytes:   r.Bytes,
		Symbols: len(r.Symbols),
		Imports: r.Imports,
		Errors:  r.Errors,
	}
	// Replace the file's previous symbols (incremental re-index).
	if prev, ok := e.Graph.File(r.Path); ok {
		if prev.Symbols > 0 {
			dropFileSymbols(e.Graph, r.Path)
		}
	}
	e.Graph.AddFile(fi)
	e.storeAppendFile(fi)
	e.Graph.AddImportFile(r.Path, r.Imports)
	if dir := filepath.Dir(r.Path); dir != "." && dir != "" {
		e.Graph.MarkDir(dir)
	}
	for _, s := range r.Symbols {
		e.Graph.AddSymbol(&s)
		e.storeAppendSymbol(&s)
	}

	e.mu.Lock()
	e.stamps[r.Path] = scan.Stamp{}
	if info, err := os.Stat(filepath.Join(e.cfg.Root, filepath.FromSlash(r.Path))); err == nil {
		e.stamps[r.Path] = scan.Stamp{MTime: info.ModTime().UnixNano(), Size: info.Size()}
	}
	e.mu.Unlock()
}

func dropFileSymbols(g *graph.Graph, path string) int {
	removed := 0
	for _, s := range g.AllSymbols() {
		if s.File == path {
			if g.RemoveSymbol(s.ID) {
				removed++
			}
		}
	}
	return removed
}

func (e *Engine) storeAppendSymbol(s *symtab.Symbol) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.store.AppendSymbol(s); err != nil {
		// journal failures must not kill indexing; surface in stats
		e.lastErrors = append(e.lastErrors, "journal: "+err.Error())
	}
	e.ops++
}

func (e *Engine) storeAppendFile(fi *symtab.FileInfo) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.store.AppendFile(fi); err != nil {
		e.lastErrors = append(e.lastErrors, "journal: "+err.Error())
	}
}

func (e *Engine) maybeCompact() error {
	e.mu.Lock()
	ops := e.ops
	e.mu.Unlock()
	if ops >= journalCompactThreshold {
		if err := e.store.Compact(e.Graph); err != nil {
			return fmt.Errorf("index: compact: %w", err)
		}
		e.mu.Lock()
		e.ops = 0
		e.mu.Unlock()
	}
	return nil
}

// Save forces a snapshot write and journal truncation.
func (e *Engine) Save() error {
	if err := e.store.Compact(e.Graph); err != nil {
		return err
	}
	e.mu.Lock()
	e.ops = 0
	e.mu.Unlock()
	return nil
}

// buildStats assembles the public stats snapshot.
func (e *Engine) buildStats(root string, dur time.Duration, files int, scanErr error) Stats {
	gs := e.Graph.Stats()
	e.statsMu.RLock()
	prev := e.last
	e.statsMu.RUnlock()

	perLang := map[string]int{}
	var totalBytes int64
	for _, fi := range e.Graph.Files() {
		if string(fi.Lang) != "" {
			perLang[string(fi.Lang)]++
		}
		totalBytes += fi.Bytes
	}

	st := Stats{
		Stats:        gs,
		Root:         root,
		Snapshot:     e.store.Dir(),
		Bytes:        totalBytes,
		Changed:      files,
		Duration:     dur,
		FromSnapshot: prev.FromSnapshot,
		JournalOps:   prev.JournalOps,
		PerLanguage:  perLang,
	}
	if scanErr != nil && !strings.Contains(scanErr.Error(), "no files could be read") {
		st.Errors = append(st.Errors, scanErr.Error())
	}
	st.Errors = append(st.Errors, e.drainErrors()...)

	e.statsMu.Lock()
	e.last = st
	e.statsMu.Unlock()
	e.cacheStampsFromFiles()
	return st
}

// cacheStampsFromFiles re-derives stamps from current index (cheap fallback
// when stamps were lost, e.g. after snapshot load).
func (e *Engine) cacheStampsFromFiles() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, fi := range e.Graph.Files() {
		if _, ok := e.stamps[fi.Path]; ok {
			continue
		}
		if abs := filepath.Join(e.cfg.Root, filepath.FromSlash(fi.Path)); true {
			if info, err := os.Stat(abs); err == nil {
				e.stamps[fi.Path] = scan.Stamp{MTime: info.ModTime().UnixNano(), Size: info.Size()}
			}
		}
	}
}

// LastStats returns the most recent stats snapshot.
func (e *Engine) LastStats() Stats {
	e.statsMu.RLock()
	defer e.statsMu.RUnlock()
	return e.last
}

// LastIndexDuration returns the duration of the most recent indexing run.
func (e *Engine) LastIndexDuration() time.Duration {
	e.statsMu.RLock()
	defer e.statsMu.RUnlock()
	return e.last.Duration
}

// drainErrors clears and returns pending error strings.
func (e *Engine) drainErrors() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.lastErrors) == 0 {
		return nil
	}
	out := e.lastErrors
	e.lastErrors = nil
	return out
}

// Search ranks symbols matching q.
func (e *Engine) Search(q string, limit int, langFilter string) []graph.Hit {
	if limit <= 0 || limit > 500 {
		limit = 25
	}
	return e.Graph.Search(q, limit, langFilter)
}

// Symbol looks up symbols by exact (then case-insensitive) name. A
// "Type.Method" qualifier falls back to the last dotted segment so
// `codesage graph Graph.AddSymbol` behaves like an IDE lookup.
func (e *Engine) Symbol(name string) []*symtab.Symbol {
	if h := e.Graph.SymbolsNamed(name, false); len(h) > 0 {
		return h
	}
	if h := e.Graph.SymbolsNamed(name, true); len(h) > 0 {
		return h
	}
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		name = name[i+1:]
		if h := e.Graph.SymbolsNamed(name, false); len(h) > 0 {
			return h
		}
		return e.Graph.SymbolsNamed(name, true)
	}
	return nil
}

// Callers returns callers of a symbol id (BFS up to depth).
func (e *Engine) Callers(id string, depth int) []*symtab.Symbol { return e.Graph.Callers(id, depth) }

// Callees returns callees of a symbol id.
func (e *Engine) Callees(id string, depth int) []*symtab.Symbol { return e.Graph.Callees(id, depth) }

// File lists a file entry.
func (e *Engine) File(path string) (*symtab.FileInfo, bool) { return e.Graph.File(path) }

// Files lists all indexed files.
func (e *Engine) Files() []*symtab.FileInfo { return e.Graph.Files() }

// dirsByWalk enumerates directories under root honoring the matcher (stats).
func (e *Engine) Dirs() []string { return e.Graph.Dirs() }

// -- jobs -------------------------------------------------------------

func (e *Engine) startJob(id string) *Job {
	j := &Job{ID: id + "-" + time.Now().Format("20060102T150405.000"), Started: time.Now(), Status: "running"}
	e.mu.Lock()
	e.jobs = append(e.jobs, j)
	e.mu.Unlock()
	return j
}

func (e *Engine) finishJob(j *Job, err error) {
	now := time.Now()
	j.Finished = &now
	j.Status = "done"
	if err != nil {
		j.Status = "failed"
		j.Error = err.Error()
	}
	j.Files = e.Graph.FileCount()
	j.Symbols = e.Graph.Len()
}

// Jobs lists recent async jobs (newest first).
func (e *Engine) Jobs() []*Job {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := append([]*Job(nil), e.jobs...)
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

// -- watch ------------------------------------------------------------

// Watch indexes root then rescans indefinitely, re-indexing changed files.
func (e *Engine) Watch(ctx context.Context) error {
	if _, err := e.Index(ctx, e.cfg.Root, false); err != nil {
		return err
	}
	t := time.NewTicker(e.cfg.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if err := e.pollChanges(ctx); err != nil {
				return err
			}
		}
	}
}

// pollChanges diffs the tree against stamps and re-indexes changed files.
func (e *Engine) pollChanges(ctx context.Context) error {
	e.mu.Lock()
	stamps := make(map[string]scan.Stamp, len(e.stamps))
	for k, v := range e.stamps {
		stamps[k] = v
	}
	e.mu.Unlock()

	current := map[string]scan.Stamp{}
	var changed []string

	root := e.cfg.Root
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if e.matcher.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if e.matcher.Match(relSlash, false) {
			return nil
		}
		l := lang.Detect(rel, nil)
		if !lang.IsKnown(l) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		st := scan.Stamp{MTime: info.ModTime().UnixNano(), Size: info.Size()}
		current[relSlash] = st
		if prev, ok := stamps[relSlash]; !ok || prev != st {
			changed = append(changed, p)
		}
		return nil
	})

	// deletions: drop symbols of files no longer present
	for path := range stamps {
		if _, ok := current[path]; !ok {
			n := dropFileSymbols(e.Graph, path)
			e.Graph.RemoveFile(path)
			e.mu.Lock()
			delete(e.stamps, path)
			e.mu.Unlock()
			if n > 0 {
				changed = append(changed, path)
			}
		}
	}

	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)
	return e.reindexPaths(ctx, changed)
}

// reindexPaths re-extracts a set of (absolute) file paths.
func (e *Engine) reindexPaths(ctx context.Context, paths []string) error {
	for _, p := range paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		data, err := os.ReadFile(p)
		if err != nil {
			// file deleted between walk and read; ignore
			continue
		}
		res, err := e.reg.ExtractOne(p, data)
		if err != nil {
			continue
		}
		if res == nil {
			continue
		}
		rel, err := filepath.Rel(e.cfg.Root, p)
		if err != nil {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		res.Path = relSlash
		it := &scan.Item{Path: relSlash, Lang: lang.Detect(p, data), Result: res}
		e.ingest(it)
		e.emit(Event{Type: "change", Path: relSlash, Files: e.Graph.FileCount(), Symbols: e.Graph.Len(), TS: time.Now()})
	}
	return nil
}
