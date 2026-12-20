"""Pack an ArkTS ABC page that passes PixelMap objects between two SDK modules."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["ENCODER"]["Panda"], ENCODER["LifeCode"]
BUNDLE = "org.example.nativepixelbridge"


def make_abc():
    panda = Panda()

    def method(name, body):
        c = Code(panda)
        body(c)
        c.emit(0x65)
        return name, 0, c.code

    def init(c):
        c.imp(0, 7)
        c.call(7, "create")
        c.write("pixel")
        c.save(1)
        c.imp(1, 6)
        c.call(6, "roundTrip", 1)
        c.write("copy")
        c.save(1)
        c.call(7, "checkShared", 1)
        c.write("shared")
        c.read("copy")
        c.save(6)
        c.call(6, "getImageInfoSync")
        c.issue("size", 0x42, 0)
        c.issue("width", 0x42, 0)
        c.write("width")

        c.global_("ArrayBuffer")
        c.save(2)
        c.integer(48)
        c.save(3)
        c.emit(8, 0, 2, 2)
        c.save(3)
        c.call(6, "readPixelsToBufferSync", 3)
        c.global_("Uint8Array")
        c.save(2)
        c.emit(8, 0, 2, 2)
        c.emit(0x3a, 0, 44, 0)
        c.write("arkPixel")

        c.integer(0)
        c.write("disposed")

    def render(c):
        c.call("Column", "create")
        for name, label in [
            ("width", "Width"), ("shared", "Shared pixel"), ("arkPixel", "ArkTS pixel"), ("disposed", "Released"),
        ]:
            c.string(label + ": ")
            c.save(1)
            c.read(name)
            c.emit(0x0a, 0, 1)
            c.save(1)
            c.call("Text", "create", 1)
        c.button("Release PixelMaps", "dispose")
        c.call("Column", "pop")

    def dispose(c):
        c.read("disposed")
        done = c.jump(0x51)
        for name in ["pixel", "copy"]:
            c.read(name)
            c.save(6)
            c.call(6, "release")
        c.read("pixel")
        c.save(1)
        c.imp(1, 7)
        c.call(7, "dispose", 1)
        c.write("disposed")
        c.close(done)

    imports = [(f"@app:{BUNDLE}/entry/pixel_{name}", name, "default") for name in ("producer", "consumer")]
    panda.add_page("Index", [method("func_main_0", init), method("initialRender", render), method("dispose", dispose)],
                   imports=imports)
    return panda.finish()


def main(folder):
    config = {"app": {"bundleName": BUNDLE, "label": "Native PixelMap Bridge"},
              "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"}}
    with ZipFile(folder / "native-pixel-bridge.hap", "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        for name in ["producer", "consumer"]:
            path = f"libpixel_{name}.so"
            hap.write(folder / path, "libs/arm64-v8a/" + path)


if __name__ == "__main__":
    main(Path(sys.argv[1]))
