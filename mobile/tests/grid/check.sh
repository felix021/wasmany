#!/usr/bin/env bash
# Compile a real ARM64 iOS client and check its layout in WasmAny.
set -euo pipefail
if (( $# > 1 )); then
    exit 2
fi
output=${1:-}
if [[ -n "$output" && "$output" != /* ]]; then
    output="$PWD/$output"
fi
cd "$(dirname "$0")/../../.."
task_dir="${TMPDIR:-/tmp}/wasmany-tests/grid"
mkdir -p "$task_dir"
work=$(mktemp -d "$task_dir/sdk.XXXXXX")
trap 'rm -rf "$work"' EXIT

darwin=${DARWIN_SDK:-$HOME/.swiftpm/swift-sdks/darwin.artifactbundle}
sdk=${IOS_SDK:-$darwin/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk}
compilers=("$HOME"/.local/share/swiftly/toolchains/*/usr/bin/clang)
cc=${CLANG_BIN:-${compilers[-1]}}
if [[ ! -x "$cc" ]]; then cc=$(command -v clang || echo clang); fi
ld=${LD64_LLD:-$darwin/toolset/bin/ld64.lld}
"$cc" -target arm64-apple-ios16.0 -isysroot "$sdk" -fobjc-arc -O2 \
    -c mobile/tests/grid/main.m -o "$work/main.o"
"$ld" -arch arm64 -platform_version ios 16.0.0 26.5 -syslibroot "$sdk" \
    -F"$sdk/System/Library/Frameworks" -L"$sdk/usr/lib" "$work/main.o" \
    -framework UIKit -framework Foundation -lobjc -lSystem -o "$work/Grid"

python3 - "$work" "$output" <<'PYTHON'
from pathlib import Path
import json
import plistlib
import shutil
import subprocess
import sys
import zipfile

work = Path(sys.argv[1])
ipa = work / "grid.ipa"
with zipfile.ZipFile(ipa, "w") as package:
    package.write(work / "Grid", "Payload/Grid.app/Grid")
    package.writestr("Payload/Grid.app/Info.plist", plistlib.dumps({
        "CFBundleExecutable": "Grid",
        "CFBundleName": "Grid",
        "CFBundleIdentifier": "org.example.grid",
    }))
if sys.argv[2]:
    shutil.copyfile(ipa, sys.argv[2])

output = subprocess.check_output(["go", "run", "./cmd/wasmany-cli", "-app", ipa, "-ui"], timeout=90)
status, grid = json.loads(output[output.index(b"{"):])["root"]["children"]
assert status["text"] == "Created 8, sized 10000", status
assert grid["tableHeight"] == 421679, grid["tableHeight"]
assert len(grid["children"]) == 8

for i, frame in enumerate([
    (10, 23.5, 68, 29.5),
    (88, 8, 118, 60.5),
    (10, 80.5, 149.5, 42),
    (10, 150, 68, 29.5),
    (88, 134.5, 118, 60.5),
    (10, 207, 149.5, 42),
    (10, 276.5, 68, 29.5),
    (88, 261, 118, 60.5),
]):
    tile = grid["children"][i]
    assert tuple(tile[k] for k in ("x", "y", "w", "h")) == frame, tile
    caption = tile["children"][0]["children"][0]
    assert (caption["w"], caption["h"]) == frame[2:], caption
    assert caption["text"] == f"Item 0 / {i}", caption

print("iOS SDK grid passed (10,000 sizes, eight cells)")
PYTHON
