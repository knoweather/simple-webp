# Build the WASM decoder for the browser (Windows).
# Usage:  pwsh wasm/build.ps1
# Uses the go on PATH; set GO_BIN to a full path to pick a specific toolchain.
$ErrorActionPreference = "Stop"

$go = $env:GO_BIN
if (-not $go) { $go = "go" }

$goroot = & $go env GOROOT
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$env:GOOS = "js"
$env:GOARCH = "wasm"

& $go build -o wasm/example/main.wasm ./wasm/main
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Copy-Item "$goroot/lib/wasm/wasm_exec.js" -Destination wasm/example/wasm_exec.js -Force
Write-Host "built wasm/example/main.wasm (+ wasm_exec.js)"
