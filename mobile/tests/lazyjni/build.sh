#!/usr/bin/env bash
# Build an unsigned SDK/NDK test APK. An optional second path receives split APKs.
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
sdk=${ANDROID_SDK_ROOT:?set ANDROID_SDK_ROOT}
tools=$sdk/build-tools/${BUILD_TOOLS_VERSION:-36.1.0}
jar=$sdk/platforms/android-${ANDROID_API:-35}/android.jar
ndk=${ANDROID_NDK_ROOT:-$sdk/ndk/28.0.13004108}
host=${NDK_HOST_TAG:-linux-x86_64}
clang=$ndk/toolchains/llvm/prebuilt/$host/bin/aarch64-linux-android26-clang
out=${1:?pass the output APK path}
splits=${2:-}
work=$(mktemp -d "${TMPDIR:-/tmp}/wasmany-lazyjni.XXXXXX")
trap 'rm -rf "$work"' EXIT

"$tools/aapt2" link -I "$jar" --manifest "$src/AndroidManifest.xml" -o "$out"
javac -encoding UTF-8 --release 8 -cp "$jar" -d "$work" "$src/Main.java"
"$tools/d8" --lib "$jar" --min-api 26 --output "$work" "$work"/org/example/lazyjni/*.class
"$clang" -shared -fPIC -O2 -nostdlib -Wl,-soname,liblazyjni.so "$src/module.c" -o "$work/liblazyjni.so"

if [[ -n $splits ]]; then
    mkdir -p "$splits"
    "$tools/aapt2" link -I "$jar" --manifest "$src/AndroidManifest.xml" -o "$splits/base.apk"
    cat > "$work/SplitManifest.xml" <<'XML'
<manifest xmlns:android="http://schemas.android.com/apk/res/android"
    package="org.example.lazyjni" split="config.arm64_v8a">
    <application android:hasCode="false"/>
</manifest>
XML
    "$tools/aapt2" link -I "$jar" --manifest "$work/SplitManifest.xml" -o "$splits/split_config.arm64_v8a.apk"
fi

python3 - "$out" "$work" "$splits" <<'PY'
import pathlib
import sys
import zipfile

work = pathlib.Path(sys.argv[2])
with zipfile.ZipFile(sys.argv[1], 'a') as apk:
    apk.write(work / 'classes.dex', 'classes.dex')
    apk.write(work / 'liblazyjni.so', 'lib/arm64-v8a/liblazyjni.so')

if sys.argv[3]:
    splits = pathlib.Path(sys.argv[3])
    with zipfile.ZipFile(splits / 'base.apk', 'a') as apk:
        apk.write(work / 'classes.dex', 'classes.dex')
    with zipfile.ZipFile(splits / 'split_config.arm64_v8a.apk', 'a') as apk:
        apk.write(work / 'liblazyjni.so', 'lib/arm64-v8a/liblazyjni.so')
PY
