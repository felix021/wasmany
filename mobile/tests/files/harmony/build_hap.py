"""Assemble a Stage HAP using the standard ArkTS File API and byte buffers."""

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

    def suffix(c, prop, text):
        c.read(prop)
        c.save(1)
        c.string(text)
        c.emit(0x0a, 0, 1)

    def new_bytes(c, kind, arg, target):
        c.global_(kind)
        c.save(3)
        if isinstance(arg, int):
            c.integer(arg)
        else:
            c.read(arg)
        c.save(4)
        c.emit(8, 0, 2, 3)
        if isinstance(target, int):
            c.save(target)
        else:
            c.write(target)

    def setup(c):
        c.global_("getContext")
        c.emit(0x2a, 0, 10)
        c.issue("filesDir", 0x42, 0)
        c.save(1)
        c.string("/io-demo/nested")
        c.emit(0x0a, 0, 1)
        c.write("folder")
        suffix(c, "folder", "/bytes.bin")
        c.write("dataPath")
        c.call(10, "inspect")

    def inspect(c):
        # Exercise the legacy import on the process's first access.
        c.imp(1, 6)
        c.read("dataPath")
        c.save(1)
        c.call(6, "accessSync", 1)
        missing = len(c.code)
        c.emit(0x50, 0, 0)
        c.call(6, "openSync", 1)
        c.save(7)
        new_bytes(c, "ArrayBuffer", 4, "readBuffer")
        c.read("fd", 7)
        c.save(1)
        c.read("readBuffer")
        c.save(2)
        c.call(6, "readSync", 1, 2)
        c.write("readCount")
        c.call(6, "closeSync", 7)
        new_bytes(c, "Uint8Array", "readBuffer", 2)
        c.string("Bytes: ")
        c.save(1)
        for i in range(4):
            c.load(2)
            c.code.extend(bytes([0x3a, 0, i, 0]))
            c.emit(0x0a, 0, 1)
            c.save(1)
            if i != 3:
                c.string(",")
                c.emit(0x0a, 0, 1)
                c.save(1)
        c.write("summary")
        c.read("folder")
        c.save(1)
        c.call(6, "listFileSync", 1)
        c.issue("length", 0x42, 0)
        c.save(1)
        c.string("Files: ")
        c.save(2)
        c.load(1)
        c.emit(0x0a, 0, 2)
        c.write("listing")
        c.emit(0x65)
        c.code[missing + 1:missing + 3] = (len(c.code) - missing).to_bytes(2, "little", signed=True)
        c.string("Missing")
        c.write("summary")
        c.string("Files: 0")
        c.write("listing")

    def render(c):
        c.call("Column", "create")
        for prop in ["summary", "listing", "problem"]:
            c.read(prop)
            c.save(1)
            c.call("Text", "create", 1)
        for label, handler in [("Save binary", "save"), ("Delete files", "delete"), ("Probe missing", "probe"),
                               ("Probe closed", "probeClosed")]:
            c.button(label, handler)
        c.call("Column", "pop")

    def write_mode(c, register):
        c.read("OpenMode", 6)
        c.save(5)
        c.read("CREATE", 5)
        c.save(register)
        for name in ["WRITE_ONLY", "TRUNC"]:
            c.read(name, 5)
            c.emit(0x19, 0, register)
            c.save(register)

    def save(c):
        c.imp(0, 6)
        c.read("folder")
        c.save(1)
        c.emit(2)
        c.save(2)
        c.call(6, "mkdirSync", 1, 2)
        c.read("dataPath")
        c.save(1)
        write_mode(c, 2)
        c.call(6, "openSync", 1, 2)
        c.save(7)
        new_bytes(c, "Uint8Array", 4, 5)
        for i, value in enumerate([0, 255, 128, 65]):
            c.integer(value)
            c.code.extend(bytes([0x3b, 0, 5, i, 0]))
        c.read("fd", 7)
        c.save(1)
        c.write("closedFD")
        c.read("buffer", 5)
        c.save(2)
        c.call(6, "writeSync", 1, 2)
        c.call(6, "fsyncSync", 1)
        c.call(6, "closeSync", 7)
        suffix(c, "folder", "/empty")
        c.save(1)
        write_mode(c, 2)
        c.call(6, "openSync", 1, 2)
        c.save(7)
        c.call(6, "closeSync", 7)
        c.call(10, "inspect")

    def delete(c):
        c.imp(0, 6)
        c.read("dataPath")
        c.save(1)
        c.call(6, "unlinkSync", 1)
        c.read("folder")
        c.save(1)
        c.call(6, "rmdirSync", 1)
        c.call(10, "inspect")

    def probe(c):
        c.imp(0, 6)
        suffix(c, "folder", "/absent")
        c.save(1)
        c.call(6, "open", 1)
        c.save(6)
        c.fn("badFile")
        c.save(1)
        c.call(6, "catch", 1)

    def probe_closed(c):
        c.imp(0, 6)
        c.read("closedFD")
        c.save(1)
        new_bytes(c, "ArrayBuffer", 1, 2)
        c.fn("badFile")
        c.save(3)
        c.call(6, "read", 1, 2, 3)

    def bad_file(c):
        c.read("code", 11)
        c.save(1)
        c.string("File error: ")
        c.save(2)
        c.load(1)
        c.emit(0x0a, 0, 2)
        c.write("problem")

    def method(name, code, argc=0):
        c = Code(panda)
        code(c)
        c.emit(0x65)
        return name, argc, c.code

    panda.add_page("Index", [
        method("func_main_0", setup), method("initialRender", render), method("inspect", inspect), method("save", save),
        method("delete", delete), method("probe", probe), method("probeClosed", probe_closed), method("badFile", bad_file, 2),
    ], imports=[("@kit:CoreFileKit", "fileIo", "fileIo"), ("@ohos:file.fs", "legacy", "default")])
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.arkfiles", "label": "Ark Files"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
