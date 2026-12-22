#!/usr/bin/env bash
# Compile an actual iOS guest and check its exported frame through the CLI.
set -euo pipefail
cd "$(dirname "$0")/../.."
guest=${IOS_GUEST:-anchors}
case "$guest" in anchors|table|variable|automatic|collection|timers|preferences|heap) ;; *) exit 2 ;; esac
work=$(mktemp -d "${TMPDIR:-/tmp}/wasmany-anchors.XXXXXX")
trap 'rm -rf "$work"' EXIT
darwin=${DARWIN_SDK:-$HOME/.swiftpm/swift-sdks/darwin.artifactbundle}
sdk=${IOS_SDK:-$darwin/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk}
compilers=("$HOME"/.local/share/swiftly/toolchains/*/usr/bin/clang)
cc=${CLANG_BIN:-${compilers[-1]}}
if [[ ! -x "$cc" ]]; then cc=$(command -v clang || echo clang); fi
ld=${LD64_LLD:-$darwin/toolset/bin/ld64.lld}
source="$guest"
flags=()
if [[ "$guest" == heap ]]; then source=memory/heap; fi
if [[ "$guest" == variable ]]; then
    source=table
    flags+=(-DVARIABLE_HEIGHT)
elif [[ "$guest" == automatic ]]; then
    source=table
    flags+=(-DSELF_SIZING)
fi
"$cc" "${flags[@]}" -target arm64-apple-ios16.0 -isysroot "$sdk" -fobjc-arc -O2 -c "mobile/tests/$source.m" -o "$work/main.o"
"$ld" -arch arm64 -platform_version ios 16.0.0 26.5 -syslibroot "$sdk" \
  -F"$sdk/System/Library/Frameworks" -L"$sdk/usr/lib" "$work/main.o" \
  -framework UIKit -framework Foundation -lobjc -lSystem -o "$work/Anchors"
python3 - "$work" "$guest" "$@" <<'PY'
from pathlib import Path
import json, plistlib, subprocess, sys, zipfile

work = Path(sys.argv[1])
guest = sys.argv[2]
ipa = work / f'{guest}.ipa'
with zipfile.ZipFile(ipa, 'w') as z:
    z.write(work / 'Anchors', 'Payload/Anchors.app/Anchors')
    z.writestr('Payload/Anchors.app/Info.plist', plistlib.dumps(dict(
        CFBundleExecutable='Anchors', CFBundleName='Anchors',
        CFBundleIdentifier=f'org.example.{guest}')))
if len(sys.argv) > 3:
    import shutil
    shutil.copyfile(ipa, sys.argv[3])
cmd = ['go', 'run', './cmd/wasmany-cli', '-app', ipa, '-ui']
if guest == 'timers':
    start = subprocess.check_output(cmd + ['-wait', '0'], timeout=90)
    labels = json.loads(start[start.index(b'{'):])['root']['children']
    assert [label['text'] for label in labels] == ['Timer waiting', 'Queue waiting'], labels
    cmd += ['-wait', '1000']
out = subprocess.check_output(cmd, timeout=90)
nodes = json.loads(out[out.index(b'{'):])['root']['children']
if guest == 'heap':
    assert nodes[0]['text'] == '140 MiB verified', nodes
elif guest == 'preferences':
    assert nodes[0]['text'] == 'Launch 1', nodes
elif guest == 'timers':
    assert [label['text'] for label in nodes] == ['Timer fired', 'Queue fired'], nodes
elif guest == 'collection':
    status, grid = nodes
    assert status['text'] == 'Created 18', status
    assert grid['tableHeight'] == 200064, grid['tableHeight']
    assert len(grid['children']) == 18
    for i, tile in enumerate(grid['children']):
        assert [tile[k] for k in ('x','y','w','h')] == [15 + i%3*125, 8 + i//3*60, 110, 48], tile
        label = tile['children'][0]['children'][0]
        assert label['text'] == f'Item 0 / {i}' and label['w'] == 110 and label['h'] == 48, label
elif guest == 'automatic':
    status, table = nodes
    assert status['text'] == 'Requested 7', status
    assert table['tableHeight'] == 500022, table['tableHeight']
    assert len(table['children']) == 7
    for i, row in enumerate(table['children']):
        assert row['y'] == i//2 * 112 + i%2 * 36, row
        assert row['h'] == (76 if i%2 else 36), row
        label = row['children'][0]['children'][0]
        assert [label[k] for k in ('x','y','w','h')] == [12,8,366,row['h']-16], label
elif guest == 'variable':
    status, table = nodes
    assert status['text'] == 'Requested 8', status
    assert table['tableHeight'] == 440032, table['tableHeight']
    assert len(table['children']) == 8
    for i, row in enumerate(table['children']):
        assert row.get('y', 0) == i//2 * 96 + i%2 * 32, row
        assert row['h'] == (64 if i%2 else 32), row
        assert row['children'][0]['children'][0]['h'] == row['h'], row
elif guest == 'table':
    status, table = nodes
    assert status['text'] == 'Requested 7', status
    assert table['tableHeight'] == 480000, table
    assert len(table['children']) == 7
    for i, row in enumerate(table['children']):
        assert row.get('y', 0) == i * 48 and row['h'] == 48
        assert row['children'][0]['children'][0]['text'] == f'Section 0 row {i}', row
else:
    node = nodes[0]
    assert node['text'] == 'Anchor test', node
    assert [node[k] for k in ('x','y','w','h')] == [100,67,190,44], node
PY
