#!/usr/bin/env bash
# Build the ARM64 UIKit nib registration and reuse sample used by the integration tests.
set -euo pipefail
if (( $# != 1 )); then
    echo "Usage: $0 path/to/nib.ipa" >&2
    exit 2
fi
output=$1
if [[ "$output" != /* ]]; then output="$PWD/$output"; fi
cd "$(dirname "$0")"

task_dir="${TMPDIR:-/tmp}/wasmany-tests/ios-nib"
mkdir -p "$task_dir"
work=$(mktemp -d "$task_dir/sdk.XXXXXX")
trap 'rm -rf "$work"' EXIT

darwin=${DARWIN_SDK:-$HOME/.swiftpm/swift-sdks/darwin.artifactbundle}
sdk=${IOS_SDK:-$darwin/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk}
compilers=("$HOME"/.local/share/swiftly/toolchains/*/usr/bin/clang)
cc=${CLANG_BIN:-${compilers[-1]}}
if [[ ! -x "$cc" ]]; then cc=$(command -v clang || echo clang); fi
ld=${LD64_LLD:-$darwin/toolset/bin/ld64.lld}

"$cc" -target arm64-apple-ios16.0 -isysroot "$sdk" -fobjc-arc -O2 -c main.m -o "$work/main.o"
"$ld" -arch arm64 -platform_version ios 16.0.0 26.5 -syslibroot "$sdk" \
    -F"$sdk/System/Library/Frameworks" -L"$sdk/usr/lib" "$work/main.o" \
    -framework UIKit -framework Foundation -lobjc -lSystem -o "$work/Nib"

python3 - "$work/Nib" "$output" "$PWD/fixtures" <<'PYTHON'
from pathlib import Path
import plistlib
import sys
import zipfile

executable, ipa, fixtures = map(Path, sys.argv[1:])
with zipfile.ZipFile(ipa, "w") as package:
    for file in sorted(fixtures.rglob("*.nib")):
        if file.is_file():
            package.write(file, "Payload/Nib.app/" + file.relative_to(fixtures).as_posix())
    package.writestr("Payload/Nib.app/SDCAlertView-LICENSE", (fixtures / "LICENSE").read_bytes())
    package.write(executable, "Payload/Nib.app/Nib")
    package.writestr("Payload/Nib.app/Info.plist", plistlib.dumps({
        "CFBundleExecutable": "Nib",
        "CFBundleName": "Nib",
        "CFBundleIdentifier": "org.example.ios.nib",
    }))
PYTHON
