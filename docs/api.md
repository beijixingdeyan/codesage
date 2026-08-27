# HTTP API v1

`codesage serve` (default `127.0.0.1:8787`) exposes the v1 API plus the
**embedded web UI** at `GET /`. Every API response is JSON; errors use
`{"error": "...", "request": "<rid>"}` with a non-2xx status. Requests get
a `X-Request-ID` header and are logged. The UI is a single self-contained
HTML page (no external assets) that talks only to this API.

## Endpoints

### `GET /`
The embedded web UI: search, interactive call-graph neighborhood view,
file browser, statistics, one-click re-index. Clients sending
`Accept: application/json` receive the machine-readable service
descriptor instead:
```json
{"service": "codesage", "version": "dev", "api": "/v1",
 "endpoints": ["/v1/health", "/v1/query", "..."]}
```

### `GET /v1/health`
```json
{"status": "ok", "uptime": "1m2s", "symbols": 12345}
```

### `GET /v1/version`
```json
{"version": "1.2.3", "commit": "abc1234", "goos": "linux", "goarch": "amd64",
 "string": "codesage 1.2.3 (commit abc1234, built unknown, linux/amd64)"}
```

### `GET /v1/stats`
Engine + storage statistics (graph stats embedded at the top level):
```json
{"files": 320, "symbols": 12345, "languages": {"go": 9000}, "topImports": [...],
 "byKind": {"func": 8000}, "exported": 10000, "directories": 40,
 "root": "/repo", "snapshot": "/repo/.codesage", "bytes": 8321,
 "changed": 0, "duration": 240, "fromSnapshot": false, "journalOps": 4,
 "errors": [], "perLanguage": {"go": 2}}
```

### `GET /v1/query?q=<term>&limit=20&lang=go`
Ranked search. `limit=0` means all results. `lang` filters by language.
```json
{"query": "engine", "duration": "1.2ms", "total": 2, "hits": [
  {"id": "index.go|212|Engine", "name": "Engine", "kind": "struct", "lang": "go",
   "file": "internal/index/index.go", "line": 212, "exported": true, "score": 5.0}
]}
```

### `GET /v1/suggest?q=<pre>&limit=15`
Completion suggestions (exported-first).
```json
{"suggestions": ["LoadConfig", "LoadFile", "logger"]}
```

### `GET /v1/symbol/{name}`
Every symbol with the exact name in the graph (case-sensitive):
```json
{"name": "Run", "symbols": [
  {"ID": "cmd.go|41|Run", "Name": "Run", "Kind": "func", "Lang": "go",
   "File": "cmd/codesage/main.go", "Line": 41, "EndLine": 63, "Scope": "",
   "Doc": "run dispatches subcommands.", "Exported": true}
]}
```

### `GET /v1/graph/{name-or-id}/callers?depth=2` / `.../callees?depth=2`
Traversal from a symbol resolved by **name** (best search hit) or **id**
(literal graph node id). Depth 0/1 are equivalent (one hop).
```json
{"name": "AddSymbol", "callers": [ {"ID": "...", "Name": "ingest", ...} ], "depth": 2}
```

### `GET /v1/importers?name=<module>`
Files whose import set includes the given module/package name.
```json
{"name": "fmt", "files": ["a.go", "b.go"]}
```

### `GET /v1/files?lang=go&page=1&per=200`
Paginated file metadata (pagination caps: 1–1000 per page).
```json
{"total": 320, "page": 1, "per": 200, "files": [ {"path": "a.go", "lang": "go", ...} ]}
```

### `GET /v1/file/{path}`
Every symbol of one indexed file (the path may contain slashes and is
matched verbatim against the symbol's `File` field). Missing files return
an empty list, not an error.
```json
{"path": "cmd/main.go", "count": 12, "symbols": [ {"ID": "...", "Name": "Run", "Kind": "func", ...} ]}
```

### `GET /v1/jobs`
Background jobs (e.g. POST /v1/index):
```json
{"jobs": [{"id": "jb_1", "started": "...", "status": "running", "files": 0, "symbols": 0}]}
```

### `POST /v1/index`
Trigger an async full re-index. Honor the configured excludes; `root`
defaults to the engine root.
```json
{"status": "accepted", "root": "/repo", "workers": 8}
```
Poll `GET /v1/jobs` to track completion.

### `GET /v1/events` — SSE
Server-Sent Events stream of indexing events (`text/event-stream`). The first
frame is always a `hello` snapshot; subsequent frames carry engine events
(`start` / `file` / `done` / `change`):
```
event: hello
data: {"symbols": 12345}

event: done
data: {"type": "done", "files": 320, "symbols": 12345, "took": "240ms", "ts": "..."}
```
Requires a flush-capable response writer (real HTTP servers; the Go
`httptest` recorder is not flushable and gets 501).

## Error conventions

| Status | Meaning |
| --- | --- |
| 400 | missing/invalid parameter (e.g. `?q=` for query) |
| 404 | unknown symbol name |
| 405 | wrong method for a known path |
| 500 | handler panic (recovered + logged with request id) |

## Stability

Paths and envelope field names are stable within v1. Breaking changes land
under `/v2`. The package `pkg/api` mirrors this contract for embedders.