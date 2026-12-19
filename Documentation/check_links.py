"""校验仓库内的 Markdown 路径和标题链接，不访问外部网站。"""

import re
import subprocess
from pathlib import Path
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
LINK = re.compile(r"\[[^\]\n]*\]\(([^)\n]+)\)")
HEADING = re.compile(r"^ {0,3}#{1,6}\s+(.+)")


def references(doc):
    """收集项目使用的井号标题和行内链接，跳过围栏代码块。"""
    anchors = set()
    links = []
    fence = ""
    for number, line in enumerate(doc.read_text(encoding="utf-8").splitlines(), 1):
        stripped = line.lstrip()
        if fence:
            if stripped.startswith(fence) and not stripped.rstrip(fence[0] + " \t"):
                fence = ""
            continue
        if match := re.match(r"`{3,}|~{3,}", stripped):
            fence = match.group()
            continue
        if match := HEADING.match(line):
            title = match[1].strip().lower()
            base = re.sub(r"[^\w -]", "", title).replace(" ", "-")
            anchor = base
            suffix = 0
            while anchor in anchors:
                suffix += 1
                anchor = f"{base}-{suffix}"
            anchors.add(anchor)
        links.extend((number, href) for href in LINK.findall(line))
    return anchors, links


def check_links(root, docs):
    anchors = {}
    links = []
    for doc in docs:
        anchors[doc], refs = references(doc)
        links.extend((doc, number, href) for number, href in refs)
    failures = []
    checked = 0
    for doc, number, href in links:
        url = urlsplit(href)
        if url.scheme or url.netloc or not (url.path or url.fragment):
            continue
        target = (doc.parent / unquote(url.path)).resolve() if url.path else doc
        checked += 1
        if not target.is_relative_to(root) or not target.exists():
            failures.append(f"{doc.relative_to(root)}:{number} 路径无效 {href}")
        elif url.fragment and target in anchors and unquote(url.fragment) not in anchors[target]:
            failures.append(f"{doc.relative_to(root)}:{number} 章节不存在 {href}")
    return checked, failures


def main():
    files = subprocess.check_output(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.md"],
        cwd=ROOT,
    ).decode("utf-8").split("\0")
    # 尚未暂存的删除或改名会在索引中保留旧路径，仍指向旧文件的链接由下方统一报告。
    docs = [
        ROOT / name for name in files
        if name and not name.startswith("Documentation/CourseMaterials/") and (ROOT / name).is_file()
    ]
    checked, failures = check_links(ROOT, docs)
    if failures:
        raise SystemExit("仓库链接失效\n" + "\n".join(failures))
    print(f"检查 {len(docs)} 份 Markdown 的 {checked} 个本地链接，路径和章节均有效")


if __name__ == "__main__":
    main()
