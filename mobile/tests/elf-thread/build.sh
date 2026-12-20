#!/usr/bin/env bash
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
ndk=${ANDROID_NDK_ROOT:?set ANDROID_NDK_ROOT}
out=${1:?pass the output SO path}
"$ndk/toolchains/llvm/prebuilt/${NDK_HOST_TAG:-linux-x86_64}/bin/aarch64-linux-android26-clang" \
    -shared -fPIC -O2 -Wall -Wextra -Werror -Wl,--no-undefined \
    -o "$out" "$src/worker.c"
