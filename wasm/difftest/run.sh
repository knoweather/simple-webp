#!/usr/bin/env bash
# Build the WASM module and run the differential test against sharp/libwebp.
# Usage:  ./wasm/difftest/run.sh [--with-jsquash]
set -euo pipefail
cd "$(dirname "$0")/../.."

GO="${GO_BIN:-go}"
GOROOT="$("$GO" env GOROOT)"
export GOOS=js GOARCH=wasm
"$GO" build -o wasm/example/main.wasm ./wasm/main
cp "$GOROOT/lib/wasm/wasm_exec.js" wasm/example/wasm_exec.js
unset GOOS GOARCH

cd wasm/difftest
if [ ! -d node_modules/sharp ]; then
  npm install
fi
exec node diff.mjs --goroot "$GOROOT" "$@"
