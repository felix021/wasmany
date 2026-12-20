"""Check combined stdout and stderr from wasmany-cli -ui for standard Android views."""

import json
import re
import sys
from pathlib import Path


def visible_nodes(node):
    if node.get("visibility", 0) != 0:
        return
    yield node
    for child in node.get("children", []):
        yield from visible_nodes(child)


def check(log):
    failure = re.search(r"(?m)^(?:\[inflate\]|\[[^\]\n]+-exc\]|\[[^\n\]]+\] [^\n]*?exc:|panic:|fatal error:)", log)
    if failure:
        raise ValueError(failure.group())
    start = re.search(r'(?m)^\{\s*"root"\s*:', log)
    if not start:
        raise ValueError("missing UI snapshot")
    snapshot, _ = json.JSONDecoder().raw_decode(log, start.start())
    nodes = list(visible_nodes(snapshot.get("root") or {}))
    content = sum(
        any(node.get(k) for k in ("text", "hint", "srcImage"))
        or node.get("tag", "").endswith(("EditText", "WebView", "VideoView"))
        for node in nodes
    )
    if not content:
        raise ValueError("no visible text, input or media in the view tree")
    return len(nodes), content


if __name__ == "__main__":
    if len(sys.argv) < 2:
        sys.exit("usage: python3 check_android.py LOG [LOG ...]")
    failed = False
    for name in sys.argv[1:]:
        path = Path(name)
        try:
            visible, content = check(path.read_text(errors="replace"))
            print(f"{path.name}  visible={visible} content={content}")
        except (OSError, ValueError) as error:
            failed = True
            print(f"{path.name}  FAIL  {error}", file=sys.stderr)
    sys.exit(int(failed))
