"""Assemble a Stage HAP that loads its first page using Window promises."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["LifecyclePanda"], ENCODER["LifeCode"]


def make_abc():
    panda = Panda()

    def method(name, body, argc=0):
        c = Code(panda)
        body(c)
        c.emit(0x65)
        return name, argc, c.code

    def store(c, key, register):
        c.string(key)
        c.save(1)
        c.call("AppStorage", "setOrCreate", 1, register)

    def append(c, text):
        c.string("stageOrder")
        c.save(1)
        c.call("AppStorage", "get", 1)
        c.save(5)
        c.string(text)
        c.emit(0x0a, 0, 5)
        c.save(5)
        store(c, "stageOrder", 5)

    def emit_stage(c):
        c.call(11, "getMainWindowSync")
        c.write("window")
        c.call(11, "getMainWindow")
        c.save(7)
        c.fn("windowReady")
        c.save(1)
        c.call(7, "then", 1)
        c.string("pages/Absent")
        c.save(1)
        c.fn("badPage")
        c.save(2)
        c.call(11, "loadContent", 1, 2)
        c.string("pages/Other")
        c.save(1)
        c.fn("accepted")
        c.save(2)
        c.call(11, "loadContent", 1, 2)
        c.string("start")
        c.save(5)
        store(c, "stageOrder", 5)

    def window_ready(c):
        c.read("window")
        c.save(5)
        c.load(11)
        c.emit(0x28, 0, 5)
        c.save(5)
        store(c, "sameWindow", 5)
        c.call(11, "isWindowShowing")
        c.save(5)
        store(c, "windowShowing", 5)
        append(c, "-window")
        c.string("Home")
        c.save(1)
        c.call(11, "loadContentByName", 1)
        c.save(7)
        c.fn("loaded")
        c.save(1)
        c.call(7, "then", 1)

    def error_code(c, key, marker):
        c.read("code", 11)
        c.save(5)
        store(c, key, 5)
        append(c, marker)

    ability_view = panda.view("EntryAbility", {"onWindowStageCreate": "onWindowStageCreate"})

    def stage_main(c):
        c.view("UIAbility", ability_view)
        c.emit(0x7c, 0)

    def home(c):
        c.label("Text", "Window-loaded home")
        for name, prefix in (("stageOrder", "Order: "), ("sameWindow", "Same window: "), ("windowShowing", "Showing: "),
                             ("badPage", "Invalid code: "), ("accepted", "Success code: ")):
            c.string(name)
            c.save(1)
            c.call("AppStorage", "get", 1)
            c.save(5)
            c.string(prefix)
            c.save(4)
            c.load(5)
            c.emit(0x0a, 0, 4)
            c.save(1)
            c.call("Text", "create", 1)

    panda.record("pages/Other", [method("initialRender", lambda c: c.label("Text", "Provisional page"))])
    panda.record("pages/Home", [method("initialRender", home)])
    panda.record("ets/entryability/EntryAbility", [
        method("func_main_0", stage_main), method("EntryAbility", lambda c: c.emit(0x32, 0, 0, 0)),
        method("onWindowStageCreate", emit_stage, 1), method("windowReady", window_ready, 1),
        method("badPage", lambda c: error_code(c, "badPage", "-invalid"), 1),
        method("accepted", lambda c: error_code(c, "accepted", "-accepted"), 1),
        method("loaded", lambda c: append(c, "-loaded")),
    ], export="EntryAbility")
    return panda.finish()


def main(output):
    manifest = {
        "app": {"bundleName": "org.example.arkentry", "label": "Ark Window Entry"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages", "mainElement": "EntryAbility",
                   "abilities": [{"name": "EntryAbility", "srcEntry": "./ets/entryability/EntryAbility.ets"}]},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(manifest))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Other", "pages/Home"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
