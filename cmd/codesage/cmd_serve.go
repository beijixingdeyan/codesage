package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/codesage/codesage/internal/api"
	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/logx"
	"github.com/codesage/codesage/internal/server"
	"github.com/codesage/codesage/internal/version"
)

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	g := parseGlobal(fs)
	var (
		addr    = fs.String("addr", "", "listen address (default: config addr = 127.0.0.1:8787)")
		autoIdx = fs.Bool("autoidx", true, "index root before serving if empty")
	)
	withUsage(fs, "serve", "HTTP API (v1) server for agents & editors")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		g.defaultRoot = fs.Arg(0)
	}

	cfg, err := loadConfig(g, func(c *config.Config) {
		if *addr != "" {
			c.Addr = *addr
		}
		if fs.NArg() > 0 {
			c.Root = fs.Arg(0)
		}
	})
	if err != nil {
		fatal("%v", err)
	}
	o := newOutgoing(g)

	eng, err := openEngine(cfg)
	if err != nil {
		fatal("%v", err)
	}

	// Index on first boot when there is no snapshot yet.
	if *autoIdx {
		last := eng.LastStats()
		if !last.FromSnapshot && eng.Graph.Len() == 0 {
			root := resolveRoot(g, cfg)
			fmt.Fprintf(os.Stdout, "%s bootstrapping index of %s ...\n", o.head("▶"), o.dim(root))
			st, err := eng.Index(context.Background(), root, false)
			if err != nil {
				fatal("initial index failed: %v", err)
			}
			eng.Save()
			fmt.Fprintf(os.Stdout, "%s index ready: %d files, %d symbols in %s\n",
				o.ok("●"), st.Files, st.Symbols, st.Duration.Round(time.Millisecond))
		}
	}

	ctx, cancel := signalCtx()
	defer cancel()

	// Hot-reload the log level when the config file changes.
	if g.configPath != "" {
		w := config.NewWatcher(g.configPath, func(cfg config.Config) {
			if lvl, ok := logx.ParseLevel(cfg.LogLevel); ok {
				logx.SetLevel(lvl)
				fmt.Fprintf(os.Stdout, "%s hot-reloaded config: log level -> %s\n", o.ok("↻"), lvl)
			}
		})
		go w.Run(cfg.PollInterval, ctx.Done())
	}

	handler := api.New(eng, logx.DefaultLogger).Handler()
	opts := server.DefaultOptions(cfg.Addr)

	fmt.Fprintf(os.Stdout, "%s codesage API v1 listening on %s\n", o.ok("●"), o.head(cfg.Addr))
	fmt.Fprintf(os.Stdout, "%s %s\n", o.dim("·"), o.dim(version.String()))
	fmt.Fprintf(os.Stdout, "%s try:  curl %s/v1/query?q=parseFile\n", o.dim("·"), cfg.Addr)
	fmt.Fprintf(os.Stdout, "%s ctrl+c to stop (graceful drain ≤ %s)\n", o.dim("·"), opts.ShutdownTimeout)

	if err := server.Serve(ctx, opts, handler); err != nil {
		fatal("serve: %v", err)
	}
	return 0
}
