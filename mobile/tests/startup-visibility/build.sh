#!/usr/bin/env bash
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
out=${1:?pass the output directory}
mkdir -p "$out"
work=$(mktemp -d "$out/sdk.XXXXXX")
trap 'rm -rf "$work"' EXIT

android=${ANDROID_SDK_ROOT:?set ANDROID_SDK_ROOT}
tools="$android/build-tools/${BUILD_TOOLS_VERSION:-36.1.0}"
jar="$android/platforms/android-${ANDROID_API:-35}/android.jar"
mkdir -p "$work/classes" "$work/dex"
"$tools/aapt2" link --manifest "$src/AndroidManifest.xml" -I "$jar" -o "$out/blank.apk"
javac --release 8 -cp "$jar" -d "$work/classes" "$src/Main.java"
"$tools/d8" --lib "$jar" --min-api 26 --output "$work/dex" "$work/classes/org/example/startup/Main.class"

darwin=${DARWIN_SDK:-$HOME/.swiftpm/swift-sdks/darwin.artifactbundle}
ios=${IOS_SDK:-$darwin/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk}
compilers=("$HOME"/.local/share/swiftly/toolchains/*/usr/bin/clang)
cc=${CLANG_BIN:-${compilers[-1]}}
if [[ ! -x "$cc" ]]; then cc=$(command -v clang || echo clang); fi
ld=${LD64_LLD:-$darwin/toolset/bin/ld64.lld}
"$cc" -target arm64-apple-ios16.0 -isysroot "$ios" -fobjc-arc -O2 -c "$src/main.m" -o "$work/main.o"
"$ld" -arch arm64 -platform_version ios 16.0.0 26.5 -syslibroot "$ios" \
    -F"$ios/System/Library/Frameworks" -L"$ios/usr/lib" "$work/main.o" \
    -framework UIKit -framework WebKit -framework Foundation -lobjc -lSystem -o "$work/Blank"
python3 - "$work" "$out" <<'PYTHON'
from pathlib import Path
import plistlib
import sys
from zipfile import ZipFile

work, out = map(Path, sys.argv[1:])
with ZipFile(out / "blank.apk", "a") as package:
    package.write(work / "dex/classes.dex", "classes.dex")
with ZipFile(out / "blank.ipa", "w") as package:
    package.write(work / "Blank", "Payload/Blank.app/Blank")
    package.writestr("Payload/Blank.app/Info.plist", plistlib.dumps({
        "CFBundleExecutable": "Blank",
        "CFBundleName": "Blank WKWebView",
        "CFBundleIdentifier": "org.example.startup.ios",
    }))
PYTHON
python3 "$src/../arkentry/build_hap.py" "$out/entry.hap"
