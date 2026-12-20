"""Build the lifecycle example with a distinct custom parent for each keyed row."""

from pathlib import Path
import runpy
import sys

source = Path(__file__).resolve().parents[1] / "arklife" / "build_hap.py"
runpy.run_path(str(source))["main"](Path(sys.argv[1]), nested=True)
