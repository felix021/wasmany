#!/bin/bash
set -eu
out=${1:?pass an output directory}
mkdir -p "$out"
python3 "$(dirname "$0")/build_hap.py" "$out/tasks.hap"
WASMANY_TASKS_HAP="$out/tasks.hap" go test -count=1 -run TestCompiledTasks ./pkg/harmony
