#!/bin/bash
set -eu
out=${1:?pass an output directory}
sdk=${OHOS_NATIVE_SDK:?set OHOS_NATIVE_SDK to the OpenHarmony native SDK directory}
src=$(dirname "$0")
mkdir -p "$out"
"$sdk/llvm/bin/clang" --target=aarch64-linux-ohos --sysroot="$sdk/sysroot" \
  -std=c17 -ffreestanding -fPIC -nostdlib -fuse-ld=lld -shared -O2 -Wall -Wextra -Werror \
  -Wl,-soname,libpthread_demo.so,--no-as-needed -o "$out/libpthread_demo.so" "$src/module.c" \
  -L"$sdk/sysroot/usr/lib/aarch64-linux-ohos" -l:libace_napi.z.so -l:libhitrace_ndk.z.so -luv -lc
python3 "$src/build_hap.py" "$out/libpthread_demo.so" "$out/native-pthread.hap"
