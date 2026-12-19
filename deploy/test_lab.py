import base64
import http.client
import json
import os
import subprocess
import sys
import tempfile
import threading
import unittest
from pathlib import Path
from unittest.mock import patch

from lab.console import Server, Stream, Handler, console_password


@unittest.skipUnless(sys.platform == "win32", "工作台启停脚本使用 cmd.exe")
class WorkbenchTests(unittest.TestCase):
    def run_script(self, action, mounts, target="", remembered=False):
        with tempfile.TemporaryDirectory() as folder:
            # 只执行脚本的模式选择，隔离本机 Docker 和正在运行的工作台。
            root = Path(folder)
            (root / "deploy").mkdir()
            script = Path(__file__).with_name("services.cmd")
            (root / "deploy" / script.name).write_bytes(script.read_bytes())
            if remembered:
                (root / ".lab-access-fixture").touch()
            (root / "docker.cmd").write_text(
                "@echo off\n"
                "if \"%2\"==\"config\" (echo name: fixture& exit /b 0)\n"
                "if \"%2\"==\"ps\" (\n"
                "  if defined FAIL exit 1\n"
                "  if defined MOUNT echo %MOUNT%\n"
                "  exit /b 0\n"
                ")\n"
                "echo docker %*\n"
                "if \"%2\"==\"up\" exit /b 0\n"
                "if \"%6\"==\"up\" exit /b 0\n"
                "exit 0\n", encoding="ascii")
            env = dict(os.environ, PATH=str(Path(os.environ["COMSPEC"]).parent),
                       MOUNT=mounts or "", FAIL="1" if mounts is None else "")
            result = subprocess.run(
                [os.environ["COMSPEC"], "/d", "/c", r"deploy\services.cmd", action, target],
                cwd=root, env=env, capture_output=True, text=True, timeout=10)

            result.remembered = (root / ".lab-access-fixture").exists()
            return result

    def test_explicit_lab_launch_recreates_only_stream(self):
        for target in ("test", "lab", "all"):
            result = self.run_script("start", "", target)
            self.assertIn("up --build -d --wait host", result.stdout)
            self.assertIn("up --build -d --wait --no-deps --force-recreate stream", result.stdout)

    def test_existing_lab_access(self):
        for action, operation in [("start", "up"), ("stop", "stop")]:
            result = self.run_script(action, "netsentinel-lab_sources")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn(f"-f compose.yml -f deploy/compose.lab.yml {operation}", result.stdout)
            if action == "start":
                self.assertTrue(result.remembered)
            if action == "stop":
                self.assertNotIn("deploy/lab/compose.yml", result.stdout)

    def test_remember_after_container_removal(self):
        result = self.run_script("start", "", remembered=True)
        self.assertIn("deploy/lab/compose.yml up -d --wait host", result.stdout)
        self.assertIn("deploy/compose.lab.yml up", result.stdout)
        self.assertTrue(result.remembered)
        result = self.run_script("start", "", "project", remembered=True)
        self.assertNotIn("compose.lab.yml", result.stdout)
        self.assertFalse(result.remembered)

    def test_standard_mode_and_explicit_switch(self):
        for mount, target in [("", ""), ("netsentinel-lab_sources_other", ""),
                              ("netsentinel-lab_sources", "project")]:
            result = self.run_script("start", mount, target)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertRegex(result.stdout, r"docker compose +up ")

    def test_failed_inspection_keeps_workbench(self):
        result = self.run_script("start", None)
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn(" up ", result.stdout)


