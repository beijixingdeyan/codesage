package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/codesage/codesage/internal/config"
)

func cmdQuery(args []string) int {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	g := parseGlobal(fs)
	var (
		limit   = fs.Int("n", 15, "max results")
		langF   = fs.String("lang", "", "filter by language (go, python, ...)")
		jsonOut = fs.Bool("json", false, "emit JSON")
	)
	withUsage(fs, "query", "ranked fuzzy search over the symbol graph")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "codesage query: missing search term (try `codesage query engine`)")
		return 2
	}
	term := strings.Join(rest, " ")

	cfg, err := loadConfig(g, func(*config.Config) {})
	if err != nil {
		fatal("%v", err)
	}
	o := newOutgoing(g)

	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}
	if eng.Graph.Len() == 0 {
		fmt.Fprintf(os.Stderr, "%s nothing indexed yet — run `codesage index .` first\n", o.warn("!"))
		return 1
	}

	if *limit <= 0 {
		*limit = 15
	}
	hits := eng.Search(term, *limit, *langF)
	if *jsonOut {
		data, _ := json.MarshalIndent(map[string]any{
			"query": term,
			"total": len(hits),
			"hits":  hits,
		}, "", "  ")
		fmt.Println(string(data))
		return 0
	}

	if len(hits) == 0 {
		fmt.Fprintf(os.Stdout, "%s no matches for %q (try a shorter prefix)\n", o.warn("∅"), term)
		return 1
	}

	maxName := 4
	for _, h := range hits {
		if len(h.Name) > maxName {
			maxName = len(h.Name)
		}
	}
	if maxName > 32 {
		maxName = 32
	}
	fmt.Fprintf(os.Stdout, "%s %d result(s) for %s\n\n", o.ok("⌕"), len(hits), o.head(term))
	for i, h := range hits {
		name := h.Name
		if len(name) > 32 {
			name = name[:29] + "..."
		}
		fmt.Fprintf(os.Stdout, "  %2d. %-*s %s %s  [%.2f %s]\n",
			i+1, maxName, o.paint(ansiBold, name),
			o.kind(pad(h.Kind, 8)),
			o.dim(fmt.Sprintf("%s:%d", h.File, h.Line)),
			h.Score, o.dim(h.Why))
	}
	return 0
}

// pad left-aligns (or right-pads) s to width for table alignment.
func pad(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}
