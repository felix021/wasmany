"""Assemble a Stage HAP exercising the ArkData preferences module."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ROOT = Path(__file__).resolve().parents[2]
ENCODER = runpy.run_path(str(ROOT / "tasks" / "harmony" / "build_hap.py"))
Panda, Code = (ENCODER[name] for name in ("Panda", "Code"))


def make_abc():
    panda = Panda()

    def context(c):
        c.global_("getContext")
        c.emit(0x2a, 0, 10)
        c.save(1)

    def init(c):
        # Named kit import with Options and the compiler's await/resume opcodes.
        c.emit(0xae)
        c.save(7)
        context(c)
        c.imp(0, 6)
        c.emit(4)
        c.save(2)
        c.string("profile")
        c.write("name", 2)
        c.call(6, "getPreferences", 1, 2)
        c.emit(0xc4, 7, 0xc3, 7)
        c.load(7)
        c.emit(0xbf)
        c.write("profile")
        context(c)
        c.imp(1, 6)
        c.emit(4)
        c.save(2)
        c.string("profile")
        c.write("name", 2)
        c.call(6, "getPreferencesSync", 1, 2)
        c.write("profileReader")
        # Legacy default import and callback overload share the same module.
        context(c)
        c.imp(1, 6)
        c.string("secondary")
        c.save(2)
        c.fn("otherReady")
        c.save(3)
        c.call(6, "getPreferences", 1, 2, 3)
        c.emit(0, 0xcd, 7, 0x64)

    def other_ready(c):
        c.load(12)
        c.write("secondary")

    def key(c, register):
        c.string("name")
        c.save(register)

    def get_label(c, store, prefix):
        c.read(store)
        c.save(6)
        key(c, 1)
        c.string("Empty")
        c.save(2)
        c.call(6, "getSync", 1, 2)
        c.save(2)
        c.string(prefix)
        c.save(1)
        c.load(2)
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)

    def render(c):
        c.call("Column", "create")
        get_label(c, "profileReader", "Primary: ")
        get_label(c, "secondary", "Secondary: ")
        c.read("status")
        c.save(1)
        c.call("Text", "create", 1)
        c.emit(4)
        c.save(1)
        c.read("draft")
        c.write("text", 1)
        c.call("TextInput", "create", 1)
        c.fn("edit")
        c.save(1)
        c.call("TextInput", "onChange", 1)
        for label, handler in [("Stage", "stage"), ("Flush", "flush"), ("Save secondary", "saveOther"),
                               ("Delete", "delete"), ("Clear", "clear"), ("Invalid key", "invalid")]:
            c.button(label, handler)
        c.call("Column", "pop")

    def edit(c):
        c.load(11)
        c.write("draft")

    def stage(c):
        c.read("profile")
        c.save(6)
        key(c, 1)
        c.read("draft")
        c.save(2)
        c.call(6, "put", 1, 2)
        c.save(6)
        c.fn("staged")
        c.save(1)
        c.call(6, "then", 1)

    def staged(c):
        # Read asynchronously before flushing to prove read-your-writes.
        c.read("profile")
        c.save(6)
        key(c, 1)
        c.string("Missing")
        c.save(2)
        c.fn("readBack")
        c.save(3)
        c.call(6, "get", 1, 2, 3)

    def read_back(c):
        c.string("Staged: ")
        c.save(1)
        c.load(12)
        c.emit(0x0a, 0, 1)
        c.write("status")

    def flush(c):
        c.read("profile")
        c.save(6)
        c.fn("flushed")
        c.save(1)
        c.call(6, "flush", 1)

    def status(c, text):
        c.string(text)
        c.write("status")

    def save_other(c):
        c.read("secondary")
        c.save(6)
        key(c, 1)
        c.read("draft")
        c.save(2)
        c.call(6, "putSync", 1, 2)
        c.call(6, "flushSync")

    def delete(c):
        c.read("profile")
        c.save(6)
        key(c, 1)
        c.call(6, "deleteSync", 1)
        c.call(6, "flushSync")

    def clear(c):
        c.read("secondary")
        c.save(6)
        c.call(6, "clearSync")
        c.call(6, "flushSync")

    def invalid(c):
        c.read("profile")
        c.save(6)
        c.string("")
        c.save(1)
        c.string("Bad")
        c.save(2)
        c.call(6, "put", 1, 2)
        c.save(6)
        c.fn("badKey")
        c.save(1)
        c.call(6, "catch", 1)

    def bad_key(c):
        c.read("code", 11)
        c.save(1)
        c.string("Error ")
        c.save(2)
        c.load(1)
        c.emit(0x0a, 0, 2)
        c.write("status")

    def method(name, code, argc=0):
        c = Code(panda)
        code(c)
        c.emit(0x65)
        return name, argc, c.code

    panda.add_page("Index", [
        method("func_main_0", init), method("otherReady", other_ready, 2), method("initialRender", render),
        method("edit", edit, 1), method("stage", stage), method("staged", staged), method("readBack", read_back, 2),
        method("flush", flush), method("flushed", lambda c: status(c, "Flushed"), 1),
        method("saveOther", save_other), method("delete", delete), method("clear", clear),
        method("invalid", invalid), method("badKey", bad_key, 1),
    ], imports=[("@kit:ArkData", "preferences", "preferences"), ("@ohos:data.preferences", "legacy", "default")])
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.arkprefs", "label": "Ark Preferences"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
