// Package main is the example codesage Go plugin.
//
// It adds a minimal Lua scanner plus a lifecycle hook, demonstrating the
// pkg/pluginapi ABI. Build (linux/darwin/freebsd only):
//
//	cd plugins/example && go build -buildmode=plugin -o bin/example.so .
//
// Then load it:
//
//	codesage plugins --load plugins/example/bin/example.so
//	codesage index --load-known .   # config PLUGINS=... or --plugins
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/codesage/codesage/pkg/pluginapi"
)

// Plugin is the exported symbol codesage looks up.
var Plugin = pluginapi.Plugin{
	Name:    "example-lua",
	Version: "0.1.0",
	Extensions: []pluginapi.Extension{
		{
			Lang:  "lua",
			Match: matchLua,
			New:   func() pluginapi.Scanner { return luaScanner{} },
		},
	},
	Hooks: []pluginapi.Hook{hookLog},
}

func matchLua(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".lua")
}

// luaScanner extracts function and local variable names with a tiny lexer.
type luaScanner struct{}

func (luaScanner) Extract(path string, data []byte) ([]pluginapi.Symbol, error) {
	lines := strings.Split(string(data), "\n")
	var out []pluginapi.Symbol
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "local ") {
			// local x = ... or local function f()
			rest := strings.TrimPrefix(trimmed, "local ")
			if strings.HasPrefix(rest, "function ") {
				name := firstWord(strings.TrimPrefix(rest, "function "))
				out = append(out, symbol(name, "func", path, i+1, true))
				continue
			}
			if name := firstWord(rest); name != "" && !strings.Contains(rest, "=") {
				continue // declaration without assignment — still worth indexing
			} else {
				name = nameUntil(rest, "=")
				if name != "" {
					out = append(out, symbol(name, "var", path, i+1, false))
				}
				continue
			}
		}
		if strings.HasPrefix(trimmed, "function ") {
			name := firstWord(strings.TrimPrefix(trimmed, "function "))
			out = append(out, symbol(name, "func", path, i+1, strings.HasPrefix(name, "M")||strings.HasPrefix(name, "m")))
			continue
		}
		if strings.HasPrefix(trimmed, "--") {
			continue
		}
	}
	return out, nil
}

func symbol(name, kind, path string, line int, exported bool) pluginapi.Symbol {
	return pluginapi.Symbol{
		Name: name, Kind: kind, Lang: "lua",
		File: path, Line: line, Exported: exported,
	}
}

func firstWord(s string) string {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if r == ' ' || r == '(' || r == '\t' {
			return s[:i]
		}
	}
	return s
}

func nameUntil(s, sep string) string {
	if i := strings.Index(s, sep); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// hookLog prints a one-line summary after each indexing cycle (stderr keeps
// stdout clean for pipes).
func hookLog(st pluginapi.Stats) error {
	fmt.Fprintf(os.Stderr, "[plugin example-lua] post-index: %d files, %d symbols\n", st.Files, st.Symbols)
	return nil
}