# Plugins

codesage can load **Go plugins** (native `-buildmode=plugin` shared objects)
that register language scanners and post-index hooks. Supported on
`linux`, `darwin` and `freebsd`; on Windows plugin loading is rejected with a
clear error message (Go toolchain limitation).

## Quick start

```bash
# build the example plugin (needs a CGO-capable linux/darwin toolchain)
cd plugins/example
go mod init example.com/example   # or keep the module as-is
go build -buildmode=plugin -o bin/example.so .
cd ../..

# load it — new languages appear in `codesage stats` afterwards
codesage plugins --load plugins/example/bin/example.so
codesage stats
```

## The ABI: `pkg/pluginapi`

A plugin is a separate module that exports one package-level variable:

```go
package main

import "github.com/codesage/codesage/pkg/pluginapi"

type luaScanner struct{}

// Scan block comments, local functions, and definitions:
func (luaScanner) Extract(path string, data []byte) ([]pluginapi.Symbol, error) {
    // ... parse data, return symbols ...
    return []pluginapi.Symbol{{
        Name: "run", Kind: "func", Lang: "lua",
        File: path, Line: 3, Exported: true,
    }}, nil
}

var Plugin = pluginapi.Plugin{
    Name:    "lua-scanner",
    Version: "1.0.0",
    Extensions: []pluginapi.Extension{{
        Lang:  "lua",
        Match: func(p string) bool { return hasSuffix(p, ".lua") },
        New:   func() pluginapi.Scanner { return luaScanner{} },
    }},
    Hooks: []pluginapi.Hook{afterIndex},
}

func afterIndex(s pluginapi.Stats) error { return nil }
```

### `Extension`

| Field | Meaning |
| --- | --- |
| `Lang` | language key (must match `internal/lang`, e.g. `"lua"`) |
| `Match` | path predicate — return true to hand the file to this scanner |
| `New` | must return a fresh `Scanner` per file (scanners may run concurrently) |

### `Scanner.Extract`

`Extract(path string, data []byte) ([]Symbol, error)` — parse `data`, return
symbols with `Kind` as a string (e.g. `"func"`, `"method"`, `"class"`,
`"var"`, `"field"` — any string not known to `symtab.ParseKind` becomes
`unknown`; see the full kind list in `internal/symtab`).

### `Hook`

`Hook(func(Stats) error)` — called after each indexing cycle with
`{Files, Symbols, Bytes, Root}`. A returned error is **logged, never aborts**
the index.

### `Symbol`

`{Name, Kind, Lang, File, Line, EndLine, Scope, Doc, Exported}` — mirrors the
internal symbol model without coupling plugins to `internal/` packages.

## Lifecycle

1. `codesage index` (or `serve`) opens the engine.
2. `codesage plugins --load path.so` — or `CODESAGE_PLUGINS=path.so` env, or
   `plugins: ["path.so"]` in `codesage.json` — loads each plugin:
   - `plugin.Open` → `Lookup("Plugin")` → type-check.
   - non-empty names validated; invalid extensions skipped.
   - each valid extension wraps the scanner into the extractor registry
     (per-language; later registration wins on conflict).
3. `plugins --discover DIR` lists candidate binaries (`*.so`/`*.dylib`)
   without loading them.

## Constraints & gotchas

- Go plugins must be compiled with a **matching Go toolchain version** and
  `CGO_ENABLED=1` on most platforms — rebuild after toolchain upgrades.
- Plugin modules are separate Go modules; they may depend on third-party
  code (only the host binary stays zero-dependency).
- Windows: `plugins --load` fails fast with an explanatory error; the engine
  never degrades silently.