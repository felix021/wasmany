"""Build a small Stage HAP containing only Panda ABC code and metadata."""

import json
from pathlib import Path
import struct
import sys
from zipfile import ZIP_STORED, ZipFile


def u32(value):
    return struct.pack("<I", value)


def leb(value):
    out = bytearray()
    while value >= 128:
        out.append(value & 127 | 128)
        value >>= 7
    out.append(value)
    return out


class Panda:
    def __init__(self):
        self.data = bytearray(60)
        self.entities = []
        self.strings = {}
        self.methods = {}
        self.classes = []

    def append(self, data):
        offset = len(self.data)
        self.data.extend(data)
        return offset

    def text(self, name):
        if name not in self.strings:
            text = name.encode("ascii")
            self.strings[name] = self.append(leb(len(text) * 2 + 1) + text + b"\0")
        return self.strings[name]

    def entity(self, offset):
        try:
            index = self.entities.index(offset)
        except ValueError:
            index = len(self.entities)
            self.entities.append(offset)
        return struct.pack("<H", index)

    def name(self, name):
        return self.entity(self.text(name))

    def add_page(self, page, methods, imports=None):
        codes = [
            (self.text(name), self.append(leb(8) + leb(3 + argc) + leb(len(code)) + b"\0" + code))
            for name, argc, code in methods
        ]
        if imports is None:
            imports = [("@ohos:router", "router", "default"), ("@ohos:hilog", "hilog", "default")]
        requests = b"".join(u32(self.text(url)) for url, _, _ in imports)
        regular = b"".join(u32(self.text(local)) + u32(self.text(export)) + struct.pack("<H", index)
                           for index, (_, local, export) in enumerate(imports))
        record = self.append(u32(0) + u32(len(imports)) + requests + u32(len(imports)) + regular + bytes(16))
        mod_name = self.text("moduleRecordIdx")
        label = f"Lpages/{page};".encode("ascii")
        cls = self.append(leb(len(label) * 2 + 1) + label + bytes(5) + bytes([1, 1, len(methods), 2, 4, 0]))
        self.classes.append(cls)
        self.data.extend(bytes(4) + u32(mod_name) + bytes([0, 2]) + u32(record) + bytes(1))
        for (name, _, _), (symbol, code_offset) in zip(methods, codes):
            method = self.append(bytes(4) + u32(symbol) + bytes([1, 1]) + u32(code_offset) + bytes(1))
            if name in self.methods:
                self.entities[self.methods[name]] = method

    def finish(self):
        class_index = self.append(b"".join(u32(offset) for offset in self.classes))
        entity_index = self.append(b"".join(u32(offset) for offset in self.entities))
        index = self.append(struct.pack("<10I", 0, len(self.data) + 40, len(self.classes),
                                        class_index, len(self.entities), entity_index, 0, 0, 0, 0))
        self.data[0:8] = b"PANDA\0\0\0"
        self.data[12:16] = bytes([12, 0, 2, 0])
        struct.pack_into("<I", self.data, 16, len(self.data))
        struct.pack_into("<II", self.data, 28, len(self.classes), class_index)
        struct.pack_into("<II", self.data, 52, 1, index)
        return self.data


class Code:
    def __init__(self, panda):
        self.panda = panda
        self.code = bytearray()

    def emit(self, *insn):
        self.code.extend(insn)

    def issue(self, name, *prefix, suffix=b""):
        self.code.extend(bytes(prefix) + self.panda.name(name) + suffix)

    def string(self, text):
        self.issue(text, 0x3e)

    def global_(self, name):
        self.issue(name, 0x3f, 0)

    def integer(self, value):
        self.emit(0x62)
        self.code.extend(u32(value))

    def load(self, register):
        self.emit(0x60, register)

    def save(self, register):
        self.emit(0x61, register)

    def imp(self, index, register):
        self.emit(0xfb, 0x15, index)
        self.save(register)

    def read(self, name, register=None):
        if register is None:
            self.issue(name, 0x49, 0)
        else:
            self.load(register)
            self.issue(name, 0x42, 0)

    def write(self, name, register=None):
        if register is None:
            self.issue(name, 0x4a, 0)
        else:
            self.issue(name, 0x43, 0, suffix=bytes([register]))

    def fn(self, name):
        slot = self.panda.methods.get(name)
        if slot is None:
            slot = len(self.panda.entities)
            self.panda.methods[name] = slot
            self.panda.entities.append(0)
        self.code.extend(bytes([0x33, 0]) + struct.pack("<H", slot) + bytes(1))

    def call(self, receiver, method, *arguments):
        if isinstance(receiver, str):
            self.global_(receiver)
        else:
            self.load(receiver)
        self.save(0)
        self.issue(method, 0x42, 0)
        self.emit(0x2d + len(arguments), 0, 0, *arguments)

    def label(self, component, string, method="create"):
        self.string(string)
        self.save(1)
        self.call(component, method, 1)

    def button(self, label, handler):
        self.label("Button", label, "createWithLabel")
        self.fn(handler)
        self.save(1)
        self.call("Button", "onClick", 1)
        self.call("Button", "pop")

    def log(self, message):
        self.imp(1, 7)
        self.integer(0)
        self.save(1)
        self.string("TaskList")
        self.save(2)
        self.string(message)
        self.save(3)
        self.call(7, "info", 1, 2, 3)

    def task_name(self, key):
        self.string("taskNames")
        self.save(1)
        self.call("AppStorage", "get", 1)
        self.save(2)
        self.load(key)
        self.emit(0x37, 0, 2)
        branch = len(self.code)
        self.emit(0x59, 0)
        self.string("Task ")
        self.save(3)
        self.load(key)
        self.emit(0x0a, 0, 3)
        self.code[branch + 1] = len(self.code) - branch


