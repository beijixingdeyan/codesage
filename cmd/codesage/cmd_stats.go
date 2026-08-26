package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
)

func cmdStats(args []string) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	g := parseGlobal(fs)
	jsonOut := fs.Bool("json", false, "emit JSON")
	withUsage(fs, "stats", "index statistics")
	if _, err := parseFlags(fs, args); err != nil {
		return 2
	}

	cfg, err := loadConfig(g, func(*config.Config) {})
	if err != nil {
		fatal("%v", err)
	}
	o := newOutgoing(g)
	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}

	live := eng.Graph.Stats()
	st := eng.LastStats()
	st.Stats = live

	// Derive process-level facts that are not part of the snapshot.
	root := resolveRoot(g, cfg)
	st.Root = root
	if dir, err := snapshotDirFor(cfg); err == nil {
		st.Snapshot = dir
	}
	if st.Duration == 0 {
		st.Duration = eng.LastIndexDuration()
	}
	st.Bytes = totalBytes(eng)

	if *jsonOut {
		data, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(data))
		return 0
	}

	fmt.Fprintf(os.Stdout, "%s codebase intelligence report\n\n", o.head("▚▚"))
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "indexed files", o.ok(fmt.Sprintf("%d", st.Files)))
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "symbols", o.ok(fmt.Sprintf("%d", st.Symbols)))
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "exported symbols", fmt.Sprintf("%d (%d%%)", st.Exported, pct(st.Exported, st.Symbols)))
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "directories", fmt.Sprintf("%d", st.Directories))
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "bytes", fmt.Sprintf("%.2f MB (%d files)", float64(st.Bytes)/1e6, st.Files))
	if st.Duration > 0 {
		fmt.Fprintf(os.Stdout, "  %-22s %s\n", "last index duration", st.Duration.Round(1e6).String())
	} else {
		fmt.Fprintf(os.Stdout, "  %-22s %s\n", "last index duration", o.dim("reported after next index run"))
	}
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "root", o.dim(st.Root))
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "snapshot", o.dim(st.Snapshot))
	if st.FromSnapshot {
		fmt.Fprintf(os.Stdout, "  %-22s %s\n", "restored", fmt.Sprintf("snapshot + %d journal ops", st.JournalOps))
	}
	fmt.Fprintf(os.Stdout, "  %-22s %s\n", "store size", storeSize(o, eng))

	langFiles := make(map[string]int)
	for _, fi := range eng.Files() {
		langFiles[string(fi.Lang)]++
	}
	if len(langFiles) > 0 {
		fmt.Fprintf(os.Stdout, "\n  %s\n", o.head("LANGUAGES"))
		langs := sortedKV(langFiles)
		for _, kv := range langs {
			fmt.Fprintf(os.Stdout, "  %-14s %4d files (%s)\n", o.kind(kv.k), kv.v, o.dim(fmt.Sprintf("%d%%", pct(kv.v, st.Files))))
		}
	}
	if len(st.ByKind) > 0 {
		fmt.Fprintf(os.Stdout, "\n  %s\n", o.head("SYMBOL KINDS"))
		kinds := sortedKV(st.ByKind)
		for _, kv := range kinds {
			fmt.Fprintf(os.Stdout, "  %-12s %5d\n", o.kind(kv.k), kv.v)
		}
	}
	if len(st.TopImports) > 0 {
		fmt.Fprintf(os.Stdout, "\n  %s\n", o.head("TOP IMPORTS"))
		for i, nc := range st.TopImports {
			if i >= 10 {
				break
			}
			fmt.Fprintf(os.Stdout, "  %-30s %5d files\n", o.dim(nc.Name), nc.Count)
		}
	}
	if len(st.Errors) > 0 {
		fmt.Fprintf(os.Stderr, "\n  %s %d issue(s)\n", o.warn("!"), len(st.Errors))
		for _, e := range st.Errors {
			fmt.Fprintf(os.Stderr, "  · %s\n", o.dim(e))
		}
	}
	return 0
}

func storeSize(o *outgoing, eng *index.Engine) string {
	s, err := eng.Store().Size()
	if err != nil || s <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f KB", float64(s)/1024)
}

// totalBytes sums the indexed file sizes (snapshots keep per-file entries).
func totalBytes(eng *index.Engine) int64 {
	var n int64
	for _, fi := range eng.Files() {
		n += fi.Bytes
	}
	return n
}

type kv struct {
	k string
	v int
}

func sortedKV(m map[string]int) []kv {
	out := make([]kv, 0, len(m))
	for k, v := range m {
		out = append(out, kv{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].v > out[j].v })
	return out
}

func pct(n, total int) int {
	if total <= 0 {
		return 0
	}
	return n * 100 / total
}
