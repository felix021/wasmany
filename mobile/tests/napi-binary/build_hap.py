"""Package an ARM64 N-API module and an ArkUI page using the returned JS values."""
import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile

encoder = runpy.run_path(str(Path(__file__).resolve().parents[1] / "tasks" / "harmony" / "build_hap.py"))
panda = encoder["Panda"]()
code = encoder["Code"](panda)


def show(prefix, register):
    code.string(prefix)
    code.save(5)
    code.load(register)
    code.emit(0x0a, 0, 5)
    code.save(1)
    code.call("Text", "create", 1)


code.call("Column", "create")
code.imp(0, 7)
code.call(7, "make")
code.save(6)
code.read("view", 6)
code.save(2)
code.read("big", 6)
code.save(3)
code.integer(513)
code.write("0", 2)
code.call(7, "update", 2, 3)
code.save(4)
show("Native binary: ", 4)
code.read("1", 2)
code.save(4)
show("Shared typed array: ", 4)
show("BigInt: ", 3)
code.call("Column", "pop")
code.emit(0x65)
panda.add_page("Index", [("initialRender", 0, code.code)],
               imports=[("@app:org.example.napibinary/entry/bin_demo", "sdk", "default")])

library, output = map(Path, sys.argv[1:])
config = {
    "app": {"bundleName": "org.example.napibinary", "label": "N-API Binary", "targetAPIVersion": 22},
    "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
}
with ZipFile(output, "w", ZIP_STORED) as hap:
    hap.writestr("module.json", json.dumps(config))
    hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
    hap.writestr("ets/modules.abc", panda.finish())
    hap.write(library, "libs/arm64-v8a/libbin_demo.so")