def make_abc():
    panda = Panda()
    items = panda.entity(panda.append(u32(2000) + b"".join(b"\2" + u32(i) for i in range(1000))))

    def index_init(c):
        c.global_("Scroller")
        c.save(0)
        c.emit(8, 0, 1, 0)
        c.write("scroller")
        c.string("taskNames")
        c.save(1)
        c.emit(4)
        c.save(2)
        c.call("PersistentStorage", "persistProp", 1, 2)
        c.code.extend(bytes([6, 0]) + items)
        c.write("tasks")

    def index_render(c):
        c.call("Column", "create")
        c.button("Jump", "jump")
        c.emit(4)
        c.save(1)
        c.read("scroller")
        c.write("scroller", 1)
        c.call("List", "create", 1)
        c.integer(1)
        c.save(1)
        c.read("tasks")
        c.save(2)
        c.fn("taskRow")
        c.save(3)
        c.call(10, "forEachUpdateFunction", 1, 2, 3)
        c.call("List", "pop")
        c.call("Column", "pop")

    def jump(c):
        c.read("scroller")
        c.save(7)
        c.integer(500)
        c.save(1)
        c.call(7, "scrollToIndex", 1)

    def row(c):
        c.emit(9, 1)
        c.load(11)
        c.emit(0x3d, 0)
        c.call("ListItem", "create")
        c.task_name(11)
        c.save(1)
        c.call("Button", "createWithLabel", 1)
        c.fn("openTask")
        c.save(1)
        c.call("Button", "onClick", 1)
        c.call("Button", "pop")
        c.call("ListItem", "pop")

    def open_task(c):
        c.emit(4)
        c.save(1)
        c.string("pages/DetailPage")
        c.write("url", 1)
        c.emit(4)
        c.save(2)
        c.emit(0x3c, 0)
        c.write("id", 2)
        c.load(2)
        c.write("params", 1)
        c.imp(0, 7)
        c.call(7, "pushUrl", 1)

    def detail_appears(c):
        c.log("Detail.show")
        c.imp(0, 7)
        c.call(7, "getParams")
        branch = len(c.code)
        c.emit(0x59, 0)
        c.integer(0)
        c.emit(0x4d, 0)
        end = len(c.code) - 2
        c.code[branch + 1] = len(c.code) - branch
        c.issue("id", 0x42, 0)
        c.code[end + 1] = len(c.code) - end
        c.save(4)
        c.write("id")
        c.task_name(4)
        c.write("draft")

    def detail_back(c):
        c.log("Detail.back")
        c.read("draft")
        c.save(4)
        c.string("blocked")
        c.emit(0x28, 0, 4, 0x64)

    def detail_render(c):
        c.call("Column", "create")
        c.label("Text", "Edit task")
        c.emit(4)
        c.save(1)
        c.read("draft")
        c.write("text", 1)
        c.string("Task name")
        c.write("placeholder", 1)
        c.call("TextInput", "create", 1)
        c.fn("editName")
        c.save(1)
        c.call("TextInput", "onChange", 1)
        c.button("Save", "saveTask")
        c.call("Column", "pop")

    def edit_name(c):
        c.load(11)
        c.write("draft")

    def save(c):
        c.string("taskNames")
        c.save(1)
        c.call("AppStorage", "get", 1)
        c.save(2)
        c.emit(4)
        c.save(1)
        c.call("Object", "assign", 1, 2)
        c.save(4)
        c.read("id")
        c.save(5)
        c.read("draft")
        c.emit(0x38, 0, 4, 5)
        c.string("taskNames")
        c.save(1)
        c.call("AppStorage", "set", 1, 4)
        c.imp(0, 7)
        c.call(7, "back")

    def method(name, code, argc=0):
        c = Code(panda)
        code(c)
        c.emit(0x65)
        return name, argc, c.code

    def log(name, message):
        return method(name, lambda c: c.log(message))

    panda.add_page("Index", [
        method("func_main_0", index_init), method("initialRender", index_render),
        method("taskRow", row, 2), method("jump", jump), method("openTask", open_task),
        log("aboutToAppear", "Index.appear"), log("onDidBuild", "Index.build"),
        log("onPageShow", "Index.show"), log("onPageHide", "Index.hide"),
        log("aboutToDisappear", "Index.disappear"),
    ])
    panda.add_page("DetailPage", [
        method("initialRender", detail_render), method("onPageShow", detail_appears),
        method("editName", edit_name, 1), method("saveTask", save),
        method("onBackPress", detail_back),
        log("aboutToAppear", "Detail.appear"), log("onDidBuild", "Detail.build"),
        log("onPageHide", "Detail.hide"), log("aboutToDisappear", "Detail.disappear"),
    ])
    assert all(panda.entities)
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.tasks", "label": "Tasks"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index", "pages/DetailPage"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
