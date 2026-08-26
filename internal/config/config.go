// Package config implements codesage configuration with three-layer
// precedence — CLI flags > environment variables > config file > defaults —
// plus a lightweight file watcher for hot reload (SIGHUP / config change).
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Defaults.
const (
	DefaultAddr          = "127.0.0.1:8787"
	DefaultWorkers       = 0 // 0 → GOMAXPROCS
	DefaultPollInterval  = 2 * time.Second
	DefaultSnapshotDir   = ".codesage"
	DefaultEnvPrefix     = "CODESAGE_"
	DefaultIgnorePattern = ".gitignore"
)

// Config is the effective runtime configuration.
type Config struct {
	// Root is the directory to index (serve/daemon mode uses it as default).
	Root string `json:"root"`
	// Workers is the extraction concurrency; 0 → GOMAXPROCS.
	Workers int `json:"workers"`
	// PollInterval is the watch-mode rescan cadence.
	PollInterval time.Duration `json:"pollInterval"`
	// Addr is the HTTP API listen address.
	Addr string `json:"addr"`
	// SnapshotDir stores the index snapshot/journal.
	SnapshotDir string `json:"snapshotDir"`
	// Exclude are extra gitignore-style patterns.
	Exclude []string `json:"exclude"`
	// IgnoreFile is an extra ignore file (gitignore syntax), optional.
	IgnoreFile string `json:"ignoreFile"`
	// Plugins are shared library paths to load.
	Plugins []string `json:"plugins"`
	// LogLevel: debug | info | warn | error.
	LogLevel string `json:"logLevel"`
	// Verbose is the -v count from the CLI (highest precedence).
	Verbose int `json:"-"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Root:         ".",
		Workers:      DefaultWorkers,
		PollInterval: DefaultPollInterval,
		Addr:         DefaultAddr,
		SnapshotDir:  DefaultSnapshotDir,
		LogLevel:     "info",
	}
}

// FromEnvironment overlays CODESAGE_* variables.
func (c *Config) FromEnvironment(getenv func(string) string) {
	if getenv == nil {
		getenv = os.Getenv
	}
	env := func(key string, set func(string)) {
		if v := getenv(DefaultEnvPrefix + key); v != "" {
			set(v)
		}
	}
	env("ROOT", func(v string) { c.Root = v })
	env("ADDR", func(v string) { c.Addr = v })
	env("WORKERS", func(v string) {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			c.Workers = n
		}
	})
	env("POLL_INTERVAL", func(v string) {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			c.PollInterval = d
		}
	})
	env("SNAPSHOT_DIR", func(v string) { c.SnapshotDir = v })
	env("LOG_LEVEL", func(v string) { c.LogLevel = v })
	env("IGNORE_FILE", func(v string) { c.IgnoreFile = v })
	env("EXCLUDE", func(v string) {
		// comma-separated ignore patterns
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				c.Exclude = append(c.Exclude, p)
			}
		}
	})
	env("PLUGINS", func(v string) {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				c.Plugins = append(c.Plugins, p)
			}
		}
	})
}

// Load builds the effective config: defaults → file → env. Missing file is
// not an error.
func Load(file string, getenv func(string) string) (Config, error) {
	cfg := Default()
	if file != "" {
		if err := cfg.mergeFile(file); err != nil {
			return cfg, err
		}
		// paths inside the file are relative to the file's directory
		base := filepath.Dir(file)
		if cfg.Root != "" && !filepath.IsAbs(cfg.Root) {
			cfg.Root = filepath.Join(base, cfg.Root)
		}
	}
	cfg.FromEnvironment(getenv)
	return cfg, nil
}

func (c *Config) mergeFile(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("config: read %s: %w", file, err)
	}
	type fileConfig struct {
		Root         *string  `json:"root"`
		Workers      *int     `json:"workers"`
		PollInterval *string  `json:"pollInterval"`
		Addr         *string  `json:"addr"`
		SnapshotDir  *string  `json:"snapshotDir"`
		Exclude      []string `json:"exclude"`
		IgnoreFile   *string  `json:"ignoreFile"`
		Plugins      []string `json:"plugins"`
		LogLevel     *string  `json:"logLevel"`
	}
	var fc fileConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return fmt.Errorf("config: parse %s: %w", file, err)
	}
	if fc.Root != nil {
		c.Root = *fc.Root
	}
	if fc.Workers != nil {
		c.Workers = *fc.Workers
	}
	if fc.PollInterval != nil {
		if d, err := time.ParseDuration(*fc.PollInterval); err == nil && d > 0 {
			c.PollInterval = d
		}
	}
	if fc.Addr != nil {
		c.Addr = *fc.Addr
	}
	if fc.SnapshotDir != nil {
		c.SnapshotDir = *fc.SnapshotDir
	}
	c.Exclude = append(c.Exclude, fc.Exclude...)
	if fc.IgnoreFile != nil {
		c.IgnoreFile = *fc.IgnoreFile
	}
	c.Plugins = append(c.Plugins, fc.Plugins...)
	if fc.LogLevel != nil {
		c.LogLevel = *fc.LogLevel
	}
	return nil
}

// ResolveSnapshotDir returns the absolute snapshot directory for root.
func (c Config) ResolveSnapshotDir() (string, error) {
	dir := c.SnapshotDir
	if !filepath.IsAbs(dir) {
		base := c.Root
		if base == "" {
			base = "."
		}
		dir = filepath.Join(base, dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("config: resolve snapshot dir: %w", err)
	}
	return abs, nil
}

// Watcher re-emits config whenever the file changes (or SIGHUP arrives via
// Trigger). Polling keeps it dependency-free and cross-platform.
type Watcher struct {
	path    string
	update  func(Config)
	lastMod time.Time
}

// NewWatcher watches a config file; nil path means trigger-only mode.
func NewWatcher(path string, update func(Config)) *Watcher {
	w := &Watcher{path: path, update: update}
	if path != "" {
		if fi, err := os.Stat(path); err == nil {
			w.lastMod = fi.ModTime()
		}
	}
	return w
}

// Poll checks once for changes and fires update on change.
func (w *Watcher) Poll() {
	if w.path == "" {
		return
	}
	fi, err := os.Stat(w.path)
	if err != nil {
		return
	}
	if fi.ModTime().Equal(w.lastMod) {
		return
	}
	w.lastMod = fi.ModTime()
	cfg, err := Load(w.path, os.Getenv)
	if err != nil {
		return
	}
	if w.update != nil {
		w.update(cfg)
	}
}

// Run polls every interval until ctx is done.
func (w *Watcher) Run(interval time.Duration, done <-chan struct{}) {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			w.Poll()
		case <-done:
			return
		}
	}
}

// String renders PollInterval for humans.
func (c Config) String() string {
	return fmt.Sprintf("root=%q workers=%d addr=%q poll=%s snapshot=%q log=%s",
		c.Root, c.Workers, c.Addr, c.PollInterval, c.SnapshotDir, c.LogLevel)
}
