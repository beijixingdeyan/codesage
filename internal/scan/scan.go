// Package scan walks a directory tree and extracts symbols from every known
// source file, running N workers over a bounded channel pipeline:
//
//	walker ──▶ paths(chan) ──▶ worker pool ──▶ results(chan) ──▶ consumer
//
// This is the canonical goroutine+channel fan-out/fan-in of codesage.
package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/codesage/codesage/internal/extract"
	"github.com/codesage/codesage/internal/ignore"
	"github.com/codesage/codesage/internal/lang"
	"github.com/codesage/codesage/internal/symtab"
)

// Options configures a scan run.
type Options struct {
	Root    string
	Workers int
	Matcher *ignore.Matcher
	// Registry of extractors (nil → default registry).
	Registry *extract.Registry
	// Known maps relative path → {mtime,size}; files unchanged since the
	// recorded stamp are skipped for incremental re-indexing.
	Known map[string]Stamp
	// OnResult, when set, is called from one goroutine for every item.
	OnResult func(*Item)
	// Filter, when set, must return true to include a file (post-language
	// detection hook used by plugin scanners).
	Filter func(path string, l lang.Lang) bool
}

// Stamp identifies a file version for incremental updates.
type Stamp struct {
	MTime int64 // nanoseconds
	Size  int64
}

// Item is the outcome for one file.
type Item struct {
	Path   string         // relative path
	Lang   lang.Lang      // "" when skipped
	Result *symtab.Result // nil when skipped or failed
	Err    error
}

// Stats summarizes a scan run.
type Stats struct {
	Root      string         `json:"root"`
	Files     int            `json:"files"`
	Bytes     int64          `json:"bytes"`
	Symbols   int            `json:"symbols"`
	Skipped   int            `json:"skipped"`
	Unchanged int            `json:"unchanged"`
	Errors    []string       `json:"errors,omitempty"`
	Duration  time.Duration  `json:"duration"`
	Languages map[string]int `json:"languages,omitempty"`
}

// Scan walks root and pushes Items to out, blocking until completion.
// It closes nothing: the caller owns out. Cancellation via ctx stops the
// pipeline early (partial results may already have been delivered).
func Scan(ctx context.Context, opts Options, out chan<- *Item) (Stats, error) {
	start := time.Now()
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return Stats{}, fmt.Errorf("scan: resolve root: %w", err)
	}
	// Normalize so walkers, workers and the consumer all agree on the same
	// absolute root (mixing "." with absolute walk paths breaks Rel()).
	opts.Root = root
	if opts.Workers <= 0 {
		opts.Workers = runtime.GOMAXPROCS(0)
	}
	reg := opts.Registry
	if reg == nil {
		reg = extract.NewRegistry()
	}

	stats := Stats{Root: root, Languages: map[string]int{}}
	var (
		mu        sync.Mutex
		symbols   atomic.Int64
		bytes     atomic.Int64
		skipped   atomic.Int64
		unchanged atomic.Int64
		filesN    atomic.Int64
	)

	addErr := func(format string, args ...any) {
		mu.Lock()
		stats.Errors = append(stats.Errors, fmt.Sprintf(format, args...))
		mu.Unlock()
	}

	roots := []string{root}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	paths := make(chan string, opts.Workers*4)
	items := make(chan *Item, opts.Workers*4)

	var walkWG sync.WaitGroup
	walkWG.Add(1)
	go func() {
		defer walkWG.Done()
		defer close(paths)
		for _, r := range roots {
			walkDir(ctx, r, opts, paths, &stats, addErr, &filesN, &skipped, &unchanged)
		}
	}()

	var workers sync.WaitGroup
	worker := func(n int) {
		defer workers.Done()
		for p := range paths {
			if ctx.Err() != nil {
				return
			}
			it := processFile(ctx, p, opts.Root, opts, reg)
			if it.Err != nil {
				addErr("%s: %v", p, it.Err)
				it.Err = nil
			}
			if it.Result != nil {
				symbols.Add(int64(len(it.Result.Symbols)))
				bytes.Add(it.Result.Bytes)
				mu.Lock()
				stats.Languages[string(it.Result.Lang)]++
				mu.Unlock()
			}
			if it.Lang != "" && it.Result == nil {
				skipped.Add(1)
			}
			select {
			case items <- it:
			case <-ctx.Done():
				return
			}
		}
	}
	for i := 0; i < opts.Workers; i++ {
		workers.Add(1)
		go worker(i)
	}

	// Consumer: feed results to OnResult; count files.
	var consumeWG sync.WaitGroup
	consumeWG.Add(1)
	go func() {
		defer consumeWG.Done()
		for it := range items {
			filesN.Add(1)
			it.Path = filepath.ToSlash(it.Path) // already root-relative; keep slashes canonical
			if opts.OnResult != nil {
				opts.OnResult(it)
			}
			select {
			case out <- it:
			case <-ctx.Done():
				return
			}
		}
	}()

	walkWG.Wait()
	workers.Wait()
	close(items)
	consumeWG.Wait()

	stats.Files = int(filesN.Load())
	stats.Bytes = bytes.Load()
	stats.Symbols = int(symbols.Load())
	stats.Skipped = int(skipped.Load())
	stats.Unchanged = int(unchanged.Load())
	stats.Duration = time.Since(start)
	sort.Strings(stats.Errors)

	if ctx.Err() != nil && ctx.Err() != context.Canceled {
		return stats, ctx.Err()
	}
	if len(stats.Errors) > 0 && stats.Files == 0 {
		return stats, errors.New("scan: no files could be read")
	}
	return stats, nil
}

