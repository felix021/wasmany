"""Package a guest page that drives real SDK libuv calls."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["ENCODER"]["Panda"], ENCODER["LifeCode"]


def make_abc():
    panda = Panda()

    def method(name, body):
        c = Code(panda)
        body(c)
        c.emit(0x65)
        return name, 0, c.code

    def native(c, name):
        c.imp(0, 6)
        c.call(6, name)

    def init(c):
        native(c, "probe")
        c.write("manual")

    def render(c):
        native(c, "status")
        c.write("events")
        c.call("Column", "create")
        for label, field in [("Manual loop: ", "manual"), ("Environment loop: ", "events")]:
            c.string(label)
            c.save(1)
            c.read(field)
            c.emit(0x0a, 0, 1)
            c.save(1)
            c.call("Text", "create", 1)
        c.button("Send async", "arm")
        c.call("Column", "pop")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render), method("arm", lambda c: native(c, "arm")),
    ], imports=[("@app:org.example.nativeuv/entry/uv_demo", "uv", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativeuv", "label": "Native UV"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libuv_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
