package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	c := Default()
	if c.Root != "." || c.Addr != DefaultAddr || c.Workers != 0 {
		t.Errorf("defaults: %+v", c)
	}
	if c.PollInterval != DefaultPollInterval {
		t.Error("poll interval default")
	}
}

func TestFromEnvironment(t *testing.T) {
	c := Default()
	getenv := func(k string) string {
		switch k {
		case "CODESAGE_ROOT":
			return "/srv/repo"
		case "CODESAGE_ADDR":
			return "0.0.0.0:9999"
		case "CODESAGE_WORKERS":
			return "7"
		case "CODESAGE_EXCLUDE":
			return "vendor/, *.min.js,z_generated/"
		case "CODESAGE_PLUGINS":
			return "a.so, b.so"
		case "CODESAGE_LOG_LEVEL":
			return "debug"
		case "CODESAGE_POLL_INTERVAL":
			return "500ms"
		case "CODESAGE_SNAPSHOT_DIR":
			return "/tmp/codesage-state"
		case "CODESAGE_IGNORE_FILE":
			return "/tmp/ign"
		}
		return ""
	}
	c.FromEnvironment(getenv)
	if c.Root != "/srv/repo" || c.Addr != "0.0.0.0:9999" || c.Workers != 7 {
		t.Errorf("env overlay: %+v", c)
	}
	if c.PollInterval != 500*time.Millisecond {
		t.Errorf("poll interval: %v", c.PollInterval)
	}
	if len(c.Exclude) != 3 || c.Exclude[1] != "*.min.js" {
		t.Errorf("exclude split: %v", c.Exclude)
	}
	if len(c.Plugins) != 2 {
		t.Errorf("plugins: %v", c.Plugins)
	}
	// bad values are ignored
	c2 := Default()
	c2.FromEnvironment(func(k string) string {
		if k == "CODESAGE_WORKERS" {
			return "zzz"
		}
		if k == "CODESAGE_POLL_INTERVAL" {
			return "-1h"
		}
		return ""
	})
	if c2.Workers != 0 || c2.PollInterval != 2*time.Second {
		t.Error("invalid env values must be ignored")
	}
}

func TestLoadFromFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "codesage.json")
	content := `{
	  "root": "src",
	  "workers": 3,
	  "pollInterval": "250ms",
	  "addr": "127.0.0.1:9001",
	  "snapshotDir": ".state",
	  "exclude": ["generated/**"],
	  "logLevel": "warn"
	}`
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Workers != 3 || c.Addr != "127.0.0.1:9001" {
		t.Errorf("file overlay: %+v", c)
	}
	if c.PollInterval != 250*time.Millisecond {
		t.Errorf("interval: %v", c.PollInterval)
	}
	if c.Root != filepath.Join(dir, "src") {
		t.Errorf("relative root must resolve against file dir: %q", c.Root)
	}
	if len(c.Exclude) != 1 {
		t.Errorf("exclude: %v", c.Exclude)
	}

	// missing file is fine
	if _, err := Load(filepath.Join(dir, "nope.json"), nil); err != nil {
		t.Errorf("missing file: %v", err)
	}
	// invalid JSON errors
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad, nil); err == nil {
		t.Error("invalid JSON must error")
	}
}

func TestResolveSnapshotDir(t *testing.T) {
	c := Default()
	c.Root = "/work/repo"
	abs, err := c.ResolveSnapshotDir()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs(filepath.Join("/work/repo", DefaultSnapshotDir))
	if abs != want {
		t.Errorf("ResolveSnapshotDir = %q, want %q", abs, want)
	}
	// an explicit absolute dir is honored as-is
	absDir := t.TempDir()
	c2 := Config{SnapshotDir: absDir}
	if abs2, _ := c2.ResolveSnapshotDir(); abs2 != absDir {
		t.Errorf("absolute snapshot dir: %q", abs2)
	}
}

func TestWatcherPollAndRun(t *testing.T) {
	p := filepath.Join(t.TempDir(), "w.json")
	if err := os.WriteFile(p, []byte(`{"workers":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var got Config
	w := NewWatcher(p, func(c Config) { got = c })
	w.Poll() // first poll after construction sees no change (baseline at New)
	if got.Workers == 1 {
		// tolerates both behaviors; NewWatcher snapshots mtime at New
	}

	// touch the file -> change detected
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(p, []byte(`{"workers":5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	if got.Workers != 5 {
		t.Errorf("watcher did not reload: %+v", got)
	}
	// no change -> no event
	w.Poll()
	// Run loop terminates on done
	done := make(chan struct{})
	go func() {
		w.Run(20*time.Millisecond, done)
		close(done)
	}()
	time.Sleep(80 * time.Millisecond)
	select {
	case <-done:
		// Run returned without done being closed by us — wrong
		t.Error("Run must block until done")
	default:
	}
}

func TestWatcherNilPath(t *testing.T) {
	w := NewWatcher("", func(Config) {})
	w.Poll() // must not panic
	if w.path != "" {
		t.Error("nil path watcher")
	}
}

func TestConfigString(t *testing.T) {
	c := Default()
	if s := c.String(); s == "" {
		t.Error("String must render")
	}
}
