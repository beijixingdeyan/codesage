# Quickstart — 60 seconds to value

```bash
# 1. build
make build

# 2. index anything (gitignore-aware, parallel workers)
codesage index .                  # creates <root>/.codesage by default
codesage index src --o /tmp/state # or a custom snapshot dir

# 3. search — ranked: exact > prefix/camel tokens > fuzzy
codesage query "LoadConfig"
codesage query --json "LoadConfig" -n 20     # machine-readable
codesage query --lang go "parse"

# 4. graph — who calls what, who is called by whom
codesage graph "AddSymbol" --callers --depth 2
codesage graph "Run" --callees          # what does Run call?
codesage graph "Graph.AddSymbol"        # resolve by name, no IDs needed

# 5. live indexing while you code
codesage watch --interval 2s

# 6. HTTP API for editors and agents
codesage serve --addr 127.0.0.1:8787 &
curl -s "http://127.0.0.1:8787/v1/query?q=engine"
curl -s http://127.0.0.1:8787/v1/stats

# 7. export for other tooling
codesage export --format dot --out graph.dot
codesage export --format mermaid         # paste into a mermaid renderer
codesage export --format csv -n 100
```

## Configuration order

`codesage.json` (index root) < `--config file.json` < `CODESAGE_*` env vars <
CLI flags. Check the effective values:

```bash
codesage config
```

## A realistic session

```bash
git clone <some-big-repo> && cd <some-big-repo>
codesage index .
codesage query "tokenize"          # find that tokenizer you forgot
codesage graph "Tokenizer.Tokenize" --callers --depth 2
codesage stats                     # languages, symbols, store size
codesage export --format mermaid > /tmp/imports.mmd
```