#!/usr/bin/env bash
# Build an unsigned guest APK with the local Android SDK.
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
sdk=${ANDROID_SDK_ROOT:?set ANDROID_SDK_ROOT}
tools=$sdk/build-tools/${BUILD_TOOLS_VERSION:-36.1.0}
jar=$sdk/platforms/android-${ANDROID_API:-35}/android.jar
out=${1:?pass the output APK path}
work=$(mktemp -d "${TMPDIR:-/tmp}/wasmany-listview.XXXXXX")
trap 'rm -rf "$work"' EXIT

"$tools/aapt2" compile --dir "$src/res" -o "$work/res.zip"
"$tools/aapt2" link -I "$jar" --manifest "$src/AndroidManifest.xml" --java "$work" -o "$out" "$work/res.zip"
javac -encoding UTF-8 --release 8 -cp "$jar" -d "$work" "$src/Main.java" "$work/org/example/listview/R.java"
"$tools/d8" --lib "$jar" --min-api 26 --output "$work" "$work"/org/example/listview/*.class
python3 - "$out" "$work/classes.dex" <<'PY'
import sys
import zipfile

with zipfile.ZipFile(sys.argv[1], 'a') as apk:
    apk.write(sys.argv[2], 'classes.dex')
PY
