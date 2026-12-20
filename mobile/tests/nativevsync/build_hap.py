"""Package an ABC XComponent page driven by an ARM64 NativeVSync module."""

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

    def render(c):
        c.call("Column", "create")
        c.label("Text", "Native VSync")
        c.imp(0, 7)
        c.call(7, "stats")
        c.save(6)
        for field, title in (("count", "Frames"), ("trace", "Trace"), ("status", "Status"),
                             ("timestamp", "Timestamp"), ("period", "Period")):
            c.string(title + ": ")
            c.save(3)
            c.read(field, 6)
            c.emit(0x0a, 0, 3)
            c.save(1)
            c.call("Text", "create", 1)
        c.read("visible")
        off = c.jump(0x50)
        c.emit(4)
        c.save(1)
        c.string("surface")
        c.write("type", 1)
        c.read("controller")
        c.write("controller", 1)
        c.call("XComponent", "create", 1)
        c.fn("opened")
        c.save(1)
        c.call("XComponent", "onLoad", 1)
        c.fn("closed")
        c.save(1)
        c.call("XComponent", "onDestroy", 1)
        c.button("Request twice", "single")
        c.button("Request multiple", "multi")
        c.button("Animate", "animate")
        c.button("Fill and cancel queue", "exhaust")
        c.button("Count only", "countOnly")
        c.close(off)
        c.button("Toggle surface", "toggle")
        c.call("Column", "pop")

    def opened(c):
        c.read("controller")
        c.save(6)
        c.call(6, "getXComponentSurfaceId")
        c.save(1)
        c.imp(0, 7)
        c.call(7, "open", 1)

    def native_call(api):
        def call(c):
            c.imp(0, 7)
            c.call(7, api)
        return call

    def animate(c):
        c.imp(0, 7)
        c.integer(30)
        c.save(1)
        c.call(7, "animate", 1)

    def toggle(c):
        c.read("visible")
        c.emit(0x24)
        c.write("visible")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render),
        method("opened", opened), method("closed", native_call("destroy")),
        method("single", native_call("single")), method("multi", native_call("multi")),
        method("exhaust", native_call("exhaust")), method("countOnly", native_call("countOnly")),
        method("animate", animate), method("toggle", toggle),
    ], imports=[("@app:org.example.nativevsync/entry/vsync_demo", "vsync", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativevsync", "label": "Native VSync"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libvsync_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
