#!/usr/bin/env bash
# Build the Swift Foundation URLRequest sample for ARM64 iOS.
set -euo pipefail
if (( $# != 1 )); then
    echo "Usage: $0 path/to/swift-request.ipa" >&2
    exit 2
fi
output=$1
if [[ "$output" != /* ]]; then output="$PWD/$output"; fi
cd "$(dirname "$0")"

task_dir="${TMPDIR:-/tmp}/wasmany-tests/ios-bridge"
mkdir -p "$task_dir/module-cache"
work=$(mktemp -d "$task_dir/sdk.XXXXXX")
trap 'rm -rf "$work"' EXIT

darwin=${DARWIN_SDK:-$HOME/.swiftpm/swift-sdks/darwin.artifactbundle}
sdk=${IOS_SDK:-$darwin/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk}
toolchains=("$HOME"/.local/share/swiftly/toolchains/*/usr/bin)
cc=${CLANG_BIN:-${toolchains[-1]}/clang}
swift=${SWIFTC_BIN:-${toolchains[-1]}/swiftc}
if [[ ! -x "$cc" ]]; then cc=$(command -v clang || echo clang); fi
if [[ ! -x "$swift" ]]; then swift=$(command -v swiftc || echo swiftc); fi
ld=${LD64_LLD:-$darwin/toolset/bin/ld64.lld}
swift_resources=${SWIFT_IOS_RESOURCES:-$darwin/Developer/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift}

"$cc" -target arm64-apple-ios16.0 -isysroot "$sdk" -fobjc-arc -O2 -c main.m -o "$work/main.o"
"$swift" -target arm64-apple-ios16.0 -sdk "$sdk" -resource-dir "$swift_resources"  \
    -module-cache-path "$task_dir/module-cache" -O -parse-as-library \
    -module-name SwiftRequest -emit-object Request.swift -o "$work/Request.o"
"$ld" -arch arm64 -platform_version ios 16.0.0 26.5 -syslibroot "$sdk" \
    -F"$sdk/System/Library/Frameworks" -L"$sdk/usr/lib" -L"$sdk/usr/lib/swift" \
    "$work/main.o" "$work/Request.o" -framework UIKit -framework Foundation -framework WebKit \
    -lswiftCore -lswiftFoundation -lswiftObjectiveC \
    -lobjc -lSystem -o "$work/SwiftRequest"

python3 - "$work/SwiftRequest" "$output" <<'PYTHON'
from pathlib import Path
import plistlib
import sys
import zipfile

executable, ipa = map(Path, sys.argv[1:])
with zipfile.ZipFile(ipa, "w") as package:
    package.write(executable, "Payload/SwiftRequest.app/SwiftRequest")
    package.writestr("Payload/SwiftRequest.app/bridge space %20 # 中文.html", "<title>Swift bundle file URL</title>")
    package.writestr("Payload/SwiftRequest.app/Info.plist", plistlib.dumps({
        "CFBundleExecutable": "SwiftRequest",
        "CFBundleName": "SwiftRequest",
        "CFBundleIdentifier": "org.example.ios.swiftrequest",
    }))
PYTHON
