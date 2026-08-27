# codesage

**Zero-dependency codebase intelligence for humans and AI agents.**

`codesage` turns any codebase into a searchable **knowledge graph** of symbols
(functions, classes, methods, fields, imports), then gives you ranked fuzzy
search, callers/callees traversal, live re-indexing, a small HTTP API, and
graph dumps — all in a single static binary with **zero third-party Go
dependencies** (stdlib only).

```
    ______          __
   / ____/___  ____/ /__  _________ ____ ____
  / /   / __ \/ __  / _ \/ ___/ __ \`__ \`_ \
 / /___/ /_/ / /_/ /  __/ /__/ /_/ / / / / / /
 \____/\____/\__,_/\___/\___/\____/_/ /_/ /_/
```

---

## Why codesage?

- **Zero dependencies** — `go.mod` has no `require` lines. The Docker image
  is a **scratch** build under 20 MB with a single static binary.
- **Fast by construction** — parallel extraction workers, append-only
  journal + gzip snapshots, incremental re-indexing, TF-IDF term index with
  exact/prefix/camel-token/fuzzy ranking.
- **Works where you work** — 13+ languages out of the box (Go via a real AST
  parser; Python, JS/TS, Java, C/C++, C#, Rust, Ruby, PHP, Kotlin, Swift via
  a lexer-based heuristic scanner), gitignore-aware walking, plugins for new
  languages.
- **Agent & editor friendly** — `codesage serve` exposes a versioned HTTP API
  (JSON, SSE events), while `export` writes json / dot / mermaid / csv.

## Quickstart

```bash
# build once (or grab a release binary)
make build          # → bin/codesage

# fifty seconds to value
codesage index .            # index the repo into ./.codesage
codesage query "LoadConfig" # ranked fuzzy search
codesage graph "AddSymbol" --callers --depth 2   # who calls it?
codesage watch .            # live re-index on file changes (editor ready)
codesage serve              # HTTP API on :8787
```

See [docs/quickstart.md](docs/quickstart.md) for the full 60-second demo, or
`codesage help` for the command reference.

## Installation

| Path | Command |
| --- | --- |
| From source | `go install github.com/codesage/codesage/cmd/codesage@latest` |
| Docker | `docker build -t codesage:latest . && docker run --rm -p 8787:8787 -v "$PWD:/data" codesage:latest` |
| Releases | GitHub Releases (checksums.txt), Homebrew tap, Scoop bucket |

## Commands

```
codesage index [dir]            build/refresh the knowledge graph
codesage query "term"           ranked search over symbols
codesage graph <symbol>         callers / callees traversal (--callers, --depth N)
codesage watch [dir]            live re-indexing on file changes
codesage serve                  HTTP API v1 + embedded web UI on :8787
codesage export --format X      graph dumps: json | dot | mermaid | csv
codesage stats                  index statistics
codesage plugins --load x.so    load Go plugins (scanners/hooks)
codesage config                 show effective configuration
codesage completion bash        shell completions (bash/zsh/fish)
codesage version                version info
```

Global flags: `--root DIR`, `--config FILE`, `-v` / `-vv` (verbose),
`--no-color`, `--json` on supported subcommands.
Environment: `CODESAGE_ROOT`, `CODESAGE_ADDR`, `CODESAGE_WORKERS`,
`CODESAGE_SNAPSHOT_DIR`, `CODESAGE_POLL_INTERVAL`, `CODESAGE_EXCLUDE`,
`CODESAGE_LOG_LEVEL`, `CODESAGE_PLUGINS`, `CODESAGE_IGNORE_FILE`.

## Web UI

`codesage serve` also hosts a **self-contained web UI** at the root URL —
no external assets, no CDN, no build step. Open `http://127.0.0.1:8787/`
in a browser to:

- **搜索** — ranked symbol search with a click-through detail panel
  (kind, scope, doc comment, exact file/line, callers & callees lists)
- **邻域图** — an interactive SVG call graph: callers on the left, the
  focused symbol in the center, callees on the right; click any node to
  make it the new focus and keep browsing
- **文件** — browse all indexed files (filter by path/language), click a
  file to list its symbols, click a symbol to jump into the graph
- **统计** — live metrics: symbol counts, kind/language distribution
  bars, top imports
- **重新索引** — one-click re-index with job progress polling

The UI talks only to the versioned API, so anything it can do, an agent
or script can do too. Clients that request `Accept: application/json`
still get the machine-readable service descriptor at `/`.

## HTTP API (v1)

`codesage serve` starts a JSON API (plus the web UI) with request
logging, request IDs, and graceful shutdown. Highlights:

| Endpoint | Purpose |
| --- | --- |
| `GET /` | embedded web UI (JSON descriptor for `Accept: application/json`) |
| `GET /v1/health` | liveness + symbol count |
| `GET /v1/query?q=term&limit=20` | ranked search |
| `GET /v1/suggest?q=pre` | completion suggestions |
| `GET /v1/symbol/{name}` | every symbol by name |
| `GET /v1/graph/{id}/callers|callees?depth=2` | graph traversal |
| `GET /v1/importers?name=pkg` | files importing a package |
| `GET /v1/files`, `GET /v1/file/{path}` | file listing, per-file symbols |
| `POST /v1/index` | trigger a re-index (async, status 202) |
| `GET /v1/events` | SSE stream of index events |
| `GET /v1/stats`, `GET /v1/jobs` | status |

Full contract: [docs/api.md](docs/api.md).

## Languages

| Parser | Languages |
| --- | --- |
| Go AST (exact) | Go |
| Heuristic scanner | Python, JavaScript, TypeScript, Java, C, C++, C#, Rust, Ruby, PHP, Kotlin, Swift |

## Development

```bash
make test       # unit tests with -race
make cover      # coverage + enforces ≥ 70% total (CI gate)
make bench      # micro benchmarks
make vet        # go vet
make build-all  # cross-compile 7 OS/arch combos into dist/
make docker     # scratch image < 20 MB
make demo       # self-demo on this repository
```

CI (`.github/workflows/ci.yml`) runs `go vet`, `go test -race -coverprofile`,
gates total coverage at 70%, and cross-compiles all release targets.

## Plugins

Go plugins (`-buildmode=plugin`, linux/darwin/freebsd) can register new
language scanners and post-index hooks without forking the project:

```go
var Plugin = pluginapi.Plugin{
    Name:    "lua-scanner",
    Version: "1.0.0",
    Extensions: []pluginapi.Extension{{
        Lang:  "lua",
        Match: func(p string) bool { return strings.HasSuffix(p, ".lua") },
        New:   func() pluginapi.Scanner { return &luaScanner{} },
    }},
}
```

```bash
cd plugins/example && go build -buildmode=plugin -o bin/example.so .
codesage plugins --load bin/example.so
```

See [docs/plugins.md](docs/plugins.md).

## Documentation

- [docs/quickstart.md](docs/quickstart.md) — 60-second demo
- [docs/architecture.md](docs/architecture.md) — pipeline, data model, storage
- [docs/api.md](docs/api.md) — HTTP API v1 contract
- [docs/plugins.md](docs/plugins.md) — plugin ABI & lifecycle
- [docs/performance.md](docs/performance.md) — benchmarks & tuning
- [docs/roadmap.md](docs/roadmap.md) — planned work

## License

MIT — see [LICENSE](LICENSE). Security notes in [SECURITY.md](SECURITY.md).

---

*Bringing up this repo under your own name? Change the Go module path in
`go.mod`, the `owner` fields in `.goreleaser.yaml`, and the Homebrew/Scoop
metadata, then push — everything else is org-agnostic.*