class LabTests(unittest.TestCase):
    def setUp(self):
        self.stream = Stream()

    def test_console_password_rotates_on_start(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "password")
            password = console_password(path)
            self.assertRegex(password, r"^[A-Za-z0-9_-]{22}$")
            self.assertEqual(path.read_text().strip(), password)
            for previous in (password, "", "broken"):
                path.write_text(previous)
                if sys.platform != "win32":
                    path.chmod(0o644)
                current = console_password(path)
                self.assertNotEqual(current, password)
                self.assertRegex(current, r"^[A-Za-z0-9_-]{22}$")
                self.assertEqual(path.read_text().strip(), current)
                if sys.platform != "win32":
                    self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_idle_until_explicit_start(self):
        with patch.object(self.stream, "emit") as emit, patch("time.monotonic") as clock:
            for now in (100, 120, 1000):
                clock.return_value = now
                self.stream.execute()
            emit.assert_not_called()
            self.assertEqual(self.stream.execute(dict(version=0, action="once", scene="test")), 200)
            clock.return_value = 2000
            self.stream.execute()
            emit.assert_called_once_with("test")
            state = self.stream.snapshot()
            self.assertIsNone(state["scene"])
            self.assertFalse(state["background"])
            self.assertEqual(state["remaining"], 0)

    def test_schedule_and_stop(self):
        with patch.object(self.stream, "emit") as emit, patch("time.monotonic") as clock:
            clock.return_value = 100
            start = dict(version=0, scene="R-001", action="start", interval=5)
            self.assertEqual(self.stream.execute(start), 200)
            self.assertEqual(self.stream.execute(start), 409)
            self.assertEqual(self.stream.execute(dict(version=1, action="once", scene="R-003")), 200)
            clock.return_value = 104
            self.stream.execute()
            clock.return_value = 105
            self.stream.execute()
            self.assertEqual(self.stream.execute(dict(version=2, action="stop")), 200)
            self.assertEqual(self.stream.snapshot()["remaining"], 0)
            clock.return_value = 2000
            self.stream.execute()
            self.assertEqual([c.args[0] for c in emit.call_args_list], ["R-001", "R-003", "R-001"])

    def test_invalid_and_failed_write(self):
        for interval in (4, 3601, 5.5, "30", None):
            self.assertEqual(self.stream.execute(dict(version=0, action="start", scene="test",
                                                      interval=interval)), 400)
        self.assertEqual(self.stream.execute(dict(version=0, action="once", scene="../")), 400)
        with patch.object(self.stream, "emit", side_effect=OSError()):
            self.assertEqual(self.stream.execute(dict(version=0, action="start", scene="test",
                                                      interval=5)), 500)
            self.assertTrue(self.stream.error)
            self.assertIsNone(self.stream.scene)

    def test_access(self):
        server = Server(("127.0.0.1", 0), Handler)
        server.stream = self.stream
        server.auth = b"Basic " + base64.b64encode(b"lab:fixture")
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        client = http.client.HTTPConnection(*server.server_address, timeout=3)
        self.addCleanup(client.close)
        for path in ("/", "/console.css", "/console.js"):
            client.request("GET", path)
            with client.getresponse() as response:
                self.assertEqual(response.status, 200)
                self.assertIsNone(response.getheader("WWW-Authenticate"))
                self.assertNotIn(server.auth, response.read())
        client.request("GET", "/", headers={"Host": "example.org"})
        self.assertEqual(client.getresponse().status, 403)
        for method, path in (("GET", "/state"), ("POST", "/control"), ("POST", "/")):
            client.request(method, path)
            self.assertEqual(client.getresponse().status, 401)
        client.request("GET", "/state", headers={"Authorization": "Basic wrong"})
        self.assertEqual(client.getresponse().status, 401)
        headers = {"Authorization": server.auth.decode(), "Content-Type": "application/json"}
        client.request("GET", "/state", headers=headers)
        with client.getresponse() as response:
            self.assertEqual(response.status, 200)
            self.assertEqual(response.getheader("Cache-Control"), "no-store")
            state = json.load(response)
            self.assertEqual(state["version"], 0)
            self.assertIsNone(state["scene"])
            self.assertEqual(state["records"], [])
        for origin, expected in [("http://example.org", 403), (f"http://127.0.0.1:{server.server_port}", 200)]:
            headers["Origin"] = origin
            client.request("POST", "/control", json.dumps(dict(version=0, action="stop")), headers)
            self.assertEqual(client.getresponse().status, expected)

    @unittest.skipUnless(sys.platform.startswith("linux"), "日志脚本使用 Linux 的 flock 和 /proc")
    def test_samples(self):
        script = Path(__file__).with_name("lab").joinpath("login.sh").read_text(encoding="utf8")
        with tempfile.TemporaryDirectory() as folder:
            script = script.replace("cd /srv/fixture/export", "cd .")
            samples = {}
            for scene, count in [("R-001", 5), ("R-003", 6), ("R-004", 5),
                                 ("R-005", 10), ("test", 16), ("normal", 1)]:
                result = subprocess.check_output(["sh", "-c", script, "login", scene], cwd=folder, text=True)
                samples[scene] = result
                self.assertEqual(len(result.splitlines()), count)
            self.assertEqual(Path(folder, "ssh.log").read_text(), "".join(samples.values()))
            self.assertEqual(samples["R-001"].count("Failed password"), 5)
            self.assertIn("Accepted password", samples["R-003"].splitlines()[-1])
            self.assertEqual(len({line.split()[6] for line in samples["R-004"].splitlines()}), 5)
            self.assertEqual(samples["R-005"].count("invalid user"), 10)
            self.assertIn("Accepted password", samples["normal"])
