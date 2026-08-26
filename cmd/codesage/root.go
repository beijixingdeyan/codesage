package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/index"
	"github.com/codesage/codesage/internal/logx"
	"github.com/codesage/codesage/internal/version"
)

// globalFlags are accepted by every subcommand.
type globalFlags struct {
	configPath  string
	verbose     int
	noColor     bool
	defaultRoot string // -root if present at the subcommand level
}

func parseGlobal(fs *flag.FlagSet) *globalFlags {
	g := &globalFlags{}
	fs.StringVar(&g.configPath, "config", "", "config file (json). Env CODESAGE_* and flags override it")
	fs.Var(&countFlag{target: &g.verbose}, "v", "verbose (repeatable; -v debug, -vv trace)")
	fs.BoolVar(&g.noColor, "no-color", false, "disable ANSI colors")
	fs.StringVar(&g.defaultRoot, "root", "", "index root directory (overrides config)")
	return g
}

// countFlag implements a repeatable -v counter.
type countFlag struct{ target *int }

// String implements flag.Value.
func (c *countFlag) String() string { return fmt.Sprintf("%d", *c.target) }

// Set implements flag.Value.
func (c *countFlag) Set(string) error {
	*c.target++
	return nil
}

// IsBoolFlag lets "codesage -v query" work without consuming a value.
func (c *countFlag) IsBoolFlag() bool { return true }

// parseFlags parses flags appearing anywhere among args (stdlib flag stops at
// the first positional). Returns the remaining positional arguments.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			rest = append(rest, args[i+1:]...)
			return rest, nil
		case len(a) > 1 && a[0] == '-':
			name := a
			hasEquals := strings.Contains(a, "=")
			if !hasEquals {
				// booleans/counters consume nothing; value flags consume the
				// next token when it does not look like a flag.
				if f := fs.Lookup(strings.TrimLeft(a, "-")); f != nil {
					if _, isBool := f.Value.(interface{ IsBoolFlag() bool }); !isBool {
						if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
							name = a + "=" + args[i+1]
							i++
						}
					}
				}
			}
			if err := fs.Parse([]string{name}); err != nil {
				return nil, err
			}
		default:
			rest = append(rest, a)
		}
	}
	return rest, nil
}

// outgoing is a human output helper aware of color and JSON mode.
type outgoing struct {
	w     io.Writer
	color bool
}

func newOutgoing(g *globalFlags) *outgoing {
	return &outgoing{w: os.Stdout, color: !g.noColor && isTerminal(os.Stdout)}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiBlue    = "\x1b[34m"
	ansiCyan    = "\x1b[36m"
	ansiMagenta = "\x1b[35m"
)

func (o *outgoing) paint(code, s string) string {
	if !o.color {
		return s
	}
	return code + s + ansiReset
}

func (o *outgoing) ok(s string) string   { return o.paint(ansiGreen, s) }
func (o *outgoing) err(s string) string  { return o.paint(ansiRed, s) }
func (o *outgoing) warn(s string) string { return o.paint(ansiYellow, s) }
func (o *outgoing) head(s string) string { return o.paint(ansiBold+ansiCyan, s) }
func (o *outgoing) dim(s string) string  { return o.paint(ansiDim, s) }
func (o *outgoing) kind(s string) string {
	if !o.color {
		return s
	}
	return ansiMagenta + s + ansiReset
}

// loadConfig merges: defaults → file → env → flag overrides.
func loadConfig(g *globalFlags, apply func(*config.Config)) (config.Config, error) {
	cfg, err := config.Load(g.configPath, os.Getenv)
	if err != nil {
		return cfg, err
	}
	if apply != nil {
		apply(&cfg)
	}
	return cfg, nil
}

// openEngine builds the engine and configures logging.
func openEngine(cfg config.Config) (*index.Engine, error) {
	lvl, _ := logx.ParseLevel(cfg.LogLevel)
	if cfg.Verbose > 0 {
		lvl = logx.Level(cfg.Verbose)
	}
	logx.SetLevel(lvl)
	eng, err := index.New(cfg)
	if err != nil {
		return nil, err
	}
	return eng, nil
}

// signalCtx cancels on SIGINT/SIGTERM (graceful shutdown hook).
func signalCtx() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ch
		cancel()
	}()
	return ctx, cancel
}

// stringSlice is a repeatable flag value: --exclude a --exclude b or comma-list.
type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*s = append(*s, p)
		}
	}
	return nil
}

