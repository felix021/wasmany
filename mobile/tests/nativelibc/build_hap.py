"""Package an ABC page using the OpenHarmony ARM64 libc imports."""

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

    def render(c):
        c.call("Column", "create")
        c.imp(0, 7)
        c.call(7, "verify")
        c.save(1)
        c.call("Text", "create", 1)
        c.button("Free constructor storage", "release")
        c.button("Check capacity error", "violate")
        c.call("Column", "pop")

    def call_api(api):
        def action(c):
            c.imp(0, 7)
            c.call(7, api)
        return action

    panda.add_page("Index", [method("initialRender", render), method("release", call_api("release")),
                            method("violate", call_api("violate"))],
                   imports=[("@app:org.example.nativelibc/entry/libc_demo", "libc", "default")])
    return panda.finish()


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativelibc", "label": "Native Libc"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.write(library, "libs/arm64-v8a/liblibc_demo.so")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
