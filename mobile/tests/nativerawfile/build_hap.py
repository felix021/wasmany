"""Package an ABC page and an SDK ARM64 resource module."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_DEFLATED, ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["ENCODER"]["Panda"], ENCODER["LifeCode"]


def make_abc():
    panda = Panda()

    def method(name, body):
        c = Code(panda)
        body(c)
        c.emit(0x65)
        return name, 0, c.code

    def probe(c):
        c.global_("getContext")
        c.emit(0x2a, 0, 10)
        c.issue("resourceManager", 0x42, 0)
        c.save(1)
        c.emit(4)
        c.save(2)
        c.imp(0, 6)
        c.call(6, "probe", 1, 2)
        c.write("marker")

    def render(c):
        c.call("Column", "create")
        c.string("Rawfile marker: ")
        c.save(1)
        c.read("marker")
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)
        c.button("Read rawfiles", "probe")
        c.call("Column", "pop")

    panda.add_page("Index", [
        method("func_main_0", probe), method("initialRender", render), method("probe", probe),
    ], imports=[("@app:org.example.nativerawfile/entry/rawfile_demo", "rawfile", "default")])
    return panda.finish()


def main(library, output, marker):
    config = {
        "app": {"bundleName": "org.example.nativerawfile", "label": "Native Rawfile"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/librawfile_demo.so")
        hap.writestr("resources/rawfile/payload.bin", b"test")
        hap.writestr("resources/rawfile/zero.txt", b"")
        hap.writestr("resources/rawfile/data/blob.bin", b"\x00\xff\x01\x2a\x00", ZIP_DEFLATED)
        hap.writestr("resources/rawfile/data/large.bin", bytes(9 << 20) + bytes([17, marker]), ZIP_DEFLATED)
        hap.writestr("resources/rawfile/data/empty/", b"")
        hap.writestr("resources/rawfile/data/../malformed.bin", b"should be hidden")
        hap.writestr("resources/rawfile-beta/secret.bin", b"should be hidden")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]), int(sys.argv[3]) if len(sys.argv) > 3 else 42)