// usage wraps a FlagSet so -h lists global flags too.
func withUsage(fs *flag.FlagSet, name, blurb string) *flag.FlagSet {
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "codesage %s — %s\n\nUsage:\n  codesage %s [flags]\n\nFlags:\n", name, blurb, name)
		fs.PrintDefaults()
	}
	return fs
}

func fatal(msg string, args ...any) {
	fmt.Fprintf(os.Stderr, "codesage: "+msg+"\n", args...)
	os.Exit(1)
}

func printRootHelp(w io.Writer, g globalFlags) {
	o := newOutgoing(&g)

	fmt.Fprintf(w, "\n%s\n%s\n\n", o.paint(ansiBold+ansiBlue, banner()),
		o.head("zero-dependency codebase intelligence for humans and AI agents"))
	fmt.Fprintf(w, "%s %s\n\n", o.head("USAGE"),
		o.dim("single binary · stdlib only · 0 third-party deps · scratch Docker image < 20MB"))

	fmt.Fprintf(w, "  %s %s                  index a codebase into a knowledge graph\n", o.ok("codesage"), o.dim("index"))
	fmt.Fprintf(w, "  %s %s        ranked search over symbols (try: `codesage query engine`)\n", o.ok("codesage"), o.dim(`query "LoadConfig"`))
	fmt.Fprintf(w, "  %s %s  callers / callees traversal\n", o.ok("codesage"), o.dim("graph <symbol> --callers"))
	fmt.Fprintf(w, "  %s %s          live re-indexing on file changes\n", o.ok("codesage"), o.dim("watch"))
	fmt.Fprintf(w, "  %s %s                HTTP API (v1) for agents & editors\n", o.ok("codesage"), o.dim("serve"))
	fmt.Fprintf(w, "  %s %s              graph dumps (json / dot / mermaid)\n", o.ok("codesage"), o.dim("export --format dot"))
	fmt.Fprintf(w, "  %s %s                index statistics\n", o.ok("codesage"), o.dim("stats"))
	fmt.Fprintf(w, "  %s %s          load Go plugins (scanners/hooks)\n", o.ok("codesage"), o.dim("plugins"))
	fmt.Fprintf(w, "  %s %s             show effective configuration\n", o.ok("codesage"), o.dim("config"))
	fmt.Fprintf(w, "  %s %s        shell completion scripts\n", o.ok("codesage"), o.dim("completion bash"))
	fmt.Fprintf(w, "  %s %s               version info\n\n", o.ok("codesage"), o.dim("version"))

	fmt.Fprintf(w, "%s\n\n", o.head("60-SECOND DEMO"))
	fmt.Fprintf(w, "  $ %s                     # first run in any codebase\n", o.ok("codesage index ."))
	fmt.Fprintf(w, "  $ %s               # instant fuzzy search\n", o.ok(`codesage query "parseFile"`))
	fmt.Fprintf(w, "  $ %s            # \"who calls Graph.AddSymbol\" — no IDE needed\n", o.ok(`codesage graph "Graph.AddSymbol" --callers --depth 2`))

	fmt.Fprintf(w, "\n%s\n", o.head("ENVIRONMENT"))
	fmt.Fprintf(w, "  %s\n", o.dim("CODESAGE_ROOT, CODESAGE_ADDR, CODESAGE_WORKERS, CODESAGE_POLL_INTERVAL,"))
	fmt.Fprintf(w, "  %s\n", o.dim("CODESAGE_SNAPSHOT_DIR, CODESAGE_LOG_LEVEL, CODESAGE_EXCLUDE, CODESAGE_PLUGINS"))
	fmt.Fprintf(w, "  %s\n\n", o.dim("Config file (JSON): --config path, or codesage.json in the index root."))
	fmt.Fprintf(w, "%s\n%s\n", o.head("MORE"), o.dim(version.String()))
}

func banner() string {
	return `
   ______          __                       
  / ____/___  ____/ /__  _________ ____ ____ 
 / /   / __ \/ __  / _ \/ ___/ __ \` + "`" + `__ \` + "`" + `_ \
/ /___/ /_/ / /_/ /  __/ /__/ /_/ / / / / / /
\____/\____/\__,_/\___/\___/\____/_/ /_/ /_/ 
`
}

// resolveRoot returns the effective index root from flag → config.
func resolveRoot(g *globalFlags, cfg config.Config) string {
	if g.defaultRoot != "" {
		return g.defaultRoot
	}
	return cfg.Root
}

// defaultSnapshotDir resolves the snapshot dir for CLI-only commands.
func snapshotDirFor(cfg config.Config) (string, error) {
	return cfg.ResolveSnapshotDir()
}
