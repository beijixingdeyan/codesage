# codesage self-demo on Windows PowerShell.
# Usage: .\scripts\demo.ps1 [root]
param([string]$Root = ".")

$bin = "bin\codesage.exe"
if (-not (Test-Path $bin)) {
    Write-Host "building $bin ..."
    make build
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

Write-Host "==> indexing $Root"
& $bin index $Root

Write-Host "`n==> stats"
& $bin stats --root $Root

Write-Host "`n==> search: symbols matching 'graph'"
& $bin query --root $Root "graph" -n 5

Write-Host "`n==> callers of Graph.AddSymbol (depth 2)"
& $bin graph --root $Root "Graph.AddSymbol" --callers --depth 2

Write-Host "`n==> export a dot graph of the first 40 symbols"
& $bin export --root $Root --format dot -n 40 | Select-Object -First 20

Write-Host "`ndone. Serve the API with:  codesage serve --root $Root"