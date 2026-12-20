#!/bin/bash
set -eu
out=${1:?pass an output directory}
mkdir -p "$out"
src=$(dirname "$0")
flags=(-target aarch64-linux-ohos -ffreestanding -fPIC -nostdlib -fuse-ld=lld -shared)
# Provide only a SONAME for the ELF dependency list. This file is never packaged.
clang "${flags[@]}" -Wl,-soname,libnative_drawing.so -o "$out/libnative_drawing.so" -x c /dev/null
headers=(-isystem "${NODE_INCLUDE:-/usr/include/node}")
if [[ -n ${DRAWING_INCLUDE:-} ]]; then
  headers+=(-isystem "$DRAWING_INCLUDE" -DUSE_DRAWING_SDK)
fi
clang "${flags[@]}" "${headers[@]}" -O2 -Wall -Wextra -Werror -Wno-deprecated-declarations \
  -Wl,-soname,libdrawing.so,--no-as-needed -o "$out/libdrawing.so" "$src/module.c" "$out/libnative_drawing.so"
if [[ ${2:-} == --library-only ]]; then exit 0; fi
WASMANY_DRAWING_SO="$out/libdrawing.so" WASMANY_DRAWING_HAP="$out/drawing.hap" \
  go test -count=1 -run TestCompiledDrawing ./pkg/harmony
