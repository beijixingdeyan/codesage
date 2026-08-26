// Package core is the stable public API of the codesage engine. Internal
// packages (internal/index etc.) are implementation details; embed or call
// this package from your tools, plugins and CLIs.
//
// The engine is intentionally interface-free on the surface: programs call
// New + methods directly, which keeps the dependency graph small. Interfaces
// live where they matter most (extract.Scanner, pluginapi).
package core

import (
	"context"
	"errors"
	"time"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
	"github.com/codesage/codesage/internal/symtab"
)

// ErrNoIndex is returned when a query runs before any indexing.
var ErrNoIndex = errors.New("codesage: no index yet, run Index first")

// Options mirrors the configuration knobs for programmatic use.
type Options struct {
	// Root is the directory to index.
	Root string
	// Workers is the extraction concurrency (0 → GOMAXPROCS).
	Workers int
	// Exclude are extra gitignore-style patterns.
	Exclude []string
	// SnapshotDir stores persistence files.
	SnapshotDir string
	// Addr is the HTTP API address (serve mode).
	Addr string
}

// Core is a high-level facade over the engine.
type Core struct {
	engine *index.Engine
}

// New creates a Core with default configuration overlaid by opts.
func New(opts Options) (*Core, error) {
	cfg := config.Default()
	if opts.Root != "" {
		cfg.Root = opts.Root
	}
	if opts.Workers > 0 {
		cfg.Workers = opts.Workers
	}
	if opts.SnapshotDir != "" {
		cfg.SnapshotDir = opts.SnapshotDir
	}
	if opts.Addr != "" {
		cfg.Addr = opts.Addr
	}
	cfg.Exclude = append(cfg.Exclude, opts.Exclude...)
	eng, err := index.New(cfg)
	if err != nil {
		return nil, err
	}
	return &Core{engine: eng}, nil
}

// Default returns an engine with stock settings for the current directory.
func Default() (*Core, error) { return New(Options{Root: "."}) }

// Index runs a full index of opts.Root (or the configured root).
func (c *Core) Index(ctx context.Context, root string) (StatsResult, error) {
	if root == "" {
		root = c.engine.Config().Root
	}
	st, err := c.engine.Index(ctx, root, false)
	return resultFrom(st), err
}

// Incremental refreshes the index against the on-disk state.
func (c *Core) Incremental(ctx context.Context, root string) (StatsResult, error) {
	if root == "" {
		root = c.engine.Config().Root
	}
	st, err := c.engine.Index(ctx, root, true)
	return resultFrom(st), err
}

// resultFrom projects engine stats onto the portable public shape.
func resultFrom(st index.Stats) StatsResult {
	return StatsResult{
		Files:     st.Files,
		Symbols:   st.Symbols,
		Exported:  st.Exported,
		Languages: st.Languages,
		Duration:  st.Duration,
		Changed:   st.Changed,
		From:      st,
	}
}

// Save persists snapshot + journal compaction.
func (c *Core) Save() error { return c.engine.Save() }

// Query searches the graph; returns ErrNoIndex when empty.
func (c *Core) Query(text string, limit int) ([]Hit, error) {
	if c.engine.Graph.Len() == 0 {
		return nil, ErrNoIndex
	}
	hits := c.engine.Search(text, limit, "")
	out := make([]Hit, 0, len(hits))
	for _, h := range hits {
		out = append(out, Hit{
			ID: h.ID, Name: h.Name, Kind: h.Kind, Lang: h.Lang,
			File: h.File, Line: h.Line, Scope: h.Scope,
			Exported: h.Exported, Score: h.Score,
		})
	}
	return out, nil
}

// Symbol returns symbols by name.
func (c *Core) Symbol(name string) []SymInfo {
	syms := c.engine.Symbol(name)
	out := make([]SymInfo, 0, len(syms))
	for _, s := range syms {
		out = append(out, SymInfo{Name: s.Name, Kind: s.Kind.String(), File: s.File, Line: s.Line, Scope: s.Scope})
	}
	return out
}

// Callers/Callees traverse the call graph from a symbol id.
func (c *Core) Callers(id string, depth int) []SymInfo {
	return toSymInfos(c.engine.Callers(id, depth))
}
func (c *Core) Callees(id string, depth int) []SymInfo {
	return toSymInfos(c.engine.Callees(id, depth))
}

// Stats summarizes the current state.
func (c *Core) Stats() StatsResult {
	gs := c.engine.Graph.Stats()
	return StatsResult{
		Files: gs.Files, Symbols: gs.Symbols, Exported: gs.Exported,
		Languages: gs.Languages,
	}
}

// Engine exposes the underlying engine for advanced use (events, jobs, ...).
func (c *Core) Engine() *index.Engine { return c.engine }

// -- public result types -----------------------------------------------

// Hit is a ranked query result.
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
}

// SymInfo is a compact symbol descriptor.
type SymInfo struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	File  string `json:"file"`
	Line  int    `json:"line"`
	Scope string `json:"scope,omitempty"`
}

// StatsResult is a portable snapshot of indexing statistics.
type StatsResult struct {
	Files     int            `json:"files"`
	Symbols   int            `json:"symbols"`
	Exported  int            `json:"exported"`
	Languages map[string]int `json:"languages,omitempty"`
	Duration  time.Duration  `json:"duration,omitempty"`
	Changed   int            `json:"changed,omitempty"`
	// From carries the full engine stats when produced by Index.
	From index.Stats `json:"-"`
}

func toSymInfos(syms []*symtab.Symbol) []SymInfo {
	out := make([]SymInfo, 0, len(syms))
	for _, s := range syms {
		out = append(out, SymInfo{Name: s.Name, Kind: s.Kind.String(), File: s.File, Line: s.Line, Scope: s.Scope})
	}
	return out
}
