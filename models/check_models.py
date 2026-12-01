"""校验第12周分析模型与需求追溯，仅使用 Python 标准库。"""

import re
import sys
import xml.etree.ElementTree as ET
from collections import Counter
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
MODELS = ROOT / "models"


def check_models():
    errors = []
    class_source = (MODELS / "analysis-classes.puml").read_text(encoding="utf-8")
    definitions = re.findall(r"^\s*class (\w+)\s*\{([^}]+)\}", class_source, re.M)
    classes = {name for name, _ in definitions}
    declarations = re.findall(r"^\s*class (\w+)\b", class_source, re.M)
    if len(classes) < 15 or Counter(declarations) != Counter(classes):
        errors.append("类图须包含至少15个不重复、带属性及操作的分析类")
    for name, body in definitions:
        if not re.search(r"^\s*\w+\s*:\s*\w+", body, re.M):
            errors.append(f"{name} 缺少核心属性")
        if not re.search(r"^\s*\w+\([^\n]*\)", body, re.M):
            errors.append(f"{name} 缺少职责操作")

    crc = (MODELS / "crc.md").read_text(encoding="utf-8")
    cards = re.findall(r"^\| ([A-Za-z][A-Za-z0-9]*) \|", crc, re.M)
    if Counter(cards) != Counter(classes):
        errors.append("CRC 卡与分析类定义须一一对应")

    # 检查现有图源的配套产物，不以 XML 有效代替 PlantUML 渲染校验。
    sources = list(MODELS.glob("*.puml"))
    required_sources = {
        "analysis-classes", "activity-import", "activity-analysis",
        "activity-disposition", "state-task", "state-alert",
        "sequence-automatic-analysis", "sequence-manual-analysis",
        "use-cases", "deployment-v01",
    }
    missing_sources = required_sources - {source.stem for source in sources}
    if missing_sources:
        errors.append(f"缺少必需模型：{', '.join(sorted(missing_sources))}")
    for source in sources:
        text = source.read_text(encoding="utf-8")
        if text.count("@startuml") != 1 or text.count("@enduml") != 1:
            errors.append(f"{source.name} 须包含一组 PlantUML 起止标记")
        try:
            svg = ET.parse(source.with_suffix(".svg")).getroot()
            if svg.tag != "{http://www.w3.org/2000/svg}svg":
                errors.append(f"{source.stem}.svg 不是 SVG 文档")
        except (OSError, ET.ParseError) as error:
            errors.append(f"{source.stem}.svg 缺失或无法读取：{error}")

    expected_states = {
        "state-task": {"queued", "running", "committing", "succeeded", "failed"},
        "state-alert": {"open", "acknowledged", "closed", "false_positive"},
    }
    required_transitions = {
        "state-task": {
            ("[*]", "queued"), ("queued", "running"), ("queued", "failed"),
            ("running", "committing"), ("running", "failed"),
            ("committing", "succeeded"), ("committing", "failed"),
            ("failed", "[*]"), ("succeeded", "[*]"),
        },
        "state-alert": {
            ("[*]", "open"), ("open", "acknowledged"),
            ("acknowledged", "closed"), ("acknowledged", "false_positive"),
            ("acknowledged", "acknowledged"),
        },
    }
    for name, expected in expected_states.items():
        source = (MODELS / f"{name}.puml").read_text(encoding="utf-8")
        transitions = re.findall(r"^(\w+|\[\*\]) --> (\w+|\[\*\])", source, re.M)
        states = {state for pair in transitions for state in pair} - {"[*]"}
        if states != expected:
            errors.append(f"{name} 的状态集合与需求规约不一致")
        if set(transitions) != required_transitions[name]:
            errors.append(f"{name} 缺少关键转换或包含不允许的终态转换")
        for line in source.splitlines():
            label = line.replace(r"\n", " ")
            if re.match(r"^\w+ --> \w+", line) and not re.search(r": .+\[.+\]\s*/\s*.+", label):
                errors.append(f"{name} 的业务转换须标明事件、守卫与动作：{line}")

    manual_source = MODELS / "sequence-manual-analysis.puml"
    if manual_source.is_file():
        source = manual_source.read_text(encoding="utf-8")
        participants = set(re.findall(
            r'^(?:participant|database)\s+(?:"[^"]+"\s+as\s+)?(\w+)\s*$', source, re.M
        ))
        if not {"Web", "API", "Worker", "Engine", "Repository", "Outbox"} <= participants:
            errors.append("UC-13 手动顺序图缺少必要参与者")
        if not all(token in source for token in (
            "UC-13", "CSRF", "Idempotency-Key", "IDEMPOTENCY_CONFLICT", "COMMIT", "ROLLBACK"
        )):
            errors.append("UC-13 手动顺序图缺少权限、幂等或事务异常路径标记")

    matrix = ROOT / "Documentation/Requirements/追溯矩阵_v0.md"
    lines = matrix.read_text(encoding="utf-8").splitlines()
    header = next(line for line in lines if line.startswith("| 需求 |"))
    columns = [cell.strip() for cell in header.strip("|").split("|")]
    model_column = columns.index("分析模型元素")
    expected_requirements = {
        **{f"FR-{i:02}": f"UC-{i:02}" for i in range(1, 23)},
        "NFR-01": "UC-23", "NFR-02": "UC-24",
    }
    required_behaviors = {
        "FR-04": {"activity-import", "sequence-automatic-analysis"},
        "FR-13": {
            "activity-analysis", "sequence-automatic-analysis", "sequence-manual-analysis", "state-task"
        },
        "FR-19": {"activity-disposition", "state-alert"},
    }
    seen = []
    for line in lines:
        if not line.startswith(("| FR-", "| NFR-")):
            continue
        cells = [cell.strip() for cell in line.strip("|").split("|")]
        requirement = cells[0]
        seen.append(requirement)
        if len(cells) != len(columns):
            errors.append(f"{requirement} 的表格列数错误")
            continue
        if cells[1] != expected_requirements.get(requirement):
            errors.append(f"{requirement} 的用例编号不匹配")
        cell = cells[model_column]
        references = re.findall(r"`(\w+)`", cell)
        if not references or not set(references) <= classes:
            errors.append(f"{requirement} 缺少分析类或引用不存在的类")
        links = re.findall(r"\]\(([^)]+\.puml)\)", cell)
        if "../../models/analysis-classes.puml" not in links:
            errors.append(f"{requirement} 缺少类图引用")
        if not required_behaviors.get(requirement, set()) <= {Path(link).stem for link in links}:
            errors.append(f"{requirement} 缺少细化用例对应的行为模型")
        for link in links:
            if not (matrix.parent / link).is_file():
                errors.append(f"{requirement} 引用不存在的模型：{link}")
    if Counter(seen) != Counter(expected_requirements.keys()):
        errors.append("追溯矩阵须恰好覆盖24条不重复需求")

    use_cases = (MODELS / "use-cases.puml").read_text(encoding="utf-8")
    if not set(expected_requirements.values()) <= set(re.findall(r"UC-\d{2}", use_cases)):
        errors.append("用例图缺少需求对应的功能用例或质量场景")
    return errors, len(classes), len(seen), len(sources)


if __name__ == "__main__":
    try:
        errors, class_count, requirement_count, source_count = check_models()
    except (OSError, ValueError, StopIteration) as error:
        sys.exit(f"模型文件或追溯表结构错误：{error}")
    if errors:
        sys.exit("\n".join(errors))
    print(f"模型校验通过：{class_count}个分析类及CRC、{requirement_count}条需求、{source_count}组图源/SVG")
