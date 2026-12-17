"""检查停机数据卷的迁移摘要、SQLite 完整性和外键。"""

import argparse
import hashlib
import json
import sqlite3
import sys
from contextlib import closing
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def verify(database, migrations):
    require(database.is_file(), "缺少停机数据库文件")
    require(migrations.is_dir(), "缺少迁移目录")
    files = sorted(migrations.glob("*.sql"))
    require(files, "迁移目录没有 SQL 文件")
    expected = {file.name: hashlib.sha256(file.read_bytes()).hexdigest() for file in files}

    # 只读打开离线副本；若 SQLite 使用 WAL，同目录的侧车文件也由 SQLite 读取。
    with closing(sqlite3.connect(database.resolve().as_uri() + "?mode=ro", uri=True)) as connection:
        connection.execute("PRAGMA query_only=ON")
        integrity = [row[0] for row in connection.execute("PRAGMA integrity_check")]
        require(integrity == ["ok"], "SQLite 完整性检查失败")
        require(not connection.execute("PRAGMA foreign_key_check").fetchone(),
                "SQLite 存在外键错误")
        applied = dict(connection.execute("SELECT name, checksum FROM schema_migrations"))

    require(set(applied) == set(expected), "已应用迁移与源码 SQL 文件不一致")
    for name, checksum in expected.items():
        # 与服务端一致，仅接受已核实的 0012 换行差异，报告保留实际摘要。
        legacy = (name == "0012_dataset_deletions.sql"
                  and applied[name] == "246e3ad7de26c092d7b9cc7fcc35733025a1fb6230fc56b740db365db1a27487"
                  and checksum == "7ec37431a7b824395e1880ead4940f427302285505c290ce9eb56d54c0eff8a2")
        require(applied[name] == checksum or legacy, f"迁移摘要不符: {name}")
    return {
        "migration_count": len(expected),
        "migrations": [{"name": name, "checksum": applied[name]} for name in expected],
        "integrity_check": "ok",
        "foreign_key_violations": 0,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--database", type=Path, required=True, help="已停机数据卷的数据库副本")
    parser.add_argument("--migrations", type=Path, required=True, help="同一源码版本的迁移目录")
    parser.add_argument("--output", type=Path, help="将不含业务数据的结果保存为 JSON")
    args = parser.parse_args()
    try:
        report = json.dumps(verify(args.database, args.migrations), ensure_ascii=False, indent=2) + "\n"
        if args.output:
            args.output.write_text(report, encoding="utf-8")
        print(report, end="")
    except (OSError, ValueError, sqlite3.DatabaseError) as error:
        print(f"迁移核验失败: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
