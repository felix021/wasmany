"""Pack a page that runs the ARM64 SDK pthread and libuv probe."""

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
        code = Code(panda)
        body(code)
        code.emit(0x65)
        return name, 0, code.code

    def native(c, name):
        c.imp(0, 6)
        c.call(6, name)

    def init(c):
        c.integer(0)
        c.write("joined")

    def joined(c):
        native(c, "joined")
        c.write("joined")

    def render(c):
        native(c, "status")
        c.write("async")
        c.call("Column", "create")
        for label, field in [("Joined: ", "joined"), ("Async: ", "async")]:
            c.string(label)
            c.save(1)
            c.read(field)
            c.emit(0x0a, 0, 1)
            c.save(1)
            c.call("Text", "create", 1)
        c.button("Run joined threads", "joined")
        c.button("Start detached thread", "start")
        c.button("Park thread", "park")
        c.button("Wake thread", "wake")
        c.call("Column", "pop")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render),
        method("joined", joined), method("start", lambda c: native(c, "start")),
        method("park", lambda c: native(c, "park")), method("wake", lambda c: native(c, "wake")),
    ], imports=[("@app:org.example.nativepthread/entry/pthread_demo", "threads", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativepthread", "label": "Native Pthread"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/libpthread_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
