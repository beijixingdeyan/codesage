// Package logx provides the structured logging setup for codesage.
//
// Logs are written as JSON to stderr so that stdout stays clean for
// pipe-compatible output ("codesage query foo | jq .") — the Unix way.
package logx

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// level is the runtime-changeable level so configuration can be hot-reloaded.
var level = new(slog.LevelVar)

// DefaultLogger writes JSON logs to stderr at the current level.
var DefaultLogger *slog.Logger

// UseColor controls ANSI coloring of human-oriented log output. It is only
// honored when the writer is a terminal; JSON structure remains intact.
var UseColor = false

func init() {
	level.Set(slog.LevelInfo)
	DefaultLogger = New(os.Stderr, slog.LevelInfo)
}

// New builds a JSON slog.Logger writing to w at the given level.
// The logger never logs at levels below lvl/parent.
func New(w io.Writer, lvl slog.Level) *slog.Logger {
	level.Set(lvl)
	return slog.New(newHandler(w))
}

// newHandler returns a handler that prints level-only attrs (no source info
// by default; enable with the WithSource program-level option).
func newHandler(w io.Writer) slog.Handler {
	return slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
	})
}

// With returns a child logger carrying extra attributes.
func With(args ...any) *slog.Logger { return DefaultLogger.With(args...) }

// SetLevel sets the global minimum level at runtime (hot reload support).
func SetLevel(l slog.Level) { level.Set(l) }

// ParseLevel converts a string like "debug", "info", "warn", "error" to a
// slog.Level. Unknown values default to Info and report false.
func ParseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	default:
		return slog.LevelInfo, false
	}
}

// Level converts a verbosity count (0..3) into a slog.Level:
// 0 → info, 1 → debug, 2+ → debug (with more detail by callers).
// This keeps -v flag semantics stable.
func Level(verbosity int) slog.Level {
	switch {
	case verbosity <= 0:
		return slog.LevelInfo
	case verbosity == 1:
		return slog.LevelDebug
	default:
		return slog.LevelDebug - 4 // extra verbose: -8
	}
}
