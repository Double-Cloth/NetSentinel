"""自检使用合成工具结果与临时清单，不依赖宿主机工具。"""
import json
import tempfile
import unittest
from pathlib import Path
from check_environment import inspect_environment


class EnvironmentTests(unittest.TestCase):
    def test_local_dependency_and_version_failures(self):
        for installed in (True, False):
            with self.subTest(installed=installed), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                for module in ("engine", "backend"):
                    (root / module).mkdir()
                    (root / module / "go.mod").write_text("module synthetic\ngo 1.27.5\n")
                web = root / "frontend"
                web.mkdir()
                (web / "package.json").write_text(json.dumps({"engines":{"node":">=24.0.0"}, "dependencies":{"react":"19.3.1"}}))
                (web / "package-lock.json").write_text(json.dumps({"packages":{"node_modules/react":{"version":"19.3.1"}}}))
                if installed:
                    package = web / "node_modules/react"
                    package.mkdir(parents=True)
                    (package / "package.json").write_text('{"version":"19.3.1"}')
                def tool(command):
                    return {"go":"go version go1.27.5 synthetic", "node":"v24.11.0", "npm":"11.6.1"}[command[0]]
                results = inspect_environment(root, "local", tool)
                self.assertEqual(all(r["ok"] for r in results), installed)
                if not installed:
                    self.assertEqual([r["name"] for r in results if not r["ok"]], ["npm / react"])
                self.assertFalse(inspect_environment(root, "local", lambda _: None)[0]["ok"])
                results = inspect_environment(root, "local", lambda _: "v18.0.0")
                self.assertFalse(next(r["ok"] for r in results if r["name"] == "Node.js"))

    def test_compose_only_checks_docker_and_wait(self):
        commands = []
        def tool(command):
            commands.append(command)
            return "--wait" if "--help" in command else "2.30.0"
        self.assertTrue(all(r["ok"] for r in inspect_environment(Path("不存在"), "compose", tool)))
        self.assertTrue(all(c[0] == "docker" for c in commands))
        self.assertFalse(all(r["ok"] for r in inspect_environment(Path("."), "compose", lambda _: "旧版")))


if __name__ == "__main__":
    unittest.main()
