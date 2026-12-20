#!/bin/bash
set -eu
out=${1:?pass an output directory}
sdk=${OHOS_NATIVE_SDK:?set OHOS_NATIVE_SDK to the OpenHarmony native SDK directory}
src=$(dirname "$0")
mkdir -p "$out"
for module in producer consumer; do
  libs=(-l:libpixelmap_ndk.z.so -l:libace_napi.z.so)
  if [ "$module" = consumer ]; then
    libs+=(-lpixelmap -lnative_buffer)
  fi
  "$sdk/llvm/bin/clang++" --target=aarch64-linux-ohos --sysroot="$sdk/sysroot" \
    -std=c++20 -fno-exceptions -fno-rtti -ffreestanding -fPIC -nostdlib -fuse-ld=lld -shared \
    -O2 -Wall -Wextra -Werror -Wno-deprecated-declarations \
    -Wl,-soname,"libpixel_${module}.so",--no-as-needed -o "$out/libpixel_${module}.so" "$src/$module.cpp" \
    -L"$sdk/sysroot/usr/lib/aarch64-linux-ohos" "${libs[@]}"
done
python3 "$src/build_hap.py" "$out"
