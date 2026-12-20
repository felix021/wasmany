#!/usr/bin/env bash
# Build a separate site so a diagnostic runtime cannot replace release assets.
set -euo pipefail
site=${1:?Pass a new directory outside web for the diagnostic site}
site=$(realpath -m "$site")
cd "$(dirname "$0")/../../.."
if [[ "$(realpath -m "$site")/" == "$(realpath web)/"* ]]; then
  echo 'Choose a directory outside web' >&2
  exit 2
fi
mkdir "$site"
cp -a web/. "$site/"
for platform in android ios unified; do
  tags=wasmany_memstats
  output="$site/runtime/wasmany"
  if [[ $platform != unified ]]; then
    tags+=",wasmany_$platform"
    output+="-$platform"
  fi
  GOOS=js GOARCH=wasm go build -tags "$tags" -trimpath -ldflags="-s -w" -o "$output.wasm" ./cmd/wasmany-wasm
  gzip -n -1 -c "$output.wasm" > "$output.wasm.gz"
done
