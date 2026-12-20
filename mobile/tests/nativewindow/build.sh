#!/bin/bash
set -eu
out=${1:?pass an output directory}
sdk=${OHOS_NATIVE_SDK:?set OHOS_NATIVE_SDK to the OpenHarmony native SDK directory}
src=$(dirname "$0")
mkdir -p "$out"
"$sdk/llvm/bin/clang" --target=aarch64-linux-ohos --sysroot="$sdk/sysroot" \
  -ffreestanding -fPIC -nostdlib -fuse-ld=lld -shared -O2 -Wall -Wextra -Werror \
  -Wl,-soname,libsurface_demo.so,--no-as-needed -o "$out/libsurface_demo.so" "$src/module.c" \
  -L"$sdk/sysroot/usr/lib/aarch64-linux-ohos" -lnative_window -lnative_image -l:libace_napi.z.so
if [[ ${2:-} == --library-only ]]; then exit 0; fi
python3 "$src/build_hap.py" "$out/libsurface_demo.so" "$out/native-window.hap"
