"""Package a Stage ABC page and an AArch64 N-API software-window demo."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["ENCODER"]["Panda"], ENCODER["LifeCode"]


def make_abc():
    panda = Panda()

    def method(name, body, argc=0):
        c = Code(panda)
        body(c)
        c.emit(0x65)
        return name, argc, c.code

    def init(c):
        c.global_("XComponentController")
        c.save(0)
        c.emit(8, 0, 1, 0)
        c.write("controller")
        c.emit(2)
        c.write("visible")
        c.integer(0)
        c.write("loaded")
        c.write("destroyed")

    def counter(c, field, prefix):
        c.read(field)
        c.save(4)
        c.string(prefix)
        c.save(3)
        c.load(4)
        c.emit(0x0a, 0, 3)
        c.save(1)
        c.call("Text", "create", 1)

    def render(c):
        c.call("Column", "create")
        c.label("Text", "Native window")
        counter(c, "loaded", "Loaded: ")
        counter(c, "destroyed", "Destroyed: ")
        c.read("visible")
        off = c.jump(0x50)
        c.emit(4)
        c.save(1)
        c.string("surface")
        c.write("type", 1)
        c.string("canvas")
        c.write("id", 1)
        c.read("controller")
        c.write("controller", 1)
        c.call("XComponent", "create", 1)
        c.fn("opened")
        c.save(1)
        c.call("XComponent", "onLoad", 1)
        c.fn("removed")
        c.save(1)
        c.call("XComponent", "onDestroy", 1)
        c.call("XComponent", "pop")
        c.button("Dirty update", "update")
        c.button("Test queue", "checkQueue")
        c.button("Destroy producer", "destroy")
        c.close(off)
        c.button("Toggle surface", "toggle")
        c.call("Column", "pop")

    def opened(c):
        c.read("controller")
        c.save(6)
        c.call(6, "getXComponentSurfaceId")
        c.save(1)
        c.integer(0xff6b341a)
        c.save(2)
        c.imp(0, 7)
        c.call(7, "open", 1, 2)
        c.write("loaded")

    def removed(c):
        c.read("destroyed")
        c.emit(0x21, 0)
        c.write("destroyed")

    def native_call(api, result):
        def call(c):
            c.imp(0, 7)
            c.call(7, api)
            c.write(result)
        return call

    def toggle(c):
        c.read("visible")
        c.emit(0x24)
        c.write("visible")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render),
        method("opened", opened), method("removed", removed),
        method("update", native_call("update", "updated")),
        method("checkQueue", native_call("probe", "queuePassed")),
        method("destroy", native_call("destroy", "producerDestroyed")),
        method("toggle", toggle),
    ], imports=[("@app:org.example.nativewindow/entry/surface_demo", "surface", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativewindow", "label": "Native Window"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libsurface_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
