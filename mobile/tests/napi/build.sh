#!/bin/bash
set -eu
out=${1:?pass an output directory}
mkdir -p "$out"
clang -target aarch64-linux-ohos -ffreestanding -fPIC -O2 -fstack-protector-strong -nostdlib -fuse-ld=lld -shared \
  -isystem "${NODE_INCLUDE:-/usr/include/node}" -Wno-deprecated-declarations \
  -Wl,-soname,libcounter.so -o "$out/libcounter.so" "$(dirname "$0")/module.c"
if [[ ${2:-} == --library-only ]]; then exit 0; fi
WASMANY_NAPI_SO="$out/libcounter.so" WASMANY_NAPI_HAP="$out/native.hap" \
  go test -count=1 -run TestCompiledNative ./pkg/harmony
