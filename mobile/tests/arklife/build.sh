#!/bin/bash
set -eu
out=${1:?pass an output directory}
mkdir -p "$out"
python3 "$(dirname "$0")/build_hap.py" "$out/arklife.hap"
WASMANY_ARKLIFE_HAP="$out/arklife.hap" go test -count=1 -run '^TestCompiledArkLifecycle$' ./pkg/harmony
