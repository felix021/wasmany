"""Assemble a Stage HAP that executes nested and sibling ArkUI lists."""

import json
from pathlib import Path
import runpy
import struct
import sys
from zipfile import ZIP_STORED, ZipFile


ROOT = Path(__file__).resolve().parents[1]
ENCODER = runpy.run_path(str(ROOT / "tasks" / "harmony" / "build_hap.py"))
Panda, Code, u32 = (ENCODER[name] for name in ("Panda", "Code", "u32"))


def make_abc(inner_count):
    panda = Panda()
    bindings = [(name, "DataSource#" + name) for name in (
        "totalCount", "getData", "registerDataChangeListener", "unregisterDataChangeListener"
    )]
    for name in ["DataSource", *(method for _, method in bindings)]:
        panda.methods[name] = len(panda.entities)
        panda.entities.append(0)
    fields = [(panda.text(prop), method) for prop, method in bindings]
    literal = panda.append(u32(len(fields) * 6 + 2))
    patches = {}
    for prop, method in fields:
        panda.data.extend(bytes([5]) + u32(prop) + bytes([6]))
        patches[panda.append(bytes(4))] = method
        panda.data.extend(bytes([9, 0, 0]))
    panda.data.extend(bytes([2]) + u32(len(fields)))

    def init(c):
        c.emit(0x70)
        c.save(6)
        c.emit(0x35, 0)
        c.code.extend(struct.pack("<H", panda.methods["DataSource"]) + panda.entity(literal) + bytes([0, 0, 6]))
        c.save(6)
        for name, count in [("side", 1000), ("outer", 5000), ("inner", inner_count)]:
            c.integer(count)
            c.save(7)
            c.emit(8, 0, 2, 6)
            c.write(name)
        c.emit(2)
        c.write("showSide")

    def lazy_list(c, name, height):
        c.call("List", "create")
        c.integer(height)
        c.save(1)
        c.call("List", "height", 1)
        c.global_("LazyForEach")
        c.save(0)
        c.string(name)
        c.save(1)
        c.load(10)
        c.save(2)
        c.read(name)
        c.save(3)
        c.fn(name + "Row")
        c.save(4)
        c.fn("key")
        c.save(5)
        c.load(0)
        c.issue("create", 0x42, 0)
        c.emit(0x31, 0, 5, 0)
        c.call("LazyForEach", "pop")
        c.call("List", "pop")

    def render(c):
        c.call("Column", "create")
        c.button("Toggle side", "toggle")
        c.read("showSide")
        branch = len(c.code)
        c.emit(0x50, 0, 0)
        lazy_list(c, "side", 96)
        struct.pack_into("<h", c.code, branch + 1, len(c.code) - branch)
        lazy_list(c, "outer", 192)
        c.call("Column", "pop")

    def toggle(c):
        c.read("showSide")
        c.emit(0x24)
        c.write("showSide")

    def indexed_label(c, prefix):
        c.string(prefix)
        c.save(1)
        c.load(11)
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)

    def side_row(c):
        indexed_label(c, "Side ")

    def outer_row(c):
        c.call("ListItem", "create")
        c.call("Row", "create")
        indexed_label(c, "Outer ")
        lazy_list(c, "inner", 36)
        c.call("Row", "pop")
        c.call("ListItem", "pop")

    def inner_row(c):
        c.call("Row", "create")
        c.emit(9, 1)
        c.load(11)
        c.emit(0x3d, 0)
        c.string("Inner ")
        c.save(1)
        c.load(11)
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Button", "createWithLabel", 1)
        c.fn("clickInner")
        c.save(1)
        c.call("Button", "onClick", 1)
        c.call("Button", "pop")
        c.call("TextInput", "create")
        c.call("Row", "pop")

    def click(c):
        c.emit(0x3c, 0)
        c.write("clicked")

    def key(c):
        c.load(11)
        c.emit(0x64)

    def source_init(c):
        c.load(11)
        c.write("length")
        c.integer(0)
        for name in ["reads", "registers", "unregisters"]:
            c.write(name)

    def total(c):
        c.read("length")
        c.emit(0x64)

    def count(c, name):
        c.read(name)
        c.emit(0x21, 0)
        c.write(name)

    def get(c):
        count(c, "reads")
        c.load(11)
        c.emit(0x64)

    def method(name, code, argc=0):
        c = Code(panda)
        code(c)
        c.emit(0x65)
        return name, argc, c.code

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render), method("toggle", toggle),
        method("sideRow", side_row, 2), method("outerRow", outer_row, 2), method("innerRow", inner_row, 2),
        method("clickInner", click), method("key", key, 2),
        method("DataSource", source_init, 1), method("DataSource#totalCount", total),
        method("DataSource#getData", get, 1),
        method("DataSource#registerDataChangeListener", lambda c: count(c, "registers"), 1),
        method("DataSource#unregisterDataChangeListener", lambda c: count(c, "unregisters"), 1),
    ])
    for offset, method_name in patches.items():
        struct.pack_into("<I", panda.data, offset, panda.entities[panda.methods[method_name]])
    return panda.finish()


def main(output, inner_count):
    config = {
        "app": {"bundleName": "org.example.arknested", "label": "Ark Nested Lists"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc(inner_count))


if __name__ == "__main__":
    main(Path(sys.argv[1]), int(sys.argv[2]) if len(sys.argv) > 2 else 1000)
