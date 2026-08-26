# Architecture

codesage is a single Go module (`github.com/codesage/codesage`) with zero
third-party dependencies. The public surface is `pkg/`; everything else is
`internal/` by design.

## Pipeline

```
 source tree
    │  scan (gitignore-aware walker, parallel workers)
    ▼
 extract (Go AST parser + heuristic scanners, one per language)
    │  symbols + refs + imports + file meta
    ▼
 graph (in-memory symbol graph: exact-name index, term index, edge maps)
    │     │
    │     └─► store (append-only journal + gzip/gob snapshots, compaction)
    ▼
 query / graph traversal / export / HTTP API
```

### 1. scan — `internal/scan`
Walks the tree with `filepath.WalkDir` in multiple worker goroutines,
skipping gitignore matches (`.git/`, vendored dirs, user patterns), running
extraction concurrently (default `GOMAXPROCS` workers). Produces
`scan.Item` → `symtab.Result` per file. Incremental mode re-reads only files
whose mtime/size stamps changed.

### 2. extract — `internal/extract`
- **Go**: full `go/ast` walk — funcs, methods, receivers, structs,
  interfaces, consts/vars, imports (as symbols), call/use refs; doc comments
  preserved; blank identifiers skipped; builtins filtered from refs.
- **12 other languages**: a lexer-like per-line scanner with per-language
  regex specs (functions, methods, classes, impls, vars, imports), brace- or
  indent-scope tracking, locals detection inside function bodies, and the
  same symbol/ref output model.

Plugins register additional scanners through `pkg/pluginapi`.

### 3. graph — `internal/graph`
The core data structure. Invariants worth knowing:

- `AddSymbol` resolves a symbol's refs **at add time**; targets not yet added
  are queued in `pendingRefs` and completed by `ResolvePending()` (idempotent,
  auto-called on `Callers`/`Callees`, after `Unmarshal`, and at the end of
  indexing passes) — so cross-file edges survive any ingestion order, and
  snapshot restore does not need sorted IDs.
- `AddImportFile` **replaces** the previous import set of a file, so
  re-indexing a changed file never leaks stale import edges.
- `AddSymbol` with an existing ID **withdraws old edges first** (incremental
  re-index).
- The term index (`internal/graph` search.go) tokenizes identifiers
  (camelCase/underscore splits), supports exact, prefix, camel-token, and
  fuzzy ranking (exported symbols first), and `Search(0)` = unlimited.
- The search trie/term tables are rebuilt incrementally on `AddSymbol`.

### 4. store — `internal/store`
Persistence: versioned **snapshots** (gzip + gob; `*.snapshot`) and an
append-only **journal** (`*.journal`) of symbol/file records for incremental
updates; compaction replaces journal + snapshot when the journal grows past a
threshold. A magic header records the format version so old indexes fail with
a clear message instead of corrupting.

## Packages

| Package | Role |
| --- | --- |
| `internal/scan` | gitignore-aware walker + worker pool |
| `internal/extract` | symbol extraction (Go AST + 12 heuristics) |
| `internal/graph` | symbol graph, search, callers/callees, dot/mermaid export data |
| `internal/query` | ranking harness (search + suggestions) |
| `internal/store` | journal + snapshot persistence |
| `internal/index` | orchestration engine (index passes, events, jobs, watch) |
| `internal/ignore` | gitignore semantics |
| `internal/api` | HTTP API v1 server |
| `internal/server` | http.Server lifecycle + graceful shutdown |
| `internal/pluginx` | Go plugin loader |
| `internal/config` | layered configuration (JSON file < env < flags) |
| `internal/lang`, `internal/symtab`, `internal/version`, `internal/logx` | shared model/logging |
| `pkg/core` | stable public facade over the engine |
| `pkg/api`, `pkg/store`, `pkg/pluginapi` | public contracts |
| `cmd/codesage` | the CLI |

## Storage format

```
<root>/.codesage/
  snapshot-<n>.snapshot   # gzip gob: graph + file meta + imports (versioned)
  journal-<n>.journal     # append-only symbol/file records + compaction
```

## Concurrency model

The graph is mutex-guarded for concurrent `AddSymbol` from worker goroutines;
the scan pipeline fans out extraction and ingests results through one
serialized path (`ingest`) to keep the graph consistent while searches stay
read-locked. Events are emitted on a buffered channel consumed by
`/v1/events` (SSE) and the watcher. Errors never abort indexing; they surface
in stats and logs.

## Design constraints (why zero deps)

- No external storage engine: the on-disk format is versioned gob + gzip.
- No third-party fuzzy matcher: heuristic scoring is ~120 lines.
- No HTTP framework: `net/http` with Go 1.22 method+wildcard routing.
- Result: `go build` needs nothing beyond the toolchain; the Docker image has
  no OS layer (scratch).