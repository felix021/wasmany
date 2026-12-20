"""Add the controller's view outlet to the licensed, compiled ActionCell nib."""

import hashlib
from pathlib import Path
import struct
import sys

original, output = map(Path, sys.argv[1:])
data = original.read_bytes()
assert hashlib.sha256(data).hexdigest() == "01106ec7c22d9ee516781b43c30c216f60fef3d4c98bf2702b4439245aa72377"

records = list(struct.iter_unpack("<II", data[18:50]))
offsets = [offset for _, offset in records] + [len(data)]
tables = [data[a:b] for a, b in zip(offsets, offsets[1:])]
object_count, key_count, value_count, class_count = (n for n, _ in records)


def vint(n):
    encoded = bytearray()
    while n >= 128:
        encoded.append(n & 127)
        n >>= 7
    encoded.append(128 | n)
    return bytes(encoded)


def read_vint(it):
    n = 0
    for shift in range(0, 35, 7):
        byte = next(it)
        n |= (byte & 127) << shift
        if byte & 128:
            return n
    raise ValueError("invalid nib integer")


stream = iter(tables[0])
objects = [tuple(read_vint(stream) for _ in range(3)) for _ in range(object_count)]
stream = iter(tables[1])
keys = [bytes(next(stream) for _ in range(read_vint(stream))).decode() for _ in range(key_count)]


def ref(key, index):
    return vint(keys.index(key)) + b"\x0a" + struct.pack("<I", index)


# In this pinned archive 2 is IBFilesOwner, 6 is the compiled root cell,
# 42 is the connection array, and 43, 45, and 47 are its existing outlets.
connections, outlet_names = 42, (43, 45, 47)
outlet, name = object_count, object_count + 1
objects[connections] = (objects[connections][0], value_count, 5)
objects.extend([(objects[outlet_names[0]][0], value_count + 5, 3), (objects[3][0], value_count + 8, 1)])
tables[0] = b"".join(vint(part) for entry in objects for part in entry)
tables[2] += (vint(keys.index("NSInlinedValue")) + b"\x05"
              + b"".join(ref("UINibEncoderEmptyKey", i) for i in (*outlet_names, outlet))
              + ref("UILabel", name) + ref("UISource", 2) + ref("UIDestination", 6)
              + vint(keys.index("NS.bytes")) + b"\x08" + vint(4) + b"view")

header = bytearray(data[:18])
offset = 50
for count, table in zip((len(objects), key_count, value_count + 9, class_count), tables):
    header += struct.pack("<II", count, offset)
    offset += len(table)
output.write_bytes(bytes(header) + b"".join(tables))
