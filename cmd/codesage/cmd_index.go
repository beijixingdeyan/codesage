package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
	"time"

	"github.com/codesage/codesage/internal/config"
)

func cmdIndex(args []string) int {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	g := parseGlobal(fs)
	var (
		workers     = fs.Int("w", 0, "extraction workers (default: CPU count)")
		incremental = fs.Bool("incremental", false, "only re-read changed files (uses previous stamps)")
		exclude     stringSlice
		ignoreFile  = fs.String("ignore-file", "", "extra gitignore-style file")
		output      = fs.String("o", "", "snapshot directory (default: <root>/.codesage)")
		jsonOut     = fs.Bool("json", false, "emit machine-readable JSON stats")
	)
	fs.Var(&exclude, "exclude", "extra ignore pattern (repeatable or comma-separated)")
	withUsage(fs, "index", "build/refresh the codebase knowledge graph")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}

	cfg, err := loadConfig(g, func(c *config.Config) {
		if *workers > 0 {
			c.Workers = *workers
		}
		c.Exclude = append(c.Exclude, exclude...)
		if *ignoreFile != "" {
			c.IgnoreFile = *ignoreFile
		}
		if *output != "" {
			c.SnapshotDir = *output
		}
	})
	if err != nil {
		fatal("%v", err)
	}
	root := resolveRoot(g, cfg)
	if len(rest) > 0 {
		root = rest[0]
	}

	o := newOutgoing(g)
	start := time.Now()
	ctx, _ := signalCtx()
	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}
	st, err := eng.Index(ctx, root, *incremental)
	if err != nil {
		fatal("index failed: %v", err)
	}
	eng.Save()

	if *jsonOut {
		st.Duration = time.Since(start)
		data, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(data))
		return 0
	}

	langs := langSummary(st.PerLanguage)
	fmt.Fprintf(os.Stdout, "%s indexed %s files · %s symbols · %s in %s (%s workers)\n",
		o.ok("✔"),
		o.head(fmt.Sprintf("%d", st.Files)),
		o.head(fmt.Sprintf("%d", st.Symbols)),
		o.dim(fmt.Sprintf("%.1f MB", float64(st.Bytes)/1e6)),
		o.warn(st.Duration.Round(time.Millisecond).String()),
		o.dim(fmt.Sprintf("%s", effectiveWorkers(cfg, *workers))),
	)
	if len(langs) > 0 {
		fmt.Fprintf(os.Stdout, "  %s\n", o.dim(langs))
	}
	if st.Changed > 0 && *incremental {
		fmt.Fprintf(os.Stdout, "  %s changed files re-indexed\n", o.dim(fmt.Sprintf("%d", st.Changed)))
	}
	for _, e := range st.Errors {
		fmt.Fprintf(os.Stderr, "  %s %s\n", o.warn("!"), e)
	}
	if st.Exported > 0 {
		fmt.Fprintf(os.Stdout, "  %s exported symbols: %d\n", o.dim("·"), st.Exported)
	}
	fmt.Fprintf(os.Stdout, "  %s snapshot: %s\n", o.dim("·"), eng.Store().Dir())
	if s, err := eng.Store().Size(); err == nil && s > 0 {
		fmt.Fprintf(os.Stdout, "  %s store: %s\n", o.dim("·"), fmt.Sprintf("%.1f KB", float64(s)/1024))
	}
	return 0
}

func langSummary(per map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var kvs []kv
	for k, v := range per {
		kvs = append(kvs, kv{k, v})
	}
	if len(kvs) == 0 {
		return ""
	}
	sort.Slice(kvs, func(i, j int) bool { return kvs[i].v > kvs[j].v })
	out := "languages: "
	for i, kv := range kvs {
		if i > 0 {
			out += " · "
		}
		out += fmt.Sprintf("%s %d", kv.k, kv.v)
		if i == 5 {
			break
		}
	}
	return out
}

func effectiveWorkers(cfg config.Config, flagWorkers int) string {
	if flagWorkers > 0 {
		return fmt.Sprintf("%d", flagWorkers)
	}
	if cfg.Workers > 0 {
		return fmt.Sprintf("%d", cfg.Workers)
	}
	return fmt.Sprintf("auto (%d)", runtime.GOMAXPROCS(0))
}
