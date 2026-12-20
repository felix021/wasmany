"""Pack an ABC XComponent and SDK ARM64 image decoder probe."""

import base64
import json
from pathlib import Path
import runpy
import struct
import sys
from zipfile import ZIP_STORED, ZipFile
import zlib


ENCODER = runpy.run_path(str(Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"))
Panda, Code = ENCODER["ENCODER"]["Panda"], ENCODER["LifeCode"]


def make_abc():
    panda = Panda()

    def method(name, body, argc=0):
        c = Code(panda)
        body(c)
        c.emit(0x65)
        return name, argc, c.code

    def init(c):
        c.emit(2)
        c.write("visible")
        c.integer(0)
        c.write("state")

    def render(c):
        c.call("Column", "create")
        c.string("PixelMap state: ")
        c.save(1)
        c.read("state")
        c.emit(0x0a, 0, 1)
        c.save(1)
        c.call("Text", "create", 1)
        c.read("visible")
        off = c.jump(0x50)
        c.emit(4)
        c.save(1)
        for key, value in [("id", "viewer"), ("type", "surface"), ("libraryname", "pixelmap_demo")]:
            c.string(value)
            c.write(key, 1)
        c.call("XComponent", "create", 1)
        c.integer(96)
        c.save(1)
        c.call("XComponent", "width", 1)
        c.integer(64)
        c.save(1)
        c.call("XComponent", "height", 1)
        c.fn("load")
        c.save(1)
        c.call("XComponent", "onLoad", 1)
        c.call("XComponent", "pop")
        c.button("Show JPEG", "jpeg")
        c.close(off)
        c.button("Toggle surface", "toggle")
        c.button("Read PixelMap state", "read")
        c.call("Column", "pop")

    def manager(c):
        c.global_("getContext")
        c.emit(0x2a, 0, 10)
        c.issue("resourceManager", 0x42, 0)
        c.save(1)

    def load(c):
        manager(c)
        c.load(11)
        c.save(6)
        c.call(6, "png", 1)
        c.write("state")

    def jpeg(c):
        manager(c)
        c.imp(0, 6)
        c.call(6, "jpeg", 1)
        c.write("state")

    def read(c):
        c.imp(0, 6)
        c.call(6, "state")
        c.write("state")

    def toggle(c):
        c.read("visible")
        c.emit(0x24)
        c.write("visible")

    panda.add_page("Index", [
        method("func_main_0", init), method("initialRender", render), method("load", load, 1),
        method("jpeg", jpeg), method("read", read), method("toggle", toggle),
    ], imports=[("@app:org.example.nativepixelmap/entry/pixelmap_demo", "image", "default")])
    return panda.finish()


def png(width, height, scanlines):
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

    header = struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(scanlines)) + chunk(b"IEND", b"")


def main(library, output):
    config = {
        "app": {"bundleName": "org.example.nativepixelmap", "label": "Native PixelMap"},
        "module": {"name": "entry", "type": "entry", "pages": "$profile:main_pages"},
    }
    blue, red = bytes([32, 93, 166, 255]), bytes([255, 0, 0, 128])
    rows = b"".join(b"\0" + (blue * 4 + red * 12 + blue * 80 if 10 <= y < 18 else blue * 96)
                    for y in range(64))
    with ZipFile(output, "w", ZIP_STORED) as hap:
        hap.writestr("module.json", json.dumps(config))
        hap.writestr("resources/base/profile/main_pages.json", json.dumps({"src": ["pages/Index"]}))
        hap.writestr("ets/modules.abc", make_abc())
        hap.writestr("resources/rawfile/image.png", png(96, 64, rows))
        hap.writestr("resources/rawfile/image.jpg", base64.b64decode(JPEG))
        hap.writestr("resources/rawfile/oversize.png", png(100000, 100000, b""))
        hap.write(library, "libs/arm64-v8a/libpixelmap_demo.so")


# A 96×64 test JPEG of one RGB color (42, 179, 94), encoded with quality 95.
JPEG = (
    "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAIBAQEBAQIBAQECAgICAgQDAgICAgUEBAMEBgUGBgYFBgYGBwkIBgcJBwYGCAsI"
    "CQoKCgoKBggLDAsKDAkKCgr/2wBDAQICAgICAgUDAwUKBwYHCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoK"
    "CgoKCgoKCgoKCgoKCgr/wAARCABAAGADASIAAhEBAxEB/8QAHwAAAQUBAQEBAQEAAAAAAAAAAAECAwQFBgcICQoL/8QAtRAA"
    "AgEDAwIEAwUFBAQAAAF9AQIDAAQRBRIhMUEGE1FhByJxFDKBkaEII0KxwRVS0fAkM2JyggkKFhcYGRolJicoKSo0NTY3ODk6"
    "Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXG"
    "x8jJytLT1NXW19jZ2uHi4+Tl5ufo6erx8vP09fb3+Pn6/8QAHwEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoL/8QAtREA"
    "AgECBAQDBAcFBAQAAQJ3AAECAxEEBSExBhJBUQdhcRMiMoEIFEKRobHBCSMzUvAVYnLRChYkNOEl8RcYGRomJygpKjU2Nzg5"
    "OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6goOEhYaHiImKkpOUlZaXmJmaoqOkpaanqKmqsrO0tba3uLm6wsPE"
    "xcbHyMnK0tPU1dbX2Nna4uPk5ebn6Onq8vP09fb3+Pn6/9oADAMBAAIRAxEAPwAooor8zP4HCiiigAooooAKKKKACiiigAoo"
    "ooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigAooooAKKKKACiiigAoo"
    "ooA//9k="
)

if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
