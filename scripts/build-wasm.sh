#!/usr/bin/env bash
# Build the playground's WebAssembly from cmd/playground into
# static/playground. The page calls runWhisker.
#
#   scripts/build-wasm.sh
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="$root/static/playground"
mkdir -p "$out"

(
  cd "$root"
  GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$out/whisker.wasm" ./cmd/playground
)
# The runtime glue must come from the toolchain that compiled the wasm.
cp "$(cd "$root" && go env GOROOT)/lib/wasm/wasm_exec.js" "$out/wasm_exec.js"
echo "built $out/whisker.wasm"
