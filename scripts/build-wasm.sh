#!/usr/bin/env bash
# Build the playground's WebAssembly from a meow checkout into
# static/playground. The one build serves both meow and Whisker: the page
# calls runWhisker.
#
#   scripts/build-wasm.sh <path-to-meow-checkout>
set -euo pipefail

meow="$(cd "${1:?usage: scripts/build-wasm.sh <path-to-meow-checkout>}" && pwd)"
out="$(cd "$(dirname "$0")/.." && pwd)/static/playground"
mkdir -p "$out"

(
  cd "$meow"
  GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$out/whisker.wasm" ./cmd/playground
)
# The runtime glue must come from the toolchain that compiled the wasm.
cp "$(cd "$meow" && go env GOROOT)/lib/wasm/wasm_exec.js" "$out/wasm_exec.js"
echo "built $out/whisker.wasm"
