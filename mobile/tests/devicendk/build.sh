#!/bin/bash
set -eu
out=${1:?pass an output directory}
sdk=${OHOS_NATIVE_SDK:?set OHOS_NATIVE_SDK to the OpenHarmony native SDK directory}
src=$(dirname "$0")
mkdir -p "$out"
flags=(--target=aarch64-linux-ohos --sysroot="$sdk/sysroot" -ffreestanding -fPIC -nostdlib
       -fuse-ld=lld -shared -O2 -Wall -Wextra -Werror)
libs=(-L"$sdk/sysroot/usr/lib/aarch64-linux-ohos" -l:libdeviceinfo_ndk.z.so -l:libace_napi.z.so)
"$sdk/llvm/bin/clang" "${flags[@]}" -Wl,-soname,libdeviceinfo_demo.so,--no-as-needed \
  -o "$out/libdeviceinfo_demo.so" "$src/module.c" "${libs[@]}"
"$sdk/llvm/bin/clang" "${flags[@]}" -DPROBE_BUILD_HOST -Wl,-soname,libdeviceinfo_denied.so,--no-as-needed \
  -o "$out/libdeviceinfo_denied.so" "$src/module.c" "${libs[@]}"
if [[ ${2:-} == --library-only ]]; then exit 0; fi
python3 "$src/build_hap.py" "$out/libdeviceinfo_demo.so" "$out/device-info.hap"
