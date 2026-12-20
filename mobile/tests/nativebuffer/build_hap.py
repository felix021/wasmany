"""Package an ABC XComponent and a native buffer ownership regression."""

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

    def init(c):
        c.global_("XComponentController")
        c.save(0)
        c.emit(8, 0, 1, 0)
        c.write("controller")
        c.emit(2)
        c.write("visible")
        c.integer(0)
        c.write("sequence")
        c.write("requested")

    def state_label(c, field, prefix):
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
        c.label("Text", "Native buffer")
        state_label(c, "sequence", "Attached sequence: ")
        state_label(c, "requested", "Requested sequence: ")
        c.read("visible")
        off = c.jump(0x50)
        c.emit(4)
        c.save(1)
        c.string("surface")
        c.write("type", 1)
        c.read("controller")
        c.write("controller", 1)
        c.call("XComponent", "create", 1)
        c.fn("open")
        c.save(1)
        c.call("XComponent", "onLoad", 1)
        c.fn("close")
        c.save(1)
        c.call("XComponent", "onDestroy", 1)
        c.call("XComponent", "pop")
        c.button("Present requested buffer", "request")
        c.button("Check allocation limit", "budget")
        c.close(off)
        c.button("Toggle surface", "toggle")
        c.call("Column", "pop")

    def open_surface(c):
        c.read("controller")
        c.save(6)
        c.call(6, "getXComponentSurfaceId")
        c.save(1)
        c.imp(0, 7)
        c.call(7, "open", 1)
        c.write("sequence")

    def native_action(api, result=None):
        def action(c):
            c.imp(0, 7)
            c.call(7, api)
            if result:
                c.write(result)
        return action

    def toggle(c):
        c.read("visible")
        c.emit(0x24)
        c.write("visible")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render),
        method("open", open_surface), method("close", native_action("close")),
        method("request", native_action("request", "requested")), method("budget", native_action("budget", "budget")),
        method("toggle", toggle),
    ], imports=[("@app:org.example.nativebuffer/entry/buffer_demo", "buffer", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativebuffer", "label": "Native Buffer"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libbuffer_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
