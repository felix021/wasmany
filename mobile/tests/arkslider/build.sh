#!/bin/bash
set -eu
out=${1:?pass an output directory}
sdk=${OHOS_ETS_SDK:?set OHOS_ETS_SDK to the OpenHarmony ets SDK directory}
src=$(dirname "$0")
mkdir -p "$out"
"$sdk/build-tools/ets-loader/bin/ark/build/bin/es2abc" --module --merge-abc \
  --record-name 'entry/src/main/ets/pages/Index' --output "$out/modules.abc" "$src/Index.js"
python3 - "$out" <<'PY'
import json
from pathlib import Path
import sys
from zipfile import ZIP_STORED, ZipFile

out = Path(sys.argv[1])
config = {
    "app": {"bundleName": "org.example.arkslider", "label": "ArkUI Slider"},
    "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
}
with ZipFile(out / "arkslider.hap", "w", ZIP_STORED) as hap:
    hap.writestr("module.json", json.dumps(config))
    hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
    hap.write(out / "modules.abc", "ets/modules.abc")
PY
