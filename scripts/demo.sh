#!/usr/bin/env bash
# codesage self-demo: index this repository and show off the engine.
# Usage: make demo   (or)   ./scripts/demo.sh [root]
set -euo pipefail

ROOT="${1:-.}"
BIN="bin/codesage"

if [ ! -x "$BIN" ]; then
  echo "building $BIN ..." >&2
  make build
fi

echo "==> indexing $ROOT"
"$BIN" index "$ROOT"

echo
echo "==> stats"
"$BIN" stats --root "$ROOT"

echo
echo "==> search: symbols matching 'graph'"
"$BIN" query --root "$ROOT" "graph" -n 5

echo
echo "==> callers of Graph.AddSymbol (depth 2)"
"$BIN" graph --root "$ROOT" "Graph.AddSymbol" --callers --depth 2

echo
echo "==> what does Engine.Index call?"
"$BIN" graph --root "$ROOT" "Engine.Index" --callees --depth 1

echo
echo "==> export a mermaid graph of the first 40 symbols"
"$BIN" export --root "$ROOT" --format mermaid -n 40 | head -20

echo
echo "done. Serve the API with:  codesage serve --root $ROOT"