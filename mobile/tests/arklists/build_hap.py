"""Build a Stage HAP with a real ArkUI LazyForEach IDataSource."""

import json
from pathlib import Path
import runpy
import struct
import sys
from zipfile import ZIP_STORED, ZipFile


ROOT = Path(__file__).resolve().parents[1]
ENCODER = runpy.run_path(str(ROOT / "tasks" / "harmony" / "build_hap.py"))
Panda, Code, u32 = (ENCODER[name] for name in ("Panda", "Code", "u32"))


def make_abc():
    panda = Panda()
    class_methods = [
        ("totalCount", "DataSource#totalCount"),
        ("getData", "DataSource#getData"),
        ("registerDataChangeListener", "DataSource#registerDataChangeListener"),
        ("unregisterDataChangeListener", "DataSource#unregisterDataChangeListener"),
        ("swap", "DataSource#swap"),
    ]
    patches = {}
    for name in ["DataSource", *(method for _, method in class_methods)]:
        panda.methods[name] = len(panda.entities)
        panda.entities.append(0)
    fields = [(panda.text(prop), method) for prop, method in class_methods]
    literal = panda.append(u32(len(class_methods) * 6 + 2))
    for prop, method in fields:
        panda.data.extend(bytes([5]) + u32(prop) + bytes([6]))
        patches[panda.append(bytes(4))] = method
        panda.data.extend(bytes([9, 0, 0]))
    panda.data.extend(bytes([2]) + u32(len(class_methods)))

    def init(c):
        c.emit(0x70)
        c.save(6)
        c.emit(0x35, 0)
        c.code.extend(struct.pack("<H", panda.methods["DataSource"]) + panda.entity(literal) + bytes([0, 0, 6]))
        c.save(0)
        c.emit(8, 0, 1, 0)
        c.write("source")
        c.emit(2)
        c.write("visible")

    def render(c):
        c.call("Column", "create")
        c.button("Swap first two", "swapFirst")
        c.button("Toggle list", "toggle")
        c.read("visible")
        skip = len(c.code)
        c.emit(0x50, 0, 0)
        c.call("List", "create")
        c.global_("LazyForEach")
        c.save(0)
        c.string("1")
        c.save(1)
        c.load(10)
        c.save(2)
        c.read("source")
        c.save(3)
        c.fn("row")
        c.save(4)
        c.fn("key")
        c.save(5)
        c.load(0)
        c.issue("create", 0x42, 0)
        c.emit(0x31, 0, 5, 0)
        c.call("LazyForEach", "pop")
        c.call("List", "pop")
        struct.pack_into("<h", c.code, skip + 1, len(c.code) - skip)
        c.call("Column", "pop")

    def swap_first(c):
        c.read("source")
        c.save(6)
        c.call(6, "swap")

    def toggle(c):
        c.read("visible")
        c.emit(0x24)
        c.write("visible")

    def row(c):
        c.call("ListItem", "create")
        c.string("Row ")
        c.save(1)
        c.load(11)
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)
        c.call("ListItem", "pop")

    def key(c):
        c.string("row-")
        c.save(1)
        c.load(11)
        c.emit(0x0a, 0, 1, 0x64)

    def source_init(c):
        c.integer(0)
        c.write("reads")
        c.write("registers")
        c.write("unregisters")

    def total(c):
        c.integer(20000)
        c.emit(0x64)

    def get(c):
        c.read("reads")
        c.emit(0x21, 0)
        c.write("reads")
        c.read("swapped")
        branch = len(c.code)
        c.emit(0x4f, 0)
        c.load(11)
        c.save(1)
        c.integer(2)
        c.emit(0x11, 0, 1)
        bound = len(c.code)
        c.emit(0x4f, 0)
        c.integer(1)
        c.save(1)
        c.load(11)
        c.emit(0x0b, 0, 1, 0x64)
        c.code[branch + 1] = len(c.code) - branch
        c.code[bound + 1] = len(c.code) - bound
        c.load(11)
        c.emit(0x64)

    def register(c):
        c.read("registers")
        c.emit(0x21, 0)
        c.write("registers")
        c.load(11)
        c.write("listener")

    def unregister(c):
        c.read("unregisters")
        c.emit(0x21, 0)
        c.write("unregisters")
        c.emit(0)
        c.write("listener")

    def source_swap(c):
        c.read("swapped")
        c.emit(0x24)
        c.write("swapped")
        c.read("listener")
        c.save(6)
        branch = len(c.code)
        c.emit(0x58, 0)
        c.call(6, "onDataReloaded")
        c.code[branch + 1] = len(c.code) - branch

    def method(name, code, argc=0):
        c = Code(panda)
        code(c)
        c.emit(0x65)
        return name, argc, c.code

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render),
        method("swapFirst", swap_first), method("toggle", toggle),
        method("row", row, 2), method("key", key, 2),
        method("DataSource", source_init), method("DataSource#totalCount", total),
        method("DataSource#getData", get, 1), method("DataSource#registerDataChangeListener", register, 1),
        method("DataSource#unregisterDataChangeListener", unregister, 1), method("DataSource#swap", source_swap),
    ])
    for offset, method_name in patches.items():
        struct.pack_into("<I", panda.data, offset, panda.entities[panda.methods[method_name]])
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.arklists", "label": "Ark Lists"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
