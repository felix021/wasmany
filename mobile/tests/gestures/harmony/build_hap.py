"""Assemble an ArkTS Stage HAP with tap, long-press and pan interactions."""

import json
from pathlib import Path
import runpy
import struct
import sys
from zipfile import ZIP_STORED, ZipFile

ROOT = Path(__file__).resolve().parents[2]
ASSEMBLER = runpy.run_path(str(ROOT / "tasks" / "harmony" / "build_hap.py"))
Panda, Code = (ASSEMBLER[key] for key in ("Panda", "Code"))

COUNTERS = {
    "taps": "Taps: ", "holds": "Holds: ", "repeats": "Repeats: ", "holdEnds": "Hold ends: ",
    "holdCancels": "Hold cancels: ", "panStarts": "Pan starts: ", "panUpdates": "Pan updates: ",
    "panEnds": "Pan ends: ", "panCancels": "Pan cancels: ", "lastX": "Pan X: ",
    "tapFingers": "Tap fingers: ", "tapX": "Tap X: ", "tapMouse": "Mouse tap: ",
}


def make_abc():
    panda = Panda()

    def init(c):
        c.integer(0)
        for name in COUNTERS:
            c.write(name)
        c.emit(2)
        c.write("extra")

    def method(name, build, argc=0):
        c = Code(panda)
        build(c)
        c.emit(0x65)
        return name, argc, c.code

    def label(c, name):
        c.string(COUNTERS[name])
        c.save(1)
        c.read(name)
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)

    def bind(c, comp, callback, handler):
        c.fn(handler)
        c.save(1)
        c.call(comp, callback, 1)

    def tap(c, text, count, handler):
        c.label("Text", text)
        c.call("Gesture", "create")
        c.emit(4)
        c.save(2)
        c.integer(count)
        c.write("count", 2)
        c.integer(20)
        c.write("distanceThreshold", 2)
        c.call("TapGesture", "create", 2)
        bind(c, "TapGesture", "onAction", handler)
        c.call("TapGesture", "pop")
        c.call("Gesture", "pop")
        c.call("Text", "pop")

    def long_press(c):
        c.label("Text", "Hold here")
        c.call("Gesture", "create")
        c.emit(4)
        c.save(2)
        c.integer(180)
        c.write("duration", 2)
        c.emit(2)
        c.write("repeat", 2)
        c.call("LongPressGesture", "create", 2)
        for callback, handler in [("onAction", "held"), ("onActionEnd", "holdEnd"), ("onActionCancel", "holdCancel")]:
            bind(c, "LongPressGesture", callback, handler)
        c.call("LongPressGesture", "pop")
        c.call("Gesture", "pop")
        c.call("Text", "pop")

    def pan(c):
        c.label("Text", "Pan here")
        c.call("Gesture", "create")
        c.global_("PanGestureOptions")
        c.save(3)
        c.emit(8, 0, 1, 3)
        c.save(3)
        c.global_("PanDirection")
        c.issue("Horizontal", 0x42, 0)
        c.save(1)
        c.call(3, "setDirection", 1)
        c.integer(10)
        c.save(1)
        c.call(3, "setDistance", 1)
        c.call("PanGesture", "create", 3)
        for phase in ["Start", "Update", "End", "Cancel"]:
            bind(c, "PanGesture", "onAction" + phase, "pan" + phase)
        c.call("PanGesture", "pop")
        c.call("Gesture", "pop")
        c.call("Text", "pop")

    def render(c):
        c.call("Column", "create")
        tap(c, "Double tap here", 2, "tapped")
        long_press(c)
        pan(c)
        c.button("Toggle extra", "toggle")
        c.read("extra")
        branch = len(c.code)
        c.emit(0x50, 0, 0)
        tap(c, "Extra tap", 1, "tapped")
        struct.pack_into("<h", c.code, branch + 1, len(c.code) - branch)
        for name in COUNTERS:
            label(c, name)
        c.call("Column", "pop")

    def increment(c, prop):
        c.read(prop)
        c.emit(0x21, 0)
        c.write(prop)

    def tapped(c):
        increment(c, "taps")
        c.read("fingerList", 11)
        c.issue("length", 0x42, 0)
        c.write("tapFingers")
        c.read("localX", 11)
        c.write("tapX")
        c.read("source", 11)
        c.save(1)
        c.global_("SourceType")
        c.issue("Mouse", 0x42, 0)
        c.emit(0x28, 0, 1)
        c.write("tapMouse")

    def held(c):
        c.read("repeat", 11)
        skip = len(c.code)
        c.emit(0x4f, 0)
        increment(c, "repeats")
        c.emit(0x65)
        c.code[skip + 1] = len(c.code) - skip
        increment(c, "holds")

    def moved(c):
        increment(c, "panUpdates")
        c.read("offsetX", 11)
        c.write("lastX")

    def pan_cancel(c):
        increment(c, "panCancels")
        c.read("offsetX", 11)
        c.write("lastX")

    def toggle(c):
        c.read("extra")
        c.emit(0x24)
        c.write("extra")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render), method("toggle", toggle),
        method("tapped", tapped, 1), method("held", held, 1),
        method("holdEnd", lambda c: increment(c, "holdEnds"), 1), method("holdCancel", lambda c: increment(c, "holdCancels")),
        method("panStart", lambda c: increment(c, "panStarts"), 1), method("panUpdate", moved, 1),
        method("panEnd", lambda c: increment(c, "panEnds"), 1), method("panCancel", pan_cancel, 1),
    ])
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.arkgestures", "label": "Ark Gestures", "targetAPIVersion": 18},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
