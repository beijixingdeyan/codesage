package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/codesage/codesage/internal/config"
)

func cmdWatch(args []string) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	g := parseGlobal(fs)
	interval := fs.Duration("interval", 0, "rescan interval (default: config pollInterval)")
	withUsage(fs, "watch", "index once, then live-refresh on file changes")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := loadConfig(g, func(c *config.Config) {
		if *interval > 0 {
			c.PollInterval = *interval
		}
	})
	if err != nil {
		fatal("%v", err)
	}
	root := resolveRoot(g, cfg)
	if fs.NArg() > 0 {
		root = fs.Arg(0)
		cfg.Root = root
	}

	o := newOutgoing(g)
	ctx, cancel := signalCtx()
	defer cancel()

	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}
	events := eng.Events()

	// progress printer goroutine
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case ev := <-events:
				switch ev.Type {
				case "start":
					fmt.Fprintf(os.Stdout, "%s initial index of %s ...\n", o.head("▶"), o.dim(root))
				case "done":
					fmt.Fprintf(os.Stdout, "%s indexed %d files · %d symbols (%s) — watching for changes (Ctrl+C to stop)\n",
						o.ok("●"), ev.Files, ev.Symbols, o.dim(ev.Took))
				case "change":
					fmt.Fprintf(os.Stdout, "%s %s  (%d symbols)\n", o.ok("△"), o.dim(ev.Path), ev.Symbols)
				}
			}
		}
	}()

	fmt.Fprintf(os.Stdout, "%s each save re-indexes the changed file in <50ms\n", o.dim("hint"))
	if err := eng.Watch(ctx); err != nil {
		fatal("watch: %v", err)
	}
	return 0
}
