"""Package an ABC page calling deviceinfo.h through an ARM64 N-API library."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "tasks" / "harmony" / "build_hap.py"))
Panda, Code = ENCODER["Panda"], ENCODER["Code"]


def make_abc():
    panda = Panda()
    c = Code(panda)
    c.call("Column", "create")
    c.label("Text", "Virtual device profile")
    c.imp(0, 7)
    c.call(7, "profile")
    c.save(6)
    for field, prefix in (("api", "API: "), ("type", "Type: "), ("abi", "ABI: "), ("os", "OS: "),
                          ("brand", "Brand: "), ("market", "Market: ")):
        c.string(prefix)
        c.save(3)
        c.read(field, 6)
        c.emit(0x0a, 0, 3)
        c.save(1)
        c.call("Text", "create", 1)
    c.call("Column", "pop")
    c.emit(0x65)
    panda.add_page("Index", [("initialRender", 0, c.code)],
                   imports=[("@app:org.example.deviceinfo/entry/deviceinfo_demo", "sdk", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.deviceinfo", "label": "Virtual Device", "targetAPIVersion": 22},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libdeviceinfo_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
