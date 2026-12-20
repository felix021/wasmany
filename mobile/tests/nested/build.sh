#!/usr/bin/env bash
# Build an unsigned guest APK with the local Android SDK and AndroidX Core AAR.
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
sdk=${ANDROID_SDK_ROOT:?set ANDROID_SDK_ROOT}
tools=$sdk/build-tools/${BUILD_TOOLS_VERSION:-36.1.0}
jar=$sdk/platforms/android-${ANDROID_API:-35}/android.jar
out=${1:?pass the output APK path}
core=${ANDROIDX_CORE_AAR:-}
if [[ -z $core ]]; then
    for candidate in "${GRADLE_USER_HOME:-$HOME/.gradle}"/caches/modules-2/files-2.1/androidx.core/core/1.13.1/*/core-1.13.1.aar; do
        if [[ -f $candidate ]]; then core=$candidate; break; fi
    done
fi
: "${core:?set ANDROIDX_CORE_AAR to an AndroidX Core 1.13.1 AAR}"
work=$(mktemp -d "${TMPDIR:-/tmp}/wasmany-nested.XXXXXX")
trap 'rm -rf "$work"' EXIT
unzip -p "$core" classes.jar > "$work/core.jar"
"$tools/aapt2" link -I "$jar" --manifest "$src/AndroidManifest.xml" -o "$out"
javac -encoding UTF-8 --release 8 -cp "$jar:$work/core.jar" -d "$work" "$src/Main.java" "$src/Detail.java"
"$tools/d8" --lib "$jar" --min-api 26 --output "$work" "$work"/org/example/nested/*.class "$work/core.jar"
python3 - "$out" "$work" <<'PY'
import pathlib
import sys
import zipfile

with zipfile.ZipFile(sys.argv[1], 'a') as apk:
    for dex in pathlib.Path(sys.argv[2]).glob('classes*.dex'):
        apk.write(dex, dex.name)
PY
