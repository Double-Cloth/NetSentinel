"""校验项目 Markdown 的相对路径。保留原始课程材料，不访问外部网站。"""

import re
import subprocess
from pathlib import Path
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
LINK = re.compile(r"\[[^\]\n]*\]\(([^)\n]+)\)")


def main():
    files = subprocess.check_output(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.md"],
        cwd=ROOT,
    ).decode("utf-8").split("\0")
    docs = [ROOT / name for name in files if name and not name.startswith("Documentation/Requirement/")]
    failures = []
    checked = 0
    for doc in docs:
        fenced = False
        for number, line in enumerate(doc.read_text(encoding="utf-8").splitlines(), 1):
            if line.lstrip().startswith(("```", "~~~")):
                fenced = not fenced
                continue
            if fenced:
                continue
            for href in LINK.findall(line):
                url = urlsplit(href)
                if url.scheme or url.netloc or not url.path:
                    continue
                target = (doc.parent / unquote(url.path)).resolve()
                checked += 1
                if not target.is_relative_to(ROOT) or not target.exists():
                    failures.append(f"{doc.relative_to(ROOT)}:{number} {href}")
    if failures:
        raise SystemExit("仓库链接失效\n" + "\n".join(failures))
    print(f"检查 {len(docs)} 份 Markdown 的 {checked} 个本地路径，全部存在")


if __name__ == "__main__":
    main()
