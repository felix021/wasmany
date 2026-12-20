"""Assemble a Stage HAP with inline ViewPU classes using Ark partial-update calling conventions."""

import json
from pathlib import Path
import runpy
import struct
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "tasks" / "harmony" / "build_hap.py"))
Panda, Code, u32, leb = (ENCODER[name] for name in ("Panda", "Code", "u32", "leb"))


class LifecyclePanda(Panda):
    def __init__(self):
        super().__init__()
        self.patches = {}

    def method_index(self, name):
        if name not in self.methods:
            self.methods[name] = len(self.entities)
            self.entities.append(0)
        return struct.pack("<H", self.methods[name])

    def view(self, ctor, methods):
        fields = [(self.text(label), method) for label, method in methods.items()]
        for _, method in fields:
            self.method_index(method)
        offset = self.append(u32(6 * len(fields) + 2))
        for prop, method in fields:
            self.data.extend(bytes([5]) + u32(prop) + bytes([6]))
            self.patches[self.append(bytes(4))] = method
            self.data.extend(bytes([9, 0, 0]))
        self.data.extend(bytes([2]) + u32(len(fields)))
        return self.method_index(ctor) + self.entity(offset)

    def record(self, name, methods, export=None):
        codes = [
            (self.text(label), self.append(leb(8) + leb(3 + argc) + leb(len(code)) + b"\0" + code))
            for label, argc, code in methods
        ]
        imports = [("@ohos:router", "router"), ("@ohos:hilog", "hilog")]
        requests = b"".join(u32(self.text(url)) for url, _ in imports)
        regular = b"".join(u32(self.text(local)) + u32(self.text("default")) + struct.pack("<H", index)
                           for index, (_, local) in enumerate(imports))
        exports = u32(0)
        if export:
            exports = u32(1) + u32(self.text(export)) + u32(self.text("default"))
        record = self.append(u32(0) + u32(len(imports)) + requests + u32(len(imports)) +
                             regular + u32(0) + exports + bytes(8))
        field = self.text("moduleRecordIdx")
        label = f"L{name};".encode("ascii")
        self.classes.append(self.append(leb(len(label) * 2 + 1) + label +
                                        bytes(5) + bytes([1, 1, len(methods), 2, 4, 0])))
        self.data.extend(bytes(4) + u32(field) + bytes([0, 2]) + u32(record) + bytes(1))
        for (name, _, _), (symbol, code_offset) in zip(methods, codes):
            method = self.append(bytes(4) + u32(symbol) + bytes([1, 1]) + u32(code_offset) + bytes(1))
            if name in self.methods:
                self.entities[self.methods[name]] = method

    def finish(self):
        for offset, name in self.patches.items():
            struct.pack_into("<I", self.data, offset, self.entities[self.methods[name]])
        assert all(self.entities)
        return super().finish()


class LifeCode(Code):
    def on(self, name, callback):
        self.fn(callback)
        self.save(1)
        self.call(10, name, 1)

    def jump(self, opcode):
        offset = len(self.code)
        self.emit(opcode, 0, 0)
        return offset

    def close(self, offset):
        struct.pack_into("<h", self.code, offset + 1, len(self.code) - offset)

    def view(self, base, literal):
        self.global_(base)
        self.save(6)
        self.emit(0x35, 0)
        self.code.extend(literal + bytes([0, 0, 6]))

    def field_label(self, prop, suffix, register):
        self.read(prop)
        self.save(5)
        self.string(suffix)
        self.emit(0x0a, 0, 5)
        self.save(register)

    def view_log(self, suffix):
        self.field_label("title", suffix, 3)
        self.imp(1, 7)
        self.integer(0)
        self.save(1)
        self.string("ArkLife")
        self.save(2)
        self.call(7, "info", 1, 2, 3)

    def child(self, row=False, group=False, own_title=False):
        # new Child(parent, params, undefined, elmtId)
        # Lexical slot 0 contains the child class and slot 2 the title.
        self.emit(0x3c, 0x30 if group else 0)
        self.save(2)
        self.load(10)
        self.save(3)
        self.emit(4)
        self.save(4)
        if own_title:
            self.read("title")
        else:
            self.emit(0x3c, 0x20)
        self.write("title", 4)
        self.emit(2 if row else 3)
        self.write("row", 4)
        self.emit(0)
        self.save(5)
        self.load(11)
        self.save(6)
        self.emit(8, 0, 5, 2)
        self.save(1)
        self.call("ViewPU", "create", 1)


