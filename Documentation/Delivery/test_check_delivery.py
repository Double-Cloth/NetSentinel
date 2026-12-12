"""确保交付校验不会将缺项或不存在的证据报告为有效。"""
import copy
import tempfile
import unittest
from pathlib import Path

from check_delivery import render


class DeliveryValidationTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name) / "repo"
        self.root.mkdir()
        self.manifest = {"checked_on": "2026-12-11", "source_commit": "7885305", "items": []}
        for number in range(1, 11):
            name = f"D{number:02}"
            (self.root / f"{name}.md").write_text("合成证据\n", encoding="utf-8")
            self.manifest["items"].append({"id": name, "title": "合成条目", "owner": "待核验",
                                           "status": "partial", "evidence": [f"{name}.md"],
                                           "gaps": ["待真实评审"]})

    def test_valid_manifest_keeps_pending_work_visible(self):
        result = render(self.manifest, self.root)
        self.assertEqual(result.count("| 部分就绪 |"), 10)
        self.assertIn("待真实评审", result)
        self.assertIn("不表示内容已经正式验收", result)

    def test_missing_or_duplicate_deliverable_fails(self):
        for replacement in [self.manifest["items"][:-1], self.manifest["items"][:-1] + [self.manifest["items"][0]]]:
            with self.subTest(ids=[item["id"] for item in replacement]), self.assertRaises(ValueError):
                render({**self.manifest, "items": replacement}, self.root)

    def test_missing_file_and_outside_repository_fail(self):
        (self.root.parent / "outside.md").write_text("外部文件", encoding="utf-8")
        for evidence in ["missing.md", "../outside.md"]:
            manifest = copy.deepcopy(self.manifest)
            manifest["items"][0]["evidence"] = [evidence]
            with self.subTest(evidence=evidence), self.assertRaises(ValueError):
                render(manifest, self.root)

    def test_invalid_state_or_hidden_gap_fails(self):
        for patch in [{"status": "approved"}, {"gaps": []}, {"evidence": []}]:
            manifest = copy.deepcopy(self.manifest)
            manifest["items"][0].update(patch)
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                render(manifest, self.root)


if __name__ == "__main__":
    unittest.main()
