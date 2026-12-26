"""用 Python 标准库验收实验室值班表，失败返回 1。"""

import re
from html.parser import HTMLParser
from pathlib import Path


class Roster(HTMLParser):
    def __init__(self):
        super().__init__()
        self.lang = self.mobile = self.external = False
        self.rows, self.text = [], []
        self.cell = self.body = self.style = False

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "html":
            self.lang = a.get("lang") == "zh-CN"
        if tag == "meta" and a.get("name") == "viewport":
            self.mobile = "width=device-width" in (a.get("content") or "")
        if tag in {"script", "link", "img", "iframe", "object", "embed"}:
            self.external = True
        if tag in {"body", "style"}:
            setattr(self, tag, True)
        if tag == "tr":
            self.rows.append([])
        if tag in {"td", "th"} and self.rows:
            self.rows[-1].append("")
            self.cell = True

    def handle_data(self, data):
        if self.body and not self.style:
            self.text.append(data)
        if self.cell:
            self.rows[-1][-1] += data.strip()

    def handle_endtag(self, tag):
        if tag in {"body", "style"}:
            setattr(self, tag, False)
        if tag in {"td", "th", "tr"}:
            self.cell = False


def check(ok, label):
    print("[2453358]", "PASS" if ok else "FAIL", label)
    if not ok:
        errors.append(label)


errors = []
file = Path(__file__).with_name("schedule.html")
html = file.read_text(encoding="utf-8") if file.is_file() else ""
page = Roster()
page.feed(html)
page.close()
text = "".join(page.text)
rows = page.rows
check(bool(html) and not page.external and not re.search(
    r"@import|url\s*\(|\s(?:src|href)\s*=", html, re.I), "离线单文件")
check(page.lang and page.mobile, "简体中文与移动视口")
check("童文景" in text and "2453358" in text, "正文署名")
shape = len(rows) == 5 and all(len(row) == 6 for row in rows)
check(shape and rows[0] == "时段 周一 周二 周三 周四 周五".split()
      and [r[0] for r in rows[1:]] == "早班 午班 晚班 夜班".split(),
      "五行六列，日期和班次齐全")
staff = {"小李", "小王", "小陈", "小林"}
check(shape and all({r[d] for r in rows[1:]} == staff
                    for d in range(1, 6)), "每天四人各值一班")
conflicts = []
if shape:
    for d in range(1, 5):
        if rows[4][d] == rows[1][d + 1]:
            conflicts.append(f"{rows[4][d]} {rows[0][d]}夜接{rows[0][d+1]}早")
check(shape and not conflicts, "夜班与次日早班错开 " + "、".join(conflicts))
raise SystemExit(int(bool(errors)))
