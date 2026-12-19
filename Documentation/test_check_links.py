"""验证站内导航、跨文档章节和示例代码的处理。"""

import tempfile
import unittest
from pathlib import Path

from check_links import check_links


class LinkTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name).resolve()
        self.index = self.root / "README.md"
        self.guide = self.root / "部署 手册.md"
        self.guide.write_text("## 1. API、配置\n## 重试\n## 重试\n", encoding="utf-8")

    def check(self, content):
        self.index.write_text(content, encoding="utf-8")
        return check_links(self.root, [self.index, self.guide])

    def test_local_and_cross_document_headings(self):
        self.assertEqual(self.check(
            "## 启动\n[本页](#启动) [配置](部署%20手册.md#1-api配置) "
            "[重试](部署%20手册.md#重试-1) [外部](https://example.org/#标题)"
        ), (3, []))

    def test_reports_missing_anchors_and_paths_with_line_numbers(self):
        checked, failures = self.check(
            "[本页](#失效)\n[搬迁](部署%20手册.md#旧章节)\n[缺失](missing.md)\n[越界](../)"
        )
        self.assertEqual(checked, 4)
        self.assertEqual(failures, [
            "README.md:1 章节不存在 #失效",
            "README.md:2 章节不存在 部署%20手册.md#旧章节",
            "README.md:3 路径无效 missing.md",
            "README.md:4 路径无效 ../",
        ])

    def test_example_is_neither_link_nor_heading(self):
        self.assertEqual(self.check(
            "~~~~md\n```\n## 示例\n[忽略](missing.md)\n```\n~~~~\n[章节](#示例)"
        ), (1, ["README.md:7 章节不存在 #示例"]))
