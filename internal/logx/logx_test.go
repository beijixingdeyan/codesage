package logx

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestSetAndParseLevel(t *testing.T) {
	tests := []struct {
		in   string
		want slog.Level
		ok   bool
	}{
		{"debug", slog.LevelDebug, true},
		{"info", slog.LevelInfo, true},
		{"warn", slog.LevelWarn, true},
		{"error", slog.LevelError, true},
		{"DEBUG", slog.LevelDebug, true},
		{"bogus", 0, false},
	}
	for _, tt := range tests {
		got, ok := ParseLevel(tt.in)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("ParseLevel(%q) = %v,%v", tt.in, got, ok)
		}
	}

	SetLevel(slog.LevelDebug)
	if got := level.Level(); got != slog.LevelDebug {
		t.Errorf("SetLevel: level = %v", got)
	}
	SetLevel(slog.LevelInfo)
}

func TestLevel(t *testing.T) {
	if Level(0) != slog.LevelInfo {
		t.Error("Level(0) must default to info")
	}
	if Level(1) != slog.LevelDebug {
		t.Error("Level(1) must be debug")
	}
	if Level(2) != slog.LevelDebug-4 {
		t.Error("Level(2) must map to a more-verbose level (trace)")
	}
	if Level(-1) != slog.LevelInfo {
		t.Error("negative verbosity must clamp to info")
	}
}

func TestDefaultLoggerWritesJSON(t *testing.T) {
	if DefaultLogger == nil {
		t.Fatal("DefaultLogger must be initialized")
	}
	var buf bytes.Buffer
	l := New(&buf, slog.LevelDebug)
	l.Info("hello", "k", "v")
	out := buf.String()
	if !strings.Contains(out, `"msg":"hello"`) {
		t.Errorf("expected JSON message, got %q", out)
	}
	if !strings.Contains(out, `"k":"v"`) {
		t.Errorf("expected attrs in output: %q", out)
	}
}
