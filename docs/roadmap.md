# Roadmap

Roughly in priority order. Nothing here is promised — this is the plan,
not a contract.

## Near term

- [ ] **More heuristic languages** — shell, Lua, Elixir, Scala, OCaml specs
      for the generic scanner (each is ~30 lines of regex config).
- [ ] **Cross-reference refs** — include definition/use of variables and
      type references in the graph (today: call + import edges).
- [ ] **Query language** — `query "kind:method lang:go scope:Client"` filters.
- [ ] **`codesage diff`** — index two snapshots and report added/removed/
      moved symbols (rename detection by body similarity).
- [ ] **Snippet extraction** — fetch the defining lines of a hit for
      editor hover / agent context.

## Medium term

- [ ] **LSP-ish server mode** — integrate with editors via the HTTP API or a
      small LSP bridge (`codesage serve` already streams indexing events).
- [ ] **Embeddable watcher daemon** — systemd/launchd units so editors get
      warm indexes without launching a console.
- [ ] **Benchmark CI** — `benchstat`-based regression gate in CI.
- [ ] **`codesage search` unified CLI** — merge query/graph/export under one
      subcommand with `--format` flags.

## Long term

- [ ] **Distributed indexing** — shard large monorepos across machines and
      merge snapshots.
- [ ] **Plugin registry** — a `codesage plugins --install <name>` marketplace
      with signed binaries.
- [ ] **Native bindings** — small C ABI + cgo-less FFI so other tools embed
      the engine without a subprocess.
- [ ] **Web UI** — a tiny static panel served by `serve` for browsing the
      graph in a browser.

## Always

- Zero third-party dependencies in the core module (plugin modules may
  vendor their own deps).
- Backward-compatible storage format: old snapshots must keep loading (new
  format versions get a migration, never silent corruption).