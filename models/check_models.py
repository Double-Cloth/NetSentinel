"""校验分析模型、追溯矩阵、概要设计图和部署图，仅使用 Python 标准库。"""

import re
import sqlite3
import sys
import xml.etree.ElementTree as ET
from collections import Counter, defaultdict
from contextlib import closing
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
MODELS = ROOT / "models"


def check_er():
    """用空库执行真实迁移，核对各图的本区实体及键列。跨图引用不重复定义。"""
    errors = []
    entities = {}
    for source in MODELS.glob("er-*.puml"):
        for name, body in re.findall(r"^entity (\w+) \{([^}]+)\}", source.read_text(encoding="utf-8"), re.M):
            if name in entities:
                errors.append(f"ER 图重复定义 {name}")
            entities[name] = body

    with closing(sqlite3.connect(":memory:")) as db:
        db.execute("PRAGMA foreign_keys = ON")
        for migration in sorted((ROOT / "backend/migrations").glob("*.sql")):
            db.executescript(migration.read_text(encoding="utf-8"))
        tables = {row[0] for row in db.execute(
            "SELECT name FROM sqlite_master WHERE type='table' AND name NOT GLOB 'sqlite_*'"
        )}
        # schema_migrations 由仓储在 SQL 文件之外创建，只核对其图中声明。
        for name in sorted((tables | {"schema_migrations"}) ^ entities.keys()):
            errors.append(f"ER 图与迁移的表清单不一致：{name}")
        for name in sorted(tables & entities.keys()):
            pk = tuple(row[0] for row in db.execute(
                "SELECT name FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk", (name,)
            ))
            foreign = defaultdict(list)
            for group, col in db.execute(
                'SELECT id, "from" FROM pragma_foreign_key_list(?) ORDER BY id, seq', (name,)
            ):
                foreign[group].append(col)
            expected = Counter([("PK", pk)])
            expected.update(("FK", tuple(cols)) for cols in foreign.values())
            for (index,) in db.execute(
                """SELECT name FROM pragma_index_list(?) WHERE "unique" AND origin != 'pk' AND NOT partial""",
                (name,),
            ):
                cols = db.execute("SELECT name FROM pragma_index_info(?) ORDER BY seqno", (index,))
                expected["UK", tuple(row[0] for row in cols)] += 1

            actual = Counter()
            for line in entities[name].splitlines():
                match = re.fullmatch(r"([PFU]K(?:, [PFU]K)*)\s+(.+)", line.strip())
                if match:
                    cols = tuple(match[2].split(" = ")[0].split(", "))
                    actual.update((kind, cols) for kind in match[1].split(", "))
            if actual != expected:
                errors.append(f"{name} 键列不一致，缺少 {list(expected - actual)}，多出 {list(actual - expected)}")
    return errors


def check_models():
    errors = check_er()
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
        "use-cases", "deployment-v01", "deployment-v1",
        "architecture-v1", "er-identity", "er-collection", "er-analysis", "er-alerts",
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

    matrix = ROOT / "Documentation/Requirements/追溯矩阵_v1.md"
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
    for document in (
        matrix.parent / "SRS_v1.0.md",
        ROOT / "Documentation/Testing/第16周测试用例库与回归.md",
    ):
        content = document.read_text(encoding="utf-8")
        pairs = re.findall(r"^\| ((?:FR|NFR)-\d{2}) / (UC-\d{2}) \|", content, re.M)
        if Counter(pairs) != Counter(expected_requirements.items()):
            errors.append(f"{document.name} 须与追溯矩阵的 24 组需求与用例一一对应")

    seen = []
    forward_index = defaultdict(Counter)
    required_classes = {"FR-01": {"RegistrationSettings"}, "FR-02": {"RegistrationSettings"}}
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
        if not references or not set(references) <= classes or len(references) != len(set(references)):
            errors.append(f"{requirement} 缺少分析类、引用不存在的类或重复引用")
        if not required_classes.get(requirement, set()) <= set(references):
            errors.append(f"{requirement} 缺少注册审核设置的类职责")
        for name in references:
            forward_index[name][(requirement, cells[1])] += 1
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

    reverse_rows = re.findall(r"^\| ([A-Za-z][A-Za-z0-9]*) \| (.+) \|$", "\n".join(lines), re.M)
    reverse_index = {
        name: Counter(re.findall(r"((?:FR|NFR)-\d{2}) / (UC-\d{2})", pairs))
        for name, pairs in reverse_rows
    }
    if Counter(name for name, _ in reverse_rows) != Counter(classes):
        errors.append("追溯矩阵的反向索引须覆盖每个分析类且各出现一次")
    for name in sorted(classes):
        if not forward_index[name] or forward_index[name] != reverse_index.get(name):
            errors.append(f"{name} 的需求与用例映射未在追溯矩阵双向对应")

    use_cases = (MODELS / "use-cases.puml").read_text(encoding="utf-8")
    functional_cases = re.findall(r'^\s*usecase "(UC-\d{2}) .+" as UC\d{2}$', use_cases, re.M)
    quality_cases = re.findall(r"(UC-\d{2}) / NFR-\d{2}", use_cases)
    if Counter(functional_cases + quality_cases) != Counter(expected_requirements.values()):
        errors.append("用例图缺少需求对应的功能用例或质量场景")
    if not re.search(r"^Visitor --> UC01\b", use_cases, re.M):
        errors.append("用例图须显示访客进入 UC-01 注册或登录")
    return errors, len(classes), len(seen), len(sources)


if __name__ == "__main__":
    try:
        errors, class_count, requirement_count, source_count = check_models()
    except (OSError, ValueError, StopIteration, sqlite3.Error) as error:
        sys.exit(f"模型文件或追溯表结构错误：{error}")
    if errors:
        sys.exit("\n".join(errors))
    print(f"模型校验通过：{class_count}个分析类及CRC、{requirement_count}条需求、{source_count}组图源/SVG")
