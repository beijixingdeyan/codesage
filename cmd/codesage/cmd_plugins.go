package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
	"github.com/codesage/codesage/internal/pluginx"
)

func cmdPlugins(args []string) int {
	fs := flag.NewFlagSet("plugins", flag.ContinueOnError)
	g := parseGlobal(fs)
	var (
		loadPaths stringSlice
		discover  = fs.String("discover", "", "list plugin binaries in dir (no loading)")
		jsonOut   = fs.Bool("json", false, "emit JSON")
	)
	fs.Var(&loadPaths, "load", "load a Go plugin binary (repeatable)")
	withUsage(fs, "plugins", "manage Go plugins (scanners/hooks)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := loadConfig(g, func(c *config.Config) {
		c.Plugins = append(c.Plugins, loadPaths...)
	})
	if err != nil {
		fatal("%v", err)
	}
	o := newOutgoing(g)

	// Discover-only mode.
	if *discover != "" {
		paths, err := pluginx.Discover(*discover)
		if err != nil {
			fatal("plugins: %v", err)
		}
		if *jsonOut {
			data, _ := json.MarshalIndent(map[string]any{"dir": *discover, "plugins": paths}, "", "  ")
			fmt.Println(string(data))
			return 0
		}
		for _, p := range paths {
			fmt.Fprintf(os.Stdout, "  · %s\n", o.head(p))
		}
		if len(paths) == 0 {
			fmt.Fprintf(os.Stdout, "%s no plugin binaries (.so/.dylib) in %s\n", o.dim("·"), *discover)
		}
		return 0
	}

	// Engine (also loads cfg.Plugins via config).
	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}
	loaded := runPluginLoads(eng, cfg.Plugins)

	if *jsonOut {
		data, _ := json.MarshalIndent(map[string]any{"loaded": loaded, "languages": eng.Registry().Languages()}, "", "  ")
		fmt.Println(string(data))
		return 0
	}

	fmt.Fprintf(os.Stdout, "%s %d plugin(s) loaded\n", o.head("⚡"), len(loaded))
	for _, l := range loaded {
		fmt.Fprintf(os.Stdout, "  · %s %s\n", o.ok(l.Name), o.dim("v"+l.Version))
		fmt.Fprintf(os.Stdout, "    languages: %s · hooks: %d\n", o.dim(joinComma(l.Languages)), l.Hooks)
	}
	langs := eng.Registry().Languages()
	sort.Slice(langs, func(i, j int) bool { return string(langs[i]) < string(langs[j]) })
	names := make([]string, 0, len(langs))
	for _, l := range langs {
		names = append(names, string(l))
	}
	fmt.Fprintf(os.Stdout, "%s available languages (%d): %s\n",
		o.dim("·"), len(names), o.dim(joinComma(names)))
	return 0
}

// runPluginLoads loads each path and returns the load summaries.
// Failures are printed as warnings, not fatal (a bad plugin shouldn't kill
// the whole indexing flow when configured in a shared file).
func runPluginLoads(eng *index.Engine, paths []string) []*pluginx.Loaded {
	o := newOutgoing(&globalFlags{noColor: true})
	var loaded []*pluginx.Loaded
	for _, p := range paths {
		l, err := pluginx.Load(p, eng.Registry())
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s %v\n", o.warn("!"), err)
			continue
		}
		loaded = append(loaded, l)
	}
	return loaded
}

func joinComma(langs []string) string {
	out := ""
	for i, l := range langs {
		if i > 0 {
			out += ", "
		}
		out += l
	}
	return out
}
