package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/codesage/codesage/internal/config"
)

func cmdConfig(args []string) int {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	g := parseGlobal(fs)
	jsonOut := fs.Bool("json", false, "emit JSON")
	withUsage(fs, "config", "show effective configuration (defaults → file → env → flags)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := loadConfig(g, func(*config.Config) {})
	if err != nil {
		fatal("%v", err)
	}
	o := newOutgoing(g)

	if *jsonOut {
		data, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(data))
		return 0
	}

	fmt.Fprintf(os.Stdout, "%s effective configuration\n", o.head("≡"))
	for _, row := range [][2]string{
		{"config file", orDash(g.configPath)},
		{"root", cfg.Root},
		{"workers", fmt.Sprintf("%d", cfg.Workers)},
		{"poll interval", cfg.PollInterval.String()},
		{"addr", cfg.Addr},
		{"snapshot dir", cfg.SnapshotDir},
		{"ignore file", orDash(cfg.IgnoreFile)},
		{"log level", cfg.LogLevel},
		{"exclude", joinComma(cfg.Exclude)},
		{"plugins", joinComma(cfg.Plugins)},
	} {
		fmt.Fprintf(os.Stdout, "  %-14s %s\n", o.dim(row[0]), row[1])
	}
	fmt.Fprintf(os.Stdout, "\n%s environment variables: CODESAGE_ROOT, CODESAGE_ADDR, CODESAGE_WORKERS,\n", o.dim("·"))
	fmt.Fprintf(os.Stdout, "%s CODESAGE_POLL_INTERVAL, CODESAGE_SNAPSHOT_DIR, CODESAGE_LOG_LEVEL,\n", o.dim("·"))
	fmt.Fprintf(os.Stdout, "%s CODESAGE_EXCLUDE, CODESAGE_PLUGINS\n", o.dim("·"))
	return 0
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
