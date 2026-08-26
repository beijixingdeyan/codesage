package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/symtab"
	"github.com/codesage/codesage/internal/version"
)

func cmdGraph(args []string) int {
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	g := parseGlobal(fs)
	var (
		callers = fs.Bool("callers", false, "walk callers (who calls it)")
		callees = fs.Bool("callees", false, "walk callees (what it calls)")
		depth   = fs.Int("depth", 1, "BFS depth (default 1)")
		all     = fs.Bool("all", false, "resolve ALL symbols matching the name, not just the top hit")
		maxRes  = fs.Int("n", 50, "max nodes printed per hop")
		jsonOut = fs.Bool("json", false, "emit JSON")
	)
	withUsage(fs, "graph", "traverse callers/callees of a symbol")

	rest, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "codesage graph: missing symbol name (e.g. `codesage graph Graph.AddSymbol --callers`)")
		return 2
	}
	if !*callers && !*callees {
		*callees = true // default: show what it calls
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

	name := rest[0]
	syms := eng.Symbol(name)
	if len(syms) == 0 {
		hits := eng.Search(name, 5, "")
		if len(hits) == 0 {
			fmt.Fprintf(os.Stderr, "%s no symbol named %q\n", o.warn("∅"), name)
			return 1
		}
		fmt.Fprintf(os.Stderr, "%s no exact match; did you mean:\n", o.warn("?"))
		for _, h := range hits {
			fmt.Fprintf(os.Stderr, "  · %s  (%s:%d)\n", o.head(h.Name), h.File, h.Line)
		}
		return 1
	}

	targets := syms
	if !*all && len(syms) > 1 {
		targets = syms[:1] // top hit by insertion order (stable)
	}

	if *jsonOut {
		out := map[string]any{"symbol": name, "depth": *depth}
		if *callers {
			out["callers"] = eng.Callers(targets[0].ID, *depth)
		}
		if *callees {
			out["callees"] = eng.Callees(targets[0].ID, *depth)
		}
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(data))
		return 0
	}

	for _, t := range targets {
		loc := fmt.Sprintf("%s:%d", t.File, t.Line)
		fmt.Fprintf(os.Stdout, "%s %s %s %s\n",
			o.head("●"), o.paint(ansiBold, t.Name), o.kind(pad(t.Kind.String(), 8)), o.dim(loc))
		if *callers {
			printHop(o, "callers", eng.Callers(t.ID, *depth), *depth, *maxRes)
		}
		if *callees {
			printHop(o, "callees", eng.Callees(t.ID, *depth), *depth, *maxRes)
		}
		if *callers && len(eng.Callers(t.ID, 1)) == 0 {
			fmt.Fprintf(os.Stdout, "  %s no callers found (index may be partial)\n", o.dim("·"))
		}
	}
	return 0
}

func printHop(o *outgoing, label string, syms []*symtab.Symbol, depth, maxRes int) {
	fmt.Fprintf(os.Stdout, "\n  %s (depth %d):\n", o.warn(label), depth)
	shown := 0
	for _, s := range syms {
		if shown >= maxRes {
			fmt.Fprintf(os.Stdout, "  %s ... %d more\n", o.dim("·"), len(syms)-shown)
			break
		}
		fmt.Fprintf(os.Stdout, "  · %s %s %s\n",
			o.kind(pad(s.Kind.String(), 8)),
			o.paint(ansiBold, s.Name),
			o.dim(fmt.Sprintf("%s:%d", s.File, s.Line)))
		shown++
	}
	if shown == 0 {
		fmt.Fprintf(os.Stdout, "  %s (none)\n", o.dim("·"))
	}
}

func cmdVersion(_ []string) int {
	fmt.Println(version.String())
	return 0
}
