"""停机数据库迁移核验的边界测试。"""

import hashlib
import sqlite3
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

from verify_migrations import verify


class VerifyMigrationsTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.migrations = self.root / "migrations"
        self.migrations.mkdir()
        self.database = self.root / "netsentinel.db"
        self.sql = b"CREATE TABLE example(id INTEGER PRIMARY KEY);\n"
        (self.migrations / "0001_example.sql").write_bytes(self.sql)
        self.checksum = hashlib.sha256(self.sql).hexdigest()
        with closing(sqlite3.connect(self.database)) as db, db:
            db.execute(self.sql.decode())
            db.execute("CREATE TABLE schema_migrations(name TEXT PRIMARY KEY, checksum TEXT NOT NULL)")
            db.execute("INSERT INTO schema_migrations VALUES (?,?)", ("0001_example.sql", self.checksum))

    def test_complete_migration_and_integrity(self):
        report = verify(self.database, self.migrations)
        self.assertEqual(report["migration_count"], 1)
        self.assertEqual(report["integrity_check"], "ok")

    def test_changed_or_missing_migration_rejected(self):
        (self.migrations / "0001_example.sql").write_bytes(b"SELECT 1;\n")
        with self.assertRaisesRegex(ValueError, "摘要不符"):
            verify(self.database, self.migrations)
        (self.migrations / "0002_missing.sql").write_bytes(b"SELECT 2;\n")
        with self.assertRaisesRegex(ValueError, "不一致"):
            verify(self.database, self.migrations)

    def test_legacy_windows_checksum(self):
        name = "0012_dataset_deletions.sql"
        raw = (Path(__file__).resolve().parents[1] / "backend" / "migrations" / name).read_bytes()
        legacy = hashlib.sha256(raw.replace(b"\n", b"\r\n")).hexdigest()
        (self.migrations / name).write_bytes(raw)
        with closing(sqlite3.connect(self.database)) as db, db:
            db.execute("INSERT INTO schema_migrations VALUES (?,?)", (name, legacy))
        self.assertEqual(verify(self.database, self.migrations)["migrations"][-1]["checksum"], legacy)
        (self.migrations / name).write_bytes(raw + b"SELECT 1;\n")
        with self.assertRaisesRegex(ValueError, "摘要不符"):
            verify(self.database, self.migrations)

    def test_foreign_key_violation_rejected(self):
        with closing(sqlite3.connect(self.database)) as db, db:
            db.execute("CREATE TABLE parent(id INTEGER PRIMARY KEY)")
            db.execute("CREATE TABLE child(parent_id INTEGER REFERENCES parent(id))")
            db.execute("INSERT INTO child VALUES(1)")
        with self.assertRaisesRegex(ValueError, "外键错误"):
            verify(self.database, self.migrations)


if __name__ == "__main__":
    unittest.main()
