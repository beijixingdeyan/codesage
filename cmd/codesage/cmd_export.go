package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
	"github.com/codesage/codesage/internal/symtab"
)

func cmdExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	g := parseGlobal(fs)
	var (
		format = fs.String("format", "json", "output format: json | dot | mermaid | csv")
		out    = fs.String("out", "", "output file (default: stdout)")
		langF  = fs.String("lang", "", "filter by language")
		max    = fs.Int("n", 0, "limit symbols (0 = all)")
	)
	withUsage(fs, "export", "dump the knowledge graph for other tools (Unix-friendly)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := loadConfig(g, func(*config.Config) {})
	if err != nil {
		fatal("%v", err)
	}
	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}

	var writer = os.Stdout
	if *out != "" && *out != "-" {
		f, err := os.Create(*out)
		if err != nil {
			fatal("export: %v", err)
		}
		defer f.Close()
		writer = f
	}

	syms := eng.Graph.AllSymbols()
	if *langF != "" {
		filtered := syms[:0]
		for _, s := range syms {
			if string(s.Lang) == *langF {
				filtered = append(filtered, s)
			}
		}
		syms = filtered
	}
	if *max > 0 && len(syms) > *max {
		syms = syms[:*max]
	}

	switch *format {
	case "json":
		return exportJSON(writer, syms)
	case "dot":
		return exportDot(writer, syms, eng)
	case "mermaid":
		return exportMermaid(writer, syms, eng)
	case "csv":
		return exportCSV(writer, syms)
	default:
		fmt.Fprintf(os.Stderr, "codesage export: unknown format %q (json|dot|mermaid|csv)\n", *format)
		return 2
	}
}

func exportJSON(w *os.File, syms []*symtab.Symbol) int {
	data, err := json.MarshalIndent(map[string]any{"generator": "codesage", "symbols": syms}, "", "  ")
	if err != nil {
		fatal("export: %v", err)
	}
	fmt.Fprintln(w, string(data))
	return 0
}

func exportCSV(w *os.File, syms []*symtab.Symbol) int {
	fmt.Fprintln(w, "kind,name,language,file,line,scope,exported")
	for _, s := range syms {
		fmt.Fprintf(w, "%s,%s,%s,%s,%d,%s,%t\n",
			quoteCSV(s.Kind.String()), quoteCSV(s.Name), s.Lang, quoteCSV(s.File), s.Line, quoteCSV(s.Scope), s.Exported)
	}
	return 0
}

func quoteCSV(s string) string {
	if strings.ContainsAny(s, ",\"\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

func exportDot(w *os.File, syms []*symtab.Symbol, eng *index.Engine) int {
	fmt.Fprintln(w, "digraph codesage {")
	fmt.Fprintln(w, "  rankdir=LR;")
	fmt.Fprintln(w, "  node [shape=box, style=\"rounded,filled\", fillcolor=\"#f0f4ff\"];")
	kindColor := map[string]string{
		"package":   "#d0f0d0",
		"class":     "#ffe9c9",
		"struct":    "#ffe9c9",
		"interface": "#e8e0ff",
		"enum":      "#fff0d0",
		"func":      "#e0f0ff",
		"method":    "#e0f0ff",
		"field":     "#f5f5f5",
		"var":       "#f5f5f5",
		"const":     "#f5f5f5",
		"macro":     "#ffd9d9",
	}
	seen := make(map[string]bool)
	for _, s := range syms {
		if seen[s.ID] || !isGraphWorthy(s.Kind) {
			continue
		}
		seen[s.ID] = true
		fmt.Fprintf(w, "  %q [label=%q, fillcolor=%q];\n", nodeID(s), s.Name, kindColor[s.Kind.String()])
	}
	edges := 0
	for _, s := range syms {
		if !seen[s.ID] {
			continue
		}
		for _, c := range eng.Callees(s.ID, 1) {
			if !seen[c.ID] || edges >= 400 {
				continue
			}
			fmt.Fprintf(w, "  %q -> %q;\n", nodeID(s), nodeID(c))
			edges++
		}
	}
	fmt.Fprintln(w, "}")
	return 0
}

func exportMermaid(w *os.File, syms []*symtab.Symbol, eng *index.Engine) int {
	fmt.Fprintln(w, "flowchart LR")
	seen := make(map[string]bool)
	for _, s := range syms {
		if !seen[s.ID] && isGraphWorthy(s.Kind) {
			seen[s.ID] = true
			fmt.Fprintf(w, "  %s[%s]\n", mmNodeID(s), mmEscape(s.Name))
		}
	}
	edges := 0
	for _, s := range syms {
		if !seen[s.ID] {
			continue
		}
		for _, c := range eng.Callees(s.ID, 1) {
			if !seen[c.ID] || edges >= 300 {
				continue
			}
			fmt.Fprintf(w, "  %s --> %s\n", mmNodeID(s), mmNodeID(c))
			edges++
		}
	}
	return 0
}

// isGraphWorthy filters pure-index noise (calls/refs) out of graph exports.
func isGraphWorthy(k symtab.Kind) bool {
	switch k {
	case symtab.KindPackage, symtab.KindImport, symtab.KindUnknown:
		return false
	}
	return true
}

func nodeID(s *symtab.Symbol) string { return nodeIDByID(s.ID) }
func nodeIDByID(id string) string {
	r := strings.NewReplacer("|", "_", "/", "_", " ", "_", ".", "_", ":", "_")
	return "n_" + r.Replace(id)
}

func mmNodeID(s *symtab.Symbol) string { return "s_" + md5Short(s.ID) }

func mmEscape(s string) string {
	return strings.ReplaceAll(s, "[", "(")
}

func md5Short(s string) string {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return fmt.Sprintf("%08x", h)
}
