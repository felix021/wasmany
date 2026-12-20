"""Package the HiLog SDK sample."""

from pathlib import Path
import runpy
import sys

build = runpy.run_path(str(Path(__file__).resolve().parents[1] / "nativeprobe.py"))["build"]
build("hilog", "Native HiLog", *sys.argv[1:])
