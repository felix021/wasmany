"""Assemble an ArkUI Navigation Stage HAP with a retained editor component."""

import json
from pathlib import Path
import runpy
import sys
from zipfile import ZIP_STORED, ZipFile


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[2] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["LifecyclePanda"], ENCODER["LifeCode"]


class StackCode(Code):
    def get_stack(self):
        self.read("stack")
        self.save(7)

    def label_value(self, prefix):
        self.save(4)
        self.string(prefix)
        self.save(3)
        self.load(4)
        self.emit(0x0a, 0, 3)
        self.save(1)
        self.call("Text", "create", 1)


def make_abc():
    panda = Panda()

    def method(name, body, argc=0):
        c = StackCode(panda)
        body(c)
        c.emit(0x65)
        return name, argc, c.code

    def logged(name, text):
        return method(name, lambda c: c.log(text))

    editor_view = panda.view("Editor", {"initialRender": "Editor#initialRender",
                                        "aboutToBeDeleted": "Editor#aboutToBeDeleted"})
    root_view = panda.view("StackRoot", {"initialRender": "StackRoot#initialRender",
                                       "onPageHide": "StackRoot#onPageHide",
                                       "onPageShow": "StackRoot#onPageShow"})

    def root_main(c):
        c.emit(9, 2)
        c.view("ViewPU", editor_view)
        c.emit(0x3d, 0)
        c.view("ViewPU", root_view)
        c.emit(0x3d, 0x10)
        c.fn("factory")
        c.save(1)
        c.global_("registerNamedRoute")
        c.emit(0x2a, 0, 1)

    def factory(c):
        c.emit(0x3c, 0x10)
        c.save(0)
        c.emit(8, 0, 1, 0, 0x64)

    def root_init(c):
        c.emit(0x32, 0, 0, 0)
        c.global_("NavPathStack")
        c.save(0)
        c.emit(8, 0, 1, 0)
        c.write("stack")
        c.string("None")
        c.write("returned")
        c.emit(3)
        c.write("locked")
        c.call(10, "finalizeConstruction")

    def root_render(c):
        c.read("stack")
        c.save(1)
        c.call("Navigation", "create", 1)
        c.label("Navigation", "Navigation home", "title")
        c.read("returned")
        c.label_value("Last result: ")
        c.get_stack()
        c.call(7, "size")
        c.label_value("Depth: ")
        c.button("Open editor", "openFirst")
        c.fn("destination")
        c.save(1)
        c.call("Navigation", "navDestination", 1)
        c.call("Navigation", "pop")

    def push(label):
        def body(c):
            c.get_stack()
            c.string("Editor")
            c.save(1)
            c.emit(4)
            c.save(2)
            c.string(label)
            c.write("label", 2)
            c.fn("onPop")
            c.save(3)
            c.call(7, "pushPathByName", 1, 2, 3)
        return body

    def destination(c):
        c.load(11)
        c.save(4)
        c.string("Editor")
        c.emit(0x28, 0, 4)
        done = c.jump(0x50)
        c.call("NavDestination", "create")
        c.label("NavDestination", "Edit task", "title")
        for event, hook in (("onReady", "ready"), ("onShown", "shown"), ("onHidden", "hidden"),
                            ("onDisAppear", "disappear"), ("onBackPressed", "back")):
            c.fn(hook)
            c.save(1)
            c.call("NavDestination", event, 1)
        c.read("label", 12)
        c.label_value("Label: ")
        c.read("returned")
        c.label_value("Last result: ")
        c.get_stack()
        c.call(7, "size")
        c.label_value("Depth: ")
        c.integer(0)
        c.save(1)
        c.call(7, "getParamByIndex", 1)
        c.save(2)
        c.read("label", 2)
        c.label_value("First param: ")
        c.emit(0x3c, 0)
        c.save(2)
        c.load(10)
        c.save(3)
        c.load(12)
        c.save(4)
        c.emit(8, 0, 3, 2)
        c.save(1)
        c.call("ViewPU", "create", 1)
        c.button("Open another editor", "openSecond")
        c.button("Return result", "returnResult")
        c.button("Block system back", "lock")
        c.button("Allow system back", "unlock")
        c.button("Clear stack", "clear")
        c.call("NavDestination", "pop")
        c.close(done)

    def editor_init(c):
        c.emit(0x32, 0, 0, 0)
        c.string("New draft")
        c.write("draft")
        c.call(10, "finalizeConstruction")

    def editor_render(c):
        c.emit(4)
        c.save(1)
        c.string("Editor draft")
        c.write("placeholder", 1)
        c.read("draft")
        c.write("text", 1)
        c.call("TextInput", "create", 1)
        c.fn("onChange")
        c.save(1)
        c.call("TextInput", "onChange", 1)

    def on_change(c):
        c.load(11)
        c.write("draft")

    def return_result(c):
        c.get_stack()
        c.emit(4)
        c.save(1)
        c.string("Saved")
        c.write("message", 1)
        c.call(7, "pop", 1)
        c.save(2)
        c.read("name", 2)
        c.write("poppedName")

    def on_pop(c):
        c.log("Stack.pop")
        c.read("info", 11)
        c.save(2)
        c.read("name", 2)
        c.write("callbackName")
        c.read("result", 11)
        done = c.jump(0x50)
        c.issue("message", 0x42, 0)
        c.write("returned")
        c.close(done)

    def ready(c):
        c.log("Editor.ready")
        c.read("pathInfo", 11)
        c.save(2)
        c.read("name", 2)
        c.write("readyName")

    def back(c):
        c.log("Editor.back")
        c.read("locked")
        c.emit(0x64)

    def locked(value):
        def body(c):
            c.emit(2 if value else 3)
            c.write("locked")
        return body

    def clear(c):
        c.get_stack()
        c.call(7, "clear")

    panda.record("pages/Index", [
        method("func_main_0", root_main), method("factory", factory),
        method("StackRoot", root_init), method("StackRoot#initialRender", root_render),
        logged("StackRoot#onPageHide", "Index.hide"), logged("StackRoot#onPageShow", "Index.show"),
        method("Editor", editor_init, 2), method("Editor#initialRender", editor_render),
        logged("Editor#aboutToBeDeleted", "Editor.delete"), method("onChange", on_change, 1),
        method("destination", destination, 2), method("openFirst", push("First")),
        method("openSecond", push("Second")), method("returnResult", return_result),
        method("onPop", on_pop, 1), method("ready", ready, 1), logged("shown", "Editor.show"),
        logged("hidden", "Editor.hide"), logged("disappear", "Editor.disappear"),
        method("back", back), method("lock", locked(True)), method("unlock", locked(False)),
        method("clear", clear),
    ])
    return panda.finish()


def main(output):
    config = {
        "app": {"bundleName": "org.example.arkstack", "label": "Ark Stack"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:pages"},
    }
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())


if __name__ == "__main__":
    main(Path(sys.argv[1]))
