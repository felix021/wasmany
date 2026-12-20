"""Assemble an ABC page that renders an SDK EGL surface attached to XComponent."""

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
        c.emit(2)
        c.write("visible")
        c.integer(96)
        c.write("width")
        c.integer(0)
        c.write("count")
        c.write("measured")

    def render(c):
        c.call("Column", "create")
        c.label("Text", "Native EGL")
        for label, field in [("EGL loaded: ", "count"), ("EGL state: ", "measured")]:
            c.string(label)
            c.save(1)
            c.read(field)
            c.emit(0x0a, 0, 1)
            c.save(1)
            c.call("Text", "create", 1)
        c.read("visible")
        off = c.jump(0x50)
        c.emit(4)
        c.save(1)
        for key, value in [("id", "canvas"), ("type", "surface"), ("libraryname", "egl_demo")]:
            c.string(value)
            c.write(key, 1)
        c.call("XComponent", "create", 1)
        c.fn("load")
        c.save(1)
        c.call("XComponent", "onLoad", 1)
        c.read("width")
        c.save(1)
        c.call("XComponent", "width", 1)
        c.integer(64)
        c.save(1)
        c.call("XComponent", "height", 1)
        c.call("XComponent", "pop")
        c.button("Resize surface", "resize")
        c.button("Redraw", "redraw")
        c.close(off)
        c.button("Toggle surface", "toggle")
        c.button("Read EGL state", "read")
        c.call("Column", "pop")

    def load(c):
        c.load(11)
        c.save(6)
        c.call(6, "state")
        c.write("count")

    def read(c):
        c.imp(0, 6)
        c.call(6, "state")
        c.write("measured")

    def redraw(c):
        c.imp(0, 6)
        c.call(6, "redraw")
        c.write("measured")

    def resize(c):
        c.integer(120)
        c.write("width")

    def toggle(c):
        c.read("visible")
        c.emit(0x24)
        c.write("visible")
        c.integer(96)
        c.write("width")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render), method("load", load, 1),
        method("read", read), method("resize", resize), method("toggle", toggle), method("redraw", redraw),
    ], imports=[("@app:org.example.nativeegl/entry/egl_demo", "module", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativeegl", "label": "Native EGL"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libegl_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
