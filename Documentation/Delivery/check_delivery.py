"""校验课程交付证据路径，并生成可复查的 D01—D10 索引。"""
import argparse
import json
import os
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DIRECTORY = ROOT / "Documentation" / "Delivery"
STATUS = {"available": "已有证据", "partial": "部分就绪", "pending": "待真人补充"}


def render(manifest, root=ROOT):
    items = manifest["items"]
    ids = [item["id"] for item in items]
    if len(ids) != 10 or set(ids) != {f"D{i:02}" for i in range(1, 11)}:
        raise ValueError("交付编号必须恰好为 D01—D10，不能缺项或重复")
    lines = [
        "# 课程交付证据索引", "",
        f"关联 #28。核对日期：{manifest['checked_on']}；源码基线：`{manifest['source_commit']}`。", "",
        "本索引按项目计划书第 7.2 节组织 D01—D10。已有证据表示文件可以查阅，"
        "不表示内容已经正式验收；部分就绪和待真人补充均保留具体缺口。"
        "自动校验不访问 GitHub、不验证外部链接或批准，也不重跑产品测试。", "",
        "## 交付物与缺口", "",
        "| 编号 | 交付物 / 计划主责 | 状态 | 本地证据 | 尚待完成 |",
        "| --- | --- | --- | --- | --- |",
    ]
    for item in sorted(items, key=lambda entry: entry["id"]):
        if item["status"] not in STATUS or not item["evidence"]:
            raise ValueError(f"{item['id']} 状态或证据列表无效")
        if item["status"] != "available" and (
            not isinstance(item["gaps"], list)
            or not item["gaps"]
            or any(not isinstance(gap, str) or not gap.strip() for gap in item["gaps"])
        ):
            raise ValueError(f"{item['id']} 必须列出非空白的未完成事项")
        links = []
        for name in item["evidence"]:
            path = (root / name).resolve()
            if not path.is_relative_to(root.resolve()) or not path.is_file():
                raise ValueError(f"{item['id']} 证据不存在或越出仓库：{name}")
            target = Path(os.path.relpath(path, root / "Documentation" / "Delivery")).as_posix()
            links.append(f"[{path.name}]({target})")
        lines.append(f"| {item['id']} | {item['title']} / {item['owner']} | {STATUS[item['status']]} | "
                     + "、".join(links) + " | " + "；".join(item["gaps"]) + " |")
    lines += ["", "## 更新和复核", "",
              "修改 `manifest.json` 后在仓库根目录执行：", "", "```sh",
              "python3 Documentation/Delivery/check_delivery.py --write",
              "python3 Documentation/Delivery/check_delivery.py", "```", "",
              "清单必须包含唯一的十项交付物、有效状态及实际存在的仓库内文件。"
              "默认检查同时确认此索引与清单同步；失败返回非零状态。", "",
              "每轮发布前重新核对源码、PR、CI、Release、测试环境及剩余风险。"
              "真人主讲、互评、评审、排练和放行只能在实际发生后填写。"
              "示例软件的公开版本与附件以 [GitHub Releases](https://github.com/Double-Cloth/NetSentinel/releases) 为准，课程验收在 #28 单独跟踪。", "",
              "本轮 Codex 读取实际文件及 GitHub 记录生成索引。各源报告的环境、"
              "日期、测量范围和未完成项仍以原报告为准，不能把历史测试记作本轮执行。", ""]
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="根据清单更新索引")
    args = parser.parse_args()
    try:
        manifest = json.loads((DIRECTORY / "manifest.json").read_text(encoding="utf-8"))
        expected = render(manifest)
        index = DIRECTORY / "README.md"
        if args.write:
            index.write_text(expected, encoding="utf-8")
        elif index.read_text(encoding="utf-8") != expected:
            raise ValueError("索引与清单不同步，请运行 --write 并检查差异")
    except (ValueError, KeyError, TypeError, OSError) as error:
        parser.exit(1, f"交付校验失败：{error}\n")
    print("D01—D10 结构、本地证据及索引同步校验通过；不代表验收或人工批准。")


if __name__ == "__main__":
    main()
