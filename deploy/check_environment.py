"""只读检查开发或 Compose 环境，不安装依赖，不读取业务数据和凭据。"""
import argparse
import json
import re
import subprocess
from pathlib import Path


def execute(command):
    try:
        result = subprocess.run(command, capture_output=True, text=True, timeout=10)
        # 失败输出可能含本机网络配置；只采纳成功结果。
        return result.stdout.strip() if result.returncode == 0 else None
    except (OSError, subprocess.TimeoutExpired):
        return None


def inspect_environment(root, mode, run=execute):
    results = []
    def add(name, ok, message):
        results.append({"name": name, "ok": bool(ok), "message": "已满足要求" if ok else message})
    if mode == "compose":
        version = run(["docker", "compose", "version", "--short"])
        help_text = run(["docker", "compose", "up", "--help"])
        add("Docker Compose", version and help_text and "--wait" in help_text,
            "需要支持 --wait 的 Docker Compose；参见 deploy/README.md")
        add("Docker 服务", run(["docker", "info", "--format", "{{.ServerVersion}}"]),
            "需要运行中的 Docker Desktop 或 Docker Engine")
        return results
    go = run(["go", "version"])
    for module in ("engine", "backend"):
        text = (root / module / "go.mod").read_text(encoding="utf-8")
        expected = re.search(r"^go\s+(\S+)", text, re.M).group(1)
        add("Go / " + module, go and re.search(r"\bgo" + re.escape(expected) + r"\b", go),
            f"需要 Go {expected}，请将其加入 PATH")
    manifest = json.loads((root / "frontend/package.json").read_text(encoding="utf-8"))
    node = run(["node", "--version"])
    minimum = int(re.search(r"\d+", manifest["engines"]["node"]).group())
    match = re.fullmatch(r"v(\d+)\.\d+\.\d+", node or "")
    add("Node.js", match and int(match.group(1)) >= minimum, f"需要 Node.js {minimum} 或更高版本")
    add("npm", run(["npm", "--version"]), "需要 npm；依赖安装使用 npm ci")
    lock = json.loads((root / "frontend/package-lock.json").read_text(encoding="utf-8"))
    for name in sorted(manifest.get("dependencies", {}) | manifest.get("devDependencies", {})):
        expected = lock["packages"].get("node_modules/" + name, {}).get("version")
        installed = root / "frontend/node_modules" / name / "package.json"
        try:
            actual = json.loads(installed.read_text(encoding="utf-8")).get("version")
        except (OSError, ValueError):
            actual = None
        add("npm / " + name, expected is not None and actual == expected,
            "依赖须符合锁文件；缺失或版本不符时在 frontend 执行 npm ci")
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mode", choices=("local", "compose"), default="local")
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args()
    try:
        results = inspect_environment(Path(__file__).resolve().parents[1], args.mode)
    except (OSError, ValueError, TypeError, KeyError, AttributeError):
        results = [{"name":"项目配置", "ok":False, "message":"无法读取依赖清单，请核对仓库完整性"}]
    if args.json:
        print(json.dumps(results, ensure_ascii=False, indent=2))
    else:
        for item in results:
            print(("通过" if item["ok"] else "失败") + " · " + item["name"] + "：" + item["message"])
    return 0 if all(item["ok"] for item in results) else 1


if __name__ == "__main__":
    raise SystemExit(main())