// walkDir enumerates candidate files, applying ignore rules and the
// incremental "unchanged" shortcut.
func walkDir(ctx context.Context, root string, opts Options, paths chan<- string,
	stats *Stats, addErr func(string, ...any), filesN, skipped, unchanged *atomic.Int64) {

	seenDirs := make(map[string]struct{})
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			addErr("walk %s: %v", p, err)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		if d.IsDir() {
			if opts.Matcher != nil && opts.Matcher.Match(relSlash, true) {
				return filepath.SkipDir
			}
			seenDirs[relSlash] = struct{}{}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if opts.Matcher != nil && opts.Matcher.Match(relSlash, false) {
			skipped.Add(1)
			return nil
		}

		// Cheap language pre-filter by extension.
		l := lang.Detect(rel, nil)
		if !lang.IsKnown(l) {
			skipped.Add(1)
			return nil
		}
		if opts.Filter != nil && !opts.Filter(rel, l) {
			skipped.Add(1)
			return nil
		}

		// Incremental shortcut: unchanged files are skipped.
		if opts.Known != nil {
			if st, ok := opts.Known[relSlash]; ok {
				if info, err := d.Info(); err == nil {
					if sameStamp(info, st) {
						unchanged.Add(1)
						return nil
					}
				}
			}
		}

		select {
		case paths <- p:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		addErr("scan root: %v", err)
	}
}

func sameStamp(info os.FileInfo, st Stamp) bool {
	return info.ModTime().UnixNano() == st.MTime && info.Size() == st.Size
}

// processFile reads and extracts a single file. Symbols and results always
// carry the root-relative slashed path so IDs and stamps stay consistent
// regardless of whether root was given as "." or an absolute path.
func processFile(ctx context.Context, p, root string, opts Options, reg *extract.Registry) *Item {
	select {
	case <-ctx.Done():
		return &Item{Path: p, Err: ctx.Err()}
	default:
	}

	rel := filepath.ToSlash(stripRoot(root, p))
	data, err := os.ReadFile(p)
	if err != nil {
		return &Item{Path: rel, Err: fmt.Errorf("read: %w", err)}
	}
	l := lang.Detect(rel, firstHead(data))
	if !lang.IsKnown(l) {
		return &Item{Path: rel, Lang: l}
	}
	res, err := reg.ExtractOne(rel, data)
	if err != nil {
		return &Item{Path: rel, Lang: l, Err: fmt.Errorf("extract: %w", err)}
	}
	if res == nil {
		return &Item{Path: rel, Lang: l}
	}
	res.Path = rel
	return &Item{Path: rel, Lang: l, Result: res}
}

func firstHead(data []byte) []byte {
	if len(data) < 256 {
		return data
	}
	return data[:256]
}

func stripRoot(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.Base(p)
	}
	return rel
}
