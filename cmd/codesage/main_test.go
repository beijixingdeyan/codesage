package main

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/config"
	"github.com/codesage/codesage/internal/symtab"
)

func TestParseFlags(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.String("name", "", "x")
	fs.Int("n", 0, "x")
	count := &countFlag{target: new(int)}
	fs.Var(count, "v", "x")
	fs.Bool("verbose", false, "x")

	// flags after positional args
	rest, err := parseFlags(fs, []string{"Graph", "-n", "8", "-name=foo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0] != "Graph" {
		t.Errorf("rest: %v", rest)
	}
	if fs.Lookup("n").Value.String() != "8" || fs.Lookup("name").Value.String() != "foo" {
		t.Errorf("values: n=%s name=%s", fs.Lookup("n").Value.String(), fs.Lookup("name").Value.String())
	}

	// repeated -v counter
	fs2 := flag.NewFlagSet("t2", flag.ContinueOnError)
	c2 := &countFlag{target: new(int)}
	fs2.Var(c2, "v", "x")
	if _, err := parseFlags(fs2, []string{"-v", "-v", "pos"}); err != nil {
		t.Fatal(err)
	}
	if c2.String() != "2" {
		t.Errorf("counter: %s", c2.String())
	}

	// "--" stops parsing
	fs3 := flag.NewFlagSet("t3", flag.ContinueOnError)
	fs3.String("x", "", "")
	rest3, err := parseFlags(fs3, []string{"--", "-x", "raw"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest3) != 2 {
		t.Errorf("-- handling: %v", rest3)
	}

	// unknown flag errors
	fs4 := flag.NewFlagSet("t4", flag.ContinueOnError)
	if _, err := parseFlags(fs4, []string{"-bogus"}); err == nil {
		t.Error("unknown flag must error")
	}
}

func TestParseGlobal(t *testing.T) {
	fs := flag.NewFlagSet("g", flag.ContinueOnError)
	g := parseGlobal(fs)
	if _, err := parseFlags(fs, []string{"--root", "/r", "-config=cfg.json", "-no-color", "-v", "-v"}); err != nil {
		t.Fatal(err)
	}
	if g.defaultRoot != "/r" || g.configPath != "cfg.json" || !g.noColor || g.verbose != 2 {
		t.Errorf("global: %+v", g)
	}
}

func TestEffectiveWorkers(t *testing.T) {
	cases := []struct {
		cfgWorkers, flagWorkers int
		want                    string
	}{
		{0, 0, "auto (20)"},
		{0, 7, "7"},
		{4, 0, "4"},
		{2, 9, "9"},
	}
	for _, c := range cases {
		got := effectiveWorkers(config.Config{Workers: c.cfgWorkers}, c.flagWorkers)
		if got == c.want {
			continue
		}
		// "auto (N)" where N varies by host — accept prefix for auto
		if c.want == "auto (20)" && strings.HasPrefix(got, "auto (") {
			continue
		}
		t.Errorf("effectiveWorkers(%d,%d) = %q, want %q", c.cfgWorkers, c.flagWorkers, got, c.want)
	}
}

func TestLangSummary(t *testing.T) {
	s := langSummary(map[string]int{"go": 10, "python": 3})
	if !strings.Contains(s, "go") || !strings.Contains(s, "10") || !strings.Contains(s, "python") {
		t.Errorf("langSummary: %q", s)
	}
	if langSummary(nil) != "" {
		t.Error("empty summary")
	}
}

func TestJoinComma(t *testing.T) {
	if joinComma([]string{"a", "b"}) != "a, b" || joinComma(nil) != "" {
		t.Error("joinComma")
	}
}

func TestQuoteCSV(t *testing.T) {
	if quoteCSV("plain") != "plain" {
		t.Error("plain")
	}
	if quoteCSV("a,b") != `"a,b"` {
		t.Error("comma")
	}
	if quoteCSV(`a"b`) != `"a""b"` {
		t.Error("quote doubling")
	}
}

func TestExportHelpers(t *testing.T) {
	if mmEscape("a[b]") != "a(b]" {
		t.Error("mmEscape")
	}
	if len(md5Short("anything")) != 8 {
		t.Error("md5Short length")
	}
	if nodeIDByID("a.go|1|X") != "n_a_go_1_X" {
		t.Errorf("nodeIDByID: %s", nodeIDByID("a.go|1|X"))
	}
	if !isGraphWorthy(symtab.KindFunc) || isGraphWorthy(symtab.KindUnknown) {
		t.Error("isGraphWorthy")
	}
}

func TestMiscHelpers(t *testing.T) {
	if orDash("") != "-" || orDash("x") != "x" {
		t.Error("orDash")
	}
	if pad("ab", 4) != "ab  " || pad("abcd", 2) != "abcd" {
		t.Errorf("pad: %q", pad("ab", 4))
	}
	pairs := sortedKV(map[string]int{"a": 1, "b": 9})
	if pairs[0].k != "b" || pairs[1].k != "a" {
		t.Errorf("sortedKV: %+v", pairs)
	}
	if pct(50, 200) != 25 || pct(1, 0) != 0 {
		t.Error("pct")
	}
}

func TestResolveRoot(t *testing.T) {
	g := globalFlags{}
	cfg := config.Default()
	if resolveRoot(&g, cfg) != "." {
		t.Error("default root")
	}
	g.defaultRoot = "/flag"
	if resolveRoot(&g, config.Config{Root: "/cfg"}) != "/flag" {
		t.Error("flag root wins")
	}
	if resolveRoot(&globalFlags{}, config.Config{Root: "/cfg"}) != "/cfg" {
		t.Error("config root")
	}
}

func TestSnapshotDirFor(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{SnapshotDir: filepath.Join(dir, "st")}
	got, err := snapshotDirFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "st") {
		t.Errorf("snapshotDirFor: %s", got)
	}
}

func TestPrintRootHelpAndBanner(t *testing.T) {
	var buf bytes.Buffer
	printRootHelp(&buf, globalFlags{})
	if buf.Len() < 100 || !strings.Contains(buf.String(), "USAGE") {
		t.Errorf("help too short or missing USAGE: %d", buf.Len())
	}
	if strings.TrimSpace(banner()) == "" {
		t.Error("banner empty")
	}
}

func TestRunVersionAndCompletion(t *testing.T) {
	if code := run([]string{"version"}); code != 0 {
		t.Errorf("version: %d", code)
	}
	if code := run([]string{"completion", "bash"}); code != 0 {
		t.Errorf("completion: %d", code)
	}
}

func TestExportFormatsToFiles(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc F() {}\n"), 0o644)
	cfg := config.Default()
	cfg.Root = dir
	cfg.SnapshotDir = filepath.Join(dir, ".st")
	eng, err := openEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Index(context.Background(), dir, false); err != nil {
		t.Fatal(err)
	}
	syms := eng.Symbol("F")
	if len(syms) == 0 {
		t.Fatal("no symbols")
	}
	f, err := os.CreateTemp(t.TempDir(), "out.json")
	if err != nil {
		t.Fatal(err)
	}
	if code := exportJSON(f, syms); code != 0 {
		t.Errorf("exportJSON: %d", code)
	}
	f.Close()

	f2, _ := os.CreateTemp(t.TempDir(), "out.csv")
	if code := exportCSV(f2, syms); code != 0 {
		t.Errorf("exportCSV: %d", code)
	}
	f2.Close()

	f3, _ := os.CreateTemp(t.TempDir(), "out.dot")
	if code := exportDot(f3, syms, eng); code != 0 {
		t.Errorf("exportDot: %d", code)
	}
	f3.Close()

	f4, _ := os.CreateTemp(t.TempDir(), "out.mmd")
	if code := exportMermaid(f4, syms, eng); code != 0 {
		t.Errorf("exportMermaid: %d", code)
	}
	f4.Close()
}

// TestCLIIntegration drives the real run() dispatch end-to-end against a
// temporary workspace so every command's main path is exercised.
func TestCLIIntegration(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "app.go"), []byte(`package app
// Greet returns a greeting.
func Greet(name string) string { return "hi " + name }
`), 0o644)
	snap := filepath.Join(dir, ".st")

	t.Setenv("CODESAGE_ROOT", dir)
	t.Setenv("CODESAGE_SNAPSHOT_DIR", snap)
	t.Setenv("CODESAGE_WORKERS", "2")

	// silence command output into a scratch file
	oldOut, oldErr := os.Stdout, os.Stderr
	outF, err := os.CreateTemp(t.TempDir(), "cli-out.txt")
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outF, outF
	t.Cleanup(func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		outF.Close()
	})

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"query before index", []string{"query", "Greet"}, 1},
		{"query missing term", []string{"query"}, 2},
		{"index", []string{"index", dir, "-o", snap, "--json"}, 0},
		{"query json", []string{"query", "-json", "Greet"}, 0},
		{"query plain", []string{"query", "Greet"}, 0},
		{"query no match", []string{"query", "zzz-no-such"}, 1},
		{"graph callers", []string{"graph", "Greet", "--callers", "--depth", "2"}, 0},
		{"graph callees", []string{"graph", "Greet", "--callees"}, 0},
		{"stats", []string{"stats"}, 0},
		{"export json", []string{"export", "--format", "json", "-n", "5"}, 0},
		{"export dot", []string{"export", "--format", "dot", "--out", filepath.Join(dir, "g.dot")}, 0},
		{"export mermaid", []string{"export", "--format", "mermaid"}, 0},
		{"export csv", []string{"export", "--format", "csv"}, 0},
		{"export bad format", []string{"export", "--format", "yaml"}, 2},
		{"config", []string{"config"}, 0},
		{"plugins discover", []string{"plugins", "--discover", dir}, 0},
		{"version", []string{"version"}, 0},
		{"completion fish", []string{"completion", "fish"}, 0},
		{"help", []string{"help"}, 0},
	}
	for _, c := range cases {
		if got := run(c.args); got != c.want {
			t.Errorf("%s: run(%v) = %d, want %d", c.name, c.args, got, c.want)
		}
	}
}
