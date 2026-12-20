"""Assemble a three-page Stage HAP with compiled ArkUI navigation callbacks."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[2] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["LifecyclePanda"], ENCODER["LifeCode"]


class NavCode(Code):
    def router(self):
        self.call(10, "getUIContext")
        self.save(7)
        self.call(7, "getRouter")
        self.save(7)

    def options(self, url, message):
        self.emit(4)
        self.save(1)
        self.string(url)
        self.write("url", 1)
        self.params(message, 2)
        self.load(2)
        self.write("params", 1)

    def params(self, message, register):
        self.emit(4)
        self.save(register)
        self.string(message)
        self.write("message", register)

    def output(self, prefix):
        self.save(4)
        self.string(prefix)
        self.save(3)
        self.load(4)
        self.emit(0x0a, 0, 3)
        self.save(1)
        self.call("Text", "create", 1)

    def input(self, label, field, change):
        self.emit(4)
        self.save(1)
        self.string(label)
        self.write("placeholder", 1)
        self.read(field)
        self.write("text", 1)
        self.call("TextInput", "create", 1)
        self.fn(change)
        self.save(1)
        self.call("TextInput", "onChange", 1)


def make_abc():
    panda = Panda()

    def method(name, body, argc=0):
        c = NavCode(panda)
        body(c)
        c.emit(0x65)
        return name, argc, c.code

    def logged(name, event):
        return method(name, lambda c: c.log(event))

    def factory(c):
        c.emit(0x3c, 0)
        c.save(0)
        c.emit(8, 0, 1, 0, 0x64)

    def new_view(c, view, factory_name):
        c.emit(9, 1)
        c.view("ViewPU", view)
        c.emit(0x3d, 0)
        c.fn(factory_name)
        c.save(1)
        c.global_("registerNamedRoute")
        c.emit(0x2a, 0, 1)

    def init(c, draft):
        c.emit(0x32, 0, 0, 0)
        c.integer(0)
        c.write("shows")
        c.string(draft)
        c.write("draft")
        c.call(10, "finalizeConstruction")

    def show(c, title):
        c.log(title + ".show")
        c.read("shows")
        c.emit(0x21, 0)
        c.write("shows")

    def hide(c, title):
        c.string(title + ".hide: ")
        c.save(4)
        c.read("draft")
        c.emit(0x0a, 0, 4)
        c.save(3)
        c.imp(1, 7)
        c.integer(0)
        c.save(1)
        c.string("ArkNavigation")
        c.save(2)
        c.call(7, "info", 1, 2, 3)
        if title == "Detail":
            c.read("draft")
            c.save(4)
            c.string("clear on hide")
            c.emit(0x28, 0, 4)
            done = c.jump(0x50)
            c.router()
            c.call(7, "clear")
            c.close(done)

    def render(c, title, buttons, editable):
        c.call("Column", "create")
        c.label("Text", title)
        c.read("shows")
        c.output(title + " shown: ")
        c.router()
        c.call(7, "getLength")
        c.output("Depth: ")
        c.call(7, "getState")
        c.save(2)
        c.read("name", 2)
        c.output("Route: ")
        c.integer(1)
        c.save(1)
        c.call(7, "getStateByIndex", 1)
        c.save(2)
        c.read("name", 2)
        c.output("First route: ")
        c.string("/pages/DetailPage")
        c.save(1)
        c.call(7, "getStateByUrl", 1)
        c.save(2)
        c.read("length", 2)
        c.output("Matching details: ")
        c.call(7, "getParams")
        missing = c.jump(0x50)
        c.issue("message", 0x42, 0)
        done = c.jump(0x4e)
        c.close(missing)
        c.string("none")
        c.close(done)
        c.output("Argument: ")
        if editable:
            c.input(title + " draft", "draft", buttons[0][1] + "_edit")
        for label, handler, _ in buttons:
            c.button(label, handler)
        if title == "Review":
            c.read("depthAfterClear")
            c.output("Depth after clear: ")
        c.call("Column", "pop")

    def navigate(op, where, message):
        def call(c):
            c.router()
            c.options(where, message)
            c.call(7, op, 1)
        return call

    def back(c):
        c.router()
        c.call(7, "back")

    def back_home(c):
        c.router()
        c.integer(1)
        c.save(1)
        c.params("saved", 2)
        c.call(7, "back", 1, 2)

    def clear(c):
        c.router()
        c.call(7, "clear")
        c.call(7, "getLength")
        c.write("depthAfterClear")

    def edit(c):
        c.load(11)
        c.write("draft")

    def intercept(c, title):
        c.log(title + ".back")
        c.read("draft")
        c.save(4)
        c.string("blocked")
        c.emit(0x28, 0, 4, 0x64)

    pages = [
        ("Index", "Home", "Home draft", [
            ("Open details", "openDetail", navigate("pushUrl", "pages/DetailPage", "first")),
        ]),
        ("DetailPage", "Detail", "New draft", [
            ("Open another detail", "openAgain", navigate("pushUrl", "pages/DetailPage", "second")),
            ("Open review", "openReview", navigate("pushUrl", "pages/ReviewPage", "to review")),
            ("Close detail", "closeDetail", back),
            ("Back home", "backHome", back_home),
        ]),
        ("ReviewPage", "Review", "", [
            ("Back to detail", "returnReview", navigate("back", "/pages/DetailPage", "reviewed")),
            ("Replace with detail", "replaceReview", navigate("replaceUrl", "pages/DetailPage", "replaced")),
            ("Clear history", "clearReview", clear),
        ]),
    ]
    for page, title, draft, buttons in pages:
        root = title + "Root"
        factory_name = title + "Factory"
        hooks = {
            "initialRender": lambda c: render(c, title, buttons, bool(draft)),
            "aboutToAppear": lambda c: c.log(title + ".appear"),
            "onPageShow": lambda c: show(c, title),
            "onPageHide": lambda c: hide(c, title),
            "aboutToDisappear": lambda c: c.log(title + ".disappear"),
            "aboutToBeDeleted": lambda c: c.log(title + ".delete"),
            "onBackPress": lambda c: intercept(c, title),
        }
        view = panda.view(root, {name: root + "#" + name for name in hooks})
        record = [
            method("func_main_0", lambda c: new_view(c, view, factory_name)),
            method(factory_name, factory),
            method(root, lambda c: init(c, draft)),
        ]
        record += [method(root + "#" + name, hook) for name, hook in hooks.items()]
        record += [method(handler, handler_body) for _, handler, handler_body in buttons]
        if draft:
            record.append(method(buttons[0][1] + "_edit", edit, 1))
        panda.record("pages/" + page, record)

    ability = panda.view("EntryAbility", {
        hook: "EntryAbility#" + hook for hook in ("onWindowStageCreate", "onBackground", "onForeground")
    })

    def ability_main(c):
        c.view("UIAbility", ability)
        c.emit(0x7c, 0)

    def stage(c):
        c.string("pages/Index")
        c.save(1)
        c.call(11, "loadContent", 1)

    panda.record("ets/entryability/EntryAbility", [
        method("func_main_0", ability_main),
        method("EntryAbility", lambda c: c.emit(0x32, 0, 0, 0)),
        method("EntryAbility#onWindowStageCreate", stage, 1),
        logged("EntryAbility#onBackground", "Ability.background"),
        logged("EntryAbility#onForeground", "Ability.foreground"),
    ], export="EntryAbility")
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.arknavigation", "label": "Ark Navigation"},
        "module": {
            "name": "entry", "type": "entry", "pages": "$profile:pages", "mainElement": "EntryAbility",
            "abilities": [{"name": "EntryAbility", "srcEntry": "./ets/entryability/EntryAbility.ets"}],
        },
    }
    pages = ["pages/Index", "pages/DetailPage", "pages/ReviewPage"]
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": pages}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
