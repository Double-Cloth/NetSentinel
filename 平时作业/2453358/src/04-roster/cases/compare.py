"""对照原表检查仅对调周二早、午班的要求。"""

import re
from pathlib import Path


def cells(file):
    values = re.findall(r"<td>([^<]*)</td>", file.read_text(encoding="utf-8"))
    if len(values) != 20:
        raise SystemExit(f"[2453358] FAIL {file.name} 应有 20 个排班单元格")
    return values


folder = Path(__file__).parent
before = cells(folder / "overnight.html")
expected = before.copy()
expected[1], expected[6] = expected[6], expected[1]
for path, target in [(folder / "agent-first.html", 16), (folder.parent / "schedule.html", 2)]:
    after = cells(path)
    count = sum(a != b for a, b in zip(before, after))
    print(f"[2453358] {path.name} 改动 {count} 格")
    if count != target or (target == 2 and after != expected):
        print("[2453358] FAIL 与预期改动不符")
        raise SystemExit(1)
print("[2453358] PASS 最终排班仅对调周二早班和午班")
