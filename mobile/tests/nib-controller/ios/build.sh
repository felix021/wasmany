#!/usr/bin/env bash
# Build the ARM64 UIKit nib-backed controller sample used by the integration tests.
set -euo pipefail
if (( $# != 1 )); then
    echo "Usage: $0 path/to/nib-controller.ipa" >&2
    exit 2
fi
output=$1
if [[ "$output" != /* ]]; then output="$PWD/$output"; fi
cd "$(dirname "$0")"

task_dir="${TMPDIR:-/tmp}/wasmany-tests/ios-scene"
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
    -U ___isPlatformVersionAtLeast -framework UIKit -framework Foundation -lobjc -lSystem -o "$work/NibController"

fixtures="$PWD/../../nib/ios/fixtures"
python3 prepare_nib.py "$fixtures/ActionCell.nib/runtime.nib" "$work/Landing.nib"

python3 - "$work/NibController" "$work/Landing.nib" "$output" "$fixtures/LICENSE" <<'PYTHON'
from pathlib import Path
import plistlib
import sys
import zipfile

executable, nib, ipa, license_file = map(Path, sys.argv[1:])
app = "Payload/NibController.app/"
bundle = app + "Screens.bundle/"
with zipfile.ZipFile(ipa, "w") as package:
    folder = bundle + "Base.lproj/Landing.nib/"
    package.writestr(folder + "objects-12.3+.nib", "older layout")
    package.write(nib, folder + "objects-16.0+.nib")
    package.writestr(folder + "objects-99.0+.nib", "future layout")
    package.write(license_file, app + "SDCAlertView-LICENSE")
    package.writestr(app + "Landing.nib", "main bundle is not where the controller nib lives")
    package.write(executable, app + "NibController")
    package.writestr(bundle + "Info.plist", plistlib.dumps({
        "CFBundleIdentifier": "org.example.ios.nibcontroller.screens",
        "CFBundlePackageType": "BNDL",
        "CFBundleDevelopmentRegion": "en",
    }))
    package.writestr(app + "Info.plist", plistlib.dumps({
        "CFBundleExecutable": "NibController",
        "CFBundleName": "NibController",
        "CFBundleIdentifier": "org.example.ios.nibcontroller",
        "CFBundlePackageType": "APPL",
        "CFBundleDevelopmentRegion": "en",
    }))
PYTHON
