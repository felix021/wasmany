#!/bin/bash
set -eu
out=${1:?pass an output directory}
mkdir -p "$out"
python3 "$(dirname "$0")/build_hap.py" "$out/arkperf.hap"
WASMANY_ARKPERF_HAP="$out/arkperf.hap" go test -count=1 -run '^TestArkNestedPaintReuse$' ./pkg/harmony
