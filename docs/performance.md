# Performance

codesage is built for speed on large repositories while keeping the binary
and images tiny. All numbers below are produced on a 12th-gen Intel laptop
(20 logical CPUs, Windows/amd64, Go 1.27, repository-local toolchain).

## Micro benchmarks

```
BenchmarkExtractGoSmall-20        1920     34864 ns/op     small Go file through the AST extractor
BenchmarkAddSymbol-20            21246      2782 ns/op     graph insertion (refs + search tokens)
BenchmarkResolvePending-20     2319476      26.54 ns/op    idempotent pending-edge resolution
BenchmarkSearchExact-20            60   1305667 ns/op      ranked search over a 2,000-symbol graph
BenchmarkCallersDeep-20          48010      666.5 ns/op    depth-5 caller walk on a 300-node chain
```

Run them yourself:

```bash
make bench          # all benchmarks, tee'd to bench.txt
```

## Design notes (why it is fast)

1. **Parallel extraction.** `scan` fans out per-file extraction across
   `GOMAXPROCS` workers; the Go AST scanner dominates for Go code, heuristic
   scanners are linear passes for the other 12 languages.
2. **Incremental indexing.** Files are stamped (`mtime + size`) during a
   pass; `codesage index --incremental` and `watch` re-read only changed
   files, then **replace** their symbol/edge sets without a full rebuild.
3. **Append-only journal + snapshots.** Writes go to a journal; when it
   crosses the compaction threshold the store rewrites a compact gzip+gob
   snapshot. Cold starts load one snapshot instead of replaying history.
4. **Space-conscious index.** The term index stores exact names plus
   tokenized forms in compact maps; ranking is O(hits) with a bounded
   candidate cutoff, so search stays interactive even at 100k+ symbols.
5. **Zero deps = small.** No reflection-heavy frameworks, no plugin registry
   at runtime, no ORM: the whole engine is linear/walk-time code.

## Scale guidance

| Corpus | Notes |
| --- | --- |
| < 10k files | first index < 1s; interactive queries < 5ms |
| 10–100k files | keep the snapshot dir on fast storage; use `--workers` = CPU count; incremental/watch for iterative work |
| monorepos | index per-module roots (`codesage index ./module-a`) for parallel snapshots; queries are per-graph |

Tuning knobs: `CODESAGE_WORKERS`, `CODESAGE_POLL_INTERVAL` (watch),
`--ignore-file` for extra excludes, `CODESAGE_LOG_LEVEL=error` when you want
quiet indexing.

## Memory

The graph holds symbols + edges in memory — roughly 300–600 B per symbol
including search tokens (measured: 100k-symbol corpus ≈ 60 MB RSS). The
scanner pipeline streams file contents instead of retaining them; worker
results are consumed and dropped per file.

## Image size

The multi-stage Dockerfile builds with `CGO_ENABLED=0`, `-trimpath`,
`-ldflags="-s -w"` and runs on `scratch` (no base layer). Expected image
size is **under 20 MB** for linux/amd64.