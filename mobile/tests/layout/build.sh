#!/usr/bin/env bash
# Build an unsigned guest APK with the local Android SDK.
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
sdk=${ANDROID_SDK_ROOT:?set ANDROID_SDK_ROOT}
tools=$sdk/build-tools/${BUILD_TOOLS_VERSION:-36.1.0}
jar=$sdk/platforms/android-${ANDROID_API:-35}/android.jar
out=${1:?pass the output APK path}
work=$(mktemp -d "${TMPDIR:-/tmp}/wasmany-layout.XXXXXX")
trap 'rm -rf "$work"' EXIT
"$tools/aapt2" compile --dir "$src/res" -o "$work/res.zip"
assets=()
if [[ ${ANDROID_GUEST:-} == webview ]]; then assets=(-A "$src/../webview/assets"); fi
"$tools/aapt2" link -I "$jar" "${assets[@]}" --manifest "$src/AndroidManifest.xml" --java "$work" -o "$out" "$work/res.zip"
main="$src/Main.java"
if [[ ${ANDROID_GUEST:-} == preferences ]]; then main="$src/../preferences/Main.java"; fi
if [[ ${ANDROID_GUEST:-} == files ]]; then main="$src/../files/Main.java"; fi
if [[ ${ANDROID_GUEST:-} == webview ]]; then main="$src/../webview/Main.java"; fi
if [[ ${ANDROID_GUEST:-} == dialogs ]]; then main="$src/../dialogs/Main.java"; fi
if [[ ${ANDROID_GUEST:-} == webclient ]]; then main="$src/../webclient/Main.java"; fi
if [[ ${ANDROID_GUEST:-} == webdata ]]; then main="$src/../webdata/Main.java"; fi
javac -encoding UTF-8 --release 8 -cp "$jar" -d "$work" "$main" "$work/org/example/layout/R.java"
"$tools/d8" --lib "$jar" --min-api 26 --output "$work" "$work"/org/example/layout/*.class
python3 - "$out" "$work/classes.dex" <<'PY'
import sys, zipfile
with zipfile.ZipFile(sys.argv[1], 'a') as z:
    z.write(sys.argv[2], 'classes.dex')
PY
