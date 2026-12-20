#!/bin/bash
set -eu
out=${1:?pass an output directory}
mkdir -p "$out"
python3 "$(dirname "$0")/build_hap.py" "$out/arklists.hap"
WASMANY_ARKLISTS_HAP="$out/arklists.hap" go test -count=1 -run '^TestCompiledLazyList$' ./pkg/harmony
