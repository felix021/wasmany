"""Package an ArkUI page calling a Harmony ARM64 module probe."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


def build(name, title, library, output):
    encoder = runpy.run_path(str(Path(__file__).resolve().parent / "tasks" / "harmony" / "build_hap.py"))
    panda = encoder["Panda"]()
    code = encoder["Code"](panda)
    code.call("Column", "create")
    code.string(title + ": ")
    code.save(3)
    code.imp(0, 7)
    code.call(7, "probe")
    code.emit(0x0a, 0, 3)
    code.save(1)
    code.call("Text", "create", 1)
    code.call("Column", "pop")
    code.emit(0x65)
    panda.add_page("Index", [("initialRender", 0, code.code)],
                   imports=[(f"@app:org.example.native{name}/entry/{name}_demo", "sdk", "default")])

    config = {
        "app": {"bundleName": f"org.example.native{name}", "label": title, "targetAPIVersion": 22},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", panda.finish())
        hap.write(library, f"libs/arm64-v8a/lib{name}_demo.so")


if __name__ == "__main__":
    build(*sys.argv[1:])
