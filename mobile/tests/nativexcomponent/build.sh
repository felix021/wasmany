#!/bin/bash
set -eu
out=${1:?pass an output directory}
sdk=${OHOS_NATIVE_SDK:?set OHOS_NATIVE_SDK to the OpenHarmony native SDK directory}
src=$(dirname "$0")
mkdir -p "$out"
"$sdk/llvm/bin/clang" --target=aarch64-linux-ohos --sysroot="$sdk/sysroot" \
  -ffreestanding -fPIC -nostdlib -fuse-ld=lld -shared -O2 -Wall -Wextra -Werror \
  -Wl,-soname,libxcomponent_demo.so,--no-as-needed -o "$out/libxcomponent_demo.so" "$src/module.c" \
  -L"$sdk/sysroot/usr/lib/aarch64-linux-ohos" -lnative_window -l:libace_ndk.z.so -l:libace_napi.z.so
python3 "$src/build_hap.py" "$out/libxcomponent_demo.so" "$out/native-xcomponent.hap"
