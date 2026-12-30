# Build the WASM module and run the differential test against sharp/libwebp.
# Usage:  pwsh wasm/difftest/run.ps1 [-WithJsquash]
param([switch]$WithJsquash)
$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "../..")

$go = $env:GO_BIN
if (-not $go) { $go = "go" }
$goroot = & $go env GOROOT
$env:GOOS = "js"
$env:GOARCH = "wasm"
& $go build -o wasm/example/main.wasm ./wasm/main
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Copy-Item "$goroot/lib/wasm/wasm_exec.js" -Destination wasm/example/wasm_exec.js -Force
Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue

Set-Location (Join-Path $PSScriptRoot ".")
if (-not (Test-Path "node_modules/sharp")) { npm install }
$argsList = @("diff.mjs", "--goroot", $goroot)
if ($WithJsquash) { $argsList += "--with-jsquash" }
& node @argsList
exit $LASTEXITCODE