def make_abc(nested=False):
    panda = LifecyclePanda()
    card_proto = {
        "initialRender": "LifeCard#initialRender", "aboutToAppear": "LifeCard#aboutToAppear",
        "onDidBuild": "LifeCard#onDidBuild", "updateStateVars": "LifeCard#updateStateVars",
        "aboutToDisappear": "LifeCard#aboutToDisappear", "aboutToBeDeleted": "LifeCard#aboutToBeDeleted",
    }
    root_proto = {
        "initialRender": "IndexRoot#initialRender", "aboutToAppear": "IndexRoot#aboutToAppear",
        "onDidBuild": "IndexRoot#onDidBuild", "onPageShow": "IndexRoot#onPageShow",
        "onPageHide": "IndexRoot#onPageHide",
    }
    child_view = panda.view("LifeCard", card_proto)
    group_view = panda.view("LifeGroup", {
        "initialRender": "LifeGroup#initialRender", "updateStateVars": "LifeGroup#updateStateVars",
    }) if nested else None
    root_view = panda.view("IndexRoot", root_proto)
    detail_view = panda.view("DetailRoot", {
        "initialRender": "DetailRoot#initialRender", "aboutToAppear": "DetailRoot#aboutToAppear",
        "onPageShow": "DetailRoot#onPageShow", "onPageHide": "DetailRoot#onPageHide",
        "aboutToDisappear": "DetailRoot#aboutToDisappear", "aboutToBeDeleted": "DetailRoot#aboutToBeDeleted",
    })
    ability_view = panda.view("EntryAbility", {
        "onCreate": "EntryAbility#onCreate", "onWindowStageCreate": "EntryAbility#onWindowStageCreate",
        "onForeground": "EntryAbility#onForeground", "onBackground": "EntryAbility#onBackground",
    })
    array = lambda *values: panda.entity(panda.append(u32(2 * len(values)) +
                                                       b"".join(bytes([2]) + u32(i) for i in values)))
    ordered, reordered = array(0, 1), array(1, 0)

    def method(name, body, argc=0):
        c = LifeCode(panda)
        body(c)
        c.emit(0x65)
        return name, argc, c.code

    def logged(name, event):
        return method(name, lambda c: c.log(event))

    def root_main(c):
        c.emit(9, 4 if nested else 3)
        c.view("ViewPU", child_view)
        c.emit(0x3d, 0)
        if nested:
            c.view("ViewPU", group_view)
            c.emit(0x3d, 0x30)
        c.view("ViewPU", root_view)
        c.emit(0x3d, 0x10)
        register(c, "indexFactory")

    def register(c, factory):
        c.fn(factory)
        c.save(1)
        c.global_("registerNamedRoute")
        c.emit(0x2a, 0, 1)

    def index_factory(c):
        c.emit(0x3c, 0x10)
        c.save(0)
        c.emit(8, 0, 1, 0, 0x64)

    def root_init(c):
        c.emit(0x32, 0, 0, 0)
        c.emit(2)
        c.write("visible")
        c.string("Alpha")
        c.write("name")
        c.integer(0)
        c.write("shows")
        c.call(10, "finalizeConstruction")

    def root_show(c):
        c.log("Index.show")
        c.read("shows")
        c.emit(0x21, 0)
        c.write("shows")

    def root_render(c):
        c.call("Column", "create")
        c.string("Index show ")
        c.save(1)
        c.read("shows")
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)
        c.button("Rename", "rename")
        c.button("Toggle child", "toggle")
        c.button("Swap rows", "swap")
        c.button("Open details", "open")
        c.read("visible")
        hidden = c.jump(0x50)
        c.integer(0)
        c.save(1)
        c.fn("showChild")
        c.save(2)
        done = c.jump(0x4e)
        c.close(hidden)
        c.integer(1)
        c.save(1)
        c.fn("noChild")
        c.save(2)
        c.close(done)
        c.call(10, "ifElseBranchUpdateFunction", 1, 2)
        c.integer(1)
        c.save(1)
        c.read("swapped")
        normal = c.jump(0x50)
        c.code.extend(bytes([6, 0]) + reordered)
        done = c.jump(0x4e)
        c.close(normal)
        c.code.extend(bytes([6, 0]) + ordered)
        c.close(done)
        c.save(2)
        c.fn("row")
        c.save(3)
        c.fn("rowKey")
        c.save(4)
        c.load(10)
        c.save(0)
        c.issue("forEachUpdateFunction", 0x42, 0)
        c.emit(0x31, 0, 4, 0)
        c.call("Column", "pop")

    def show_child(c):
        c.string("Child ")
        c.save(1)
        c.read("name")
        c.emit(0x0a, 0, 1, 0x3d, 0x20)
        c.on("observeComponentCreation2", "childAtSite")

    def row(c):
        c.load(11)
        next_row = c.jump(0x9b)
        c.string("Row A")
        done = c.jump(0x4e)
        c.close(next_row)
        c.string("Row B")
        c.close(done)
        c.emit(0x3d, 0x20)
        c.on("observeComponentCreation2", "rowAtSite")

    def rename(c):
        c.string("Beta")
        c.write("name")

    def toggle_field(name):
        def toggle(c):
            c.read(name)
            c.emit(0x24)
            c.write(name)
        return toggle

    def open_detail(c):
        c.imp(0, 7)
        c.string("pages/DetailPage")
        c.save(1)
        c.call(7, "pushUrl", 1)

    def card_init(c):
        c.emit(0x32, 0, 0, 0)
        c.read("title", 12)
        c.write("title")
        c.read("row", 12)
        c.write("row")
        if nested:
            c.global_("ObservedPropertySimplePU")
            c.save(0)
            c.integer(0)
            c.save(1)
            c.load(10)
            c.save(2)
            c.string("count")
            c.save(3)
            c.emit(8, 0, 4, 0)
            c.write("__count")
            c.load(10)
            c.save(0)
            c.string("count")
            c.save(1)
            c.fn("getCount")
            c.save(2)
            c.fn("setCount")
            c.save(3)
            c.emit(3, 0xbc, 0, 1, 2, 3)
        else:
            c.integer(0)
            c.write("count")
        c.call(10, "finalizeConstruction")
        c.view_log(".construct")

    def card_update(c):
        c.read("title", 11)
        c.write("title")
        c.view_log(".update")

    def card_render(c):
        if nested:
            c.read("row")
            skip = c.jump(0x9b)
            c.log("Child.paint")
            c.close(skip)
        c.field_label("title", " - ", 4)
        c.read("count")
        c.emit(0x0a, 0, 4)
        c.save(2)
        c.read("row")
        plain = c.jump(0x50)
        c.call("Button", "createWithLabel", 2)
        c.fn("bump")
        c.save(1)
        c.call("Button", "onClick", 1)
        c.call("Button", "pop")
        c.emit(0x65)
        c.close(plain)
        c.call("Text", "create", 2)
        c.button("Bump child", "bump")

    def bump(c):
        c.read("count")
        c.emit(0x21, 0)
        c.write("count")

    def card_delete(c):
        c.view_log(".delete")
        c.call(10, "id__")
        c.save(1)
        c.call("SubscriberManager", "Get")
        c.save(6)
        c.call(6, "delete", 1)
        c.call(10, "aboutToBeDeletedInternal")

    def group_init(c):
        c.emit(0x32, 0, 0, 0)
        c.read("title", 12)
        c.write("title")
        c.call(10, "finalizeConstruction")

    def group_update(c):
        c.read("title", 11)
        c.write("title")

    def get_count(c):
        c.read("__count")
        c.save(6)
        c.call(6, "get")
        c.emit(0x64)

    def set_count(c):
        c.read("__count")
        c.save(6)
        c.call(6, "set", 11)

    optional = [
        method("getCount", get_count), method("setCount", set_count, 1),
        method("LifeGroup", group_init, 4),
        method("LifeGroup#initialRender", lambda c: c.child(row=True, own_title=True)),
        method("LifeGroup#updateStateVars", group_update, 1),
    ] if nested else []
    panda.record("pages/Index", [
        method("func_main_0", root_main), method("indexFactory", index_factory),
        method("IndexRoot", root_init), method("IndexRoot#initialRender", root_render),
        logged("IndexRoot#aboutToAppear", "Index.appear"), logged("IndexRoot#onDidBuild", "Index.build"),
        method("IndexRoot#onPageShow", root_show), logged("IndexRoot#onPageHide", "Index.hide"),
        method("rename", rename), method("toggle", toggle_field("visible")), method("swap", toggle_field("swapped")),
        method("open", open_detail), method("showChild", show_child), method("noChild", lambda c: None),
        method("childAtSite", lambda c: c.child(), 2), method("rowAtSite", lambda c: c.child(row=True, group=nested), 2),
        method("row", row, 2), method("rowKey", lambda c: c.emit(0x60, 11, 0x64), 2),
        method("LifeCard", card_init, 4), method("LifeCard#initialRender", card_render), method("bump", bump),
        method("LifeCard#updateStateVars", card_update, 1),
        method("LifeCard#aboutToAppear", lambda c: c.view_log(".appear")),
        method("LifeCard#onDidBuild", lambda c: c.view_log(".build")),
        method("LifeCard#aboutToDisappear", lambda c: c.view_log(".disappear")),
        method("LifeCard#aboutToBeDeleted", card_delete),
    ] + optional)

    def detail_main(c):
        c.emit(9, 2)
        c.view("ViewPU", detail_view)
        c.emit(0x3d, 0x10)
        register(c, "detailFactory")

    def detail_render(c):
        c.call("Column", "create")
        c.label("Text", "Details")
        c.button("Back", "back")
        c.call("Column", "pop")

    def back(c):
        c.imp(0, 7)
        c.call(7, "back")

    def view_ctor(c):
        c.emit(0x32, 0, 0, 0)
        c.call(10, "finalizeConstruction")

    panda.record("pages/DetailPage", [
        method("func_main_0", detail_main), method("detailFactory", index_factory),
        method("DetailRoot", view_ctor), method("DetailRoot#initialRender", detail_render),
        method("back", back), logged("DetailRoot#aboutToAppear", "Detail.appear"),
        logged("DetailRoot#onPageShow", "Detail.show"), logged("DetailRoot#onPageHide", "Detail.hide"),
        logged("DetailRoot#aboutToDisappear", "Detail.disappear"), logged("DetailRoot#aboutToBeDeleted", "Detail.delete"),
    ])

    def ability_main(c):
        c.view("UIAbility", ability_view)
        c.emit(0x7c, 0)

    def stage(c):
        c.log("Ability.stage")
        c.string("pages/Index")
        c.save(1)
        c.call(11, "loadContent", 1)

    panda.record("ets/entryability/EntryAbility", [
        method("func_main_0", ability_main), method("EntryAbility", lambda c: c.emit(0x32, 0, 0, 0)),
        logged("EntryAbility#onCreate", "Ability.create"), method("EntryAbility#onWindowStageCreate", stage, 1),
        logged("EntryAbility#onForeground", "Ability.foreground"), logged("EntryAbility#onBackground", "Ability.background"),
    ], export="EntryAbility")
    return panda.finish()


def main(output, nested=False):
    config = {
        "app": {"bundleName": "org.example.arkperf" if nested else "org.example.arklife",
                "label": "Ark Nested Views" if nested else "Ark Lifecycle"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages", "mainElement": "EntryAbility",
                   "abilities": [{"name": "EntryAbility", "srcEntry": "./ets/entryability/EntryAbility.ets"}]},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index", "pages/DetailPage"]}))
        hap.writestr("ets/modules.abc", make_abc(nested))


if __name__ == "__main__":
    main(Path(sys.argv[1]))
