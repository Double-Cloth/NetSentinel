"""自检使用合成工具结果与临时清单，不依赖宿主机工具。"""
import json
import tempfile
import unittest
from unittest.mock import patch
from types import SimpleNamespace
from pathlib import Path
from check_environment import execute, inspect_environment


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
                (web / "package-lock.json").write_text(json.dumps({"packages":{"":{"dependencies":{"react":"19.3.1"}},"node_modules/react":{"version":"19.3.1"}}}))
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
                manifest = json.loads((web / 'package.json').read_text())
                manifest['dependencies']['react'] = '19.3.2'
                (web / 'package.json').write_text(json.dumps(manifest))
                stale = inspect_environment(root, 'local', tool)
                self.assertFalse(next(r['ok'] for r in stale if r['name'] == 'npm 清单与锁文件'))
                self.assertFalse(next(r['ok'] for r in stale if r['name'] == 'npm / react'))

    def test_compose_only_checks_docker_and_wait(self):
        commands = []
        def tool(command):
            commands.append(command)
            return "--wait" if "--help" in command else "2.30.0"
        self.assertTrue(all(r["ok"] for r in inspect_environment(Path("不存在"), "compose", tool)))
        self.assertTrue(all(c[0] == "docker" for c in commands))
        self.assertFalse(all(r["ok"] for r in inspect_environment(Path("."), "compose", lambda _: "旧版")))

    def test_resolves_windows_npm_cmd_without_shell(self):
        with patch('check_environment.shutil.which', return_value=r'C:\Program Files\nodejs\npm.cmd'), \
                patch('check_environment.subprocess.run', return_value=SimpleNamespace(returncode=0, stdout='11.6.1')) as run:
            self.assertEqual(execute(['npm', '--version']), '11.6.1')
            self.assertEqual(run.call_args.args[0], [r'C:\Program Files\nodejs\npm.cmd', '--version'])
            self.assertFalse(run.call_args.kwargs.get('shell', False))

    def test_go_check_forbids_automatic_toolchain_install(self):
        with patch.dict('os.environ', {'GOTOOLCHAIN':'go1.99.0+auto'}), \
                patch('check_environment.shutil.which', return_value='/tools/go'), \
                patch('check_environment.subprocess.run', return_value=SimpleNamespace(returncode=0, stdout='go version go1.27.5 test')) as run:
            execute(['go', 'version'])
            self.assertEqual(run.call_args.kwargs['env']['GOTOOLCHAIN'], 'local')

    def test_missing_tools_do_not_run_or_reveal_failed_output(self):
        with patch('check_environment.shutil.which', return_value=None), patch('check_environment.subprocess.run') as run:
            self.assertIsNone(execute(['npm', '--version']))
            run.assert_not_called()
        with patch('check_environment.shutil.which', return_value='/tools/npm'), \
                patch('check_environment.subprocess.run', return_value=SimpleNamespace(returncode=1, stdout='synthetic-private-output')):
            self.assertIsNone(execute(['npm', '--version']))


if __name__ == "__main__":
    unittest.main()
