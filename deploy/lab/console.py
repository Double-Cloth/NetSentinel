"""独立演练主机的本机控制台，仅追加合成日志。"""

import base64
import json
import os
import random
import re
import secrets
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

SCENES = ("test", "R-001", "R-003", "R-004", "R-005", "normal")


def console_password(path):
    # 仅首次启动创建。文件损坏时拒绝启动，避免静默更换密码或接受空值。
    try:
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    except FileExistsError:
        password = path.read_text(encoding="ascii").rstrip("\n")
        if not re.fullmatch(r"[A-Za-z0-9_-]{22}", password):
            raise ValueError("模拟台密码文件损坏，请按演练手册重置密码")
        return password
    with os.fdopen(fd, "w", encoding="ascii") as file:
        password = secrets.token_urlsafe(16)
        file.write(password + "\n")
    return password


class Stream:
    def __init__(self):
        self.lock = threading.Lock()
        self.version = 0
        self.scene = "test"
        self.interval = 900
        self.background = True
        self.next_run = self.next_login = 0
        self.records = []
        self.error = ""

    def emit(self, scene):
        result = subprocess.run(["sh", "/login.sh", scene], check=True,
                                capture_output=True, text=True, timeout=5)
        lines = result.stdout.splitlines()
        record = dict(scene=scene, timestamp=lines[0].split()[0], lines=lines)
        self.records = [record, *self.records[:19]]
        print(record["timestamp"], scene, len(lines))

    def tick(self):
        now = time.monotonic()
        if self.scene and now >= self.next_run:
            self.emit(self.scene)
            self.next_run = now + self.interval
        if self.background and now >= self.next_login:
            self.emit("normal")
            self.next_login = now + random.randint(8, 20)

    def stop(self):
        self.scene = None
        self.background = False

    def update(self, data):
        if not isinstance(data, dict):
            return 400
        if data.get("version") != self.version:
            return 409
        action = data.get("action")
        scene = data.get("scene")
        interval = data.get("interval")
        if action == "stop":
            self.stop()
        elif action == "once" and scene in SCENES:
            self.emit(scene)
        elif (action == "start" and scene in SCENES and
              type(interval) is int and 5 <= interval <= 3600):
            self.emit(scene)
            self.scene = scene
            self.interval = interval
            self.next_run = time.monotonic() + interval
            self.background = False
        else:
            return 400
        self.error = ""
        self.version += 1
        print("控制操作", self.version, action, self.scene, self.interval)
        return 200

    def execute(self, data=None):
        with self.lock:
            try:
                if data is None:
                    self.tick()
                    return
                return self.update(data)
            except (OSError, subprocess.SubprocessError, IndexError) as exc:
                self.stop()
                self.version += 1
                self.error = "日志生成失败，已停止自动写入。请检查日志卷和 stream 容器。"
                print(self.error, exc)
                return 500

    def snapshot(self):
        with self.lock:
            return dict(scene=self.scene, interval=self.interval, background=self.background,
                        records=self.records, version=self.version, error=self.error,
                        remaining=max(0, round(self.next_run - time.monotonic())))


class Handler(BaseHTTPRequestHandler):
    timeout = 5

    def log_request(self, code="-", size="-"):
        if self.path != "/state" or code != 200:
            super().log_request(code, size)

    def respond(self, status, body=b"", mime="text/plain"):
        self.send_response(status)
        if status == 401:
            self.send_header("WWW-Authenticate", 'Basic realm="lab-ssh"')
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
        self.send_header("Content-Type", mime + "; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def authorized(self):
        host = self.headers.get("Host", "")
        if not re.fullmatch(r"(127\.0\.0\.1|localhost)(:[0-9]+)?", host):
            self.respond(403)
            return False
        if self.command == "GET" and self.path in ("/", "/console.js", "/console.css", "/favicon.ico"):
            return True
        if not secrets.compare_digest(self.headers.get("Authorization", "").encode(), self.server.auth):
            self.respond(401)
            return False
        return True

    def do_GET(self):
        if not self.authorized():
            return
        if self.path == "/favicon.ico":
            self.respond(204)
        elif self.path == "/state":
            self.respond(200, json.dumps(self.server.stream.snapshot()).encode(), "application/json")
        elif self.path in ("/", "/console.js", "/console.css"):
            name = self.path[1:] or "index.html"
            mime = {"html": "text/html", "js": "text/javascript", "css": "text/css"}
            self.respond(200, Path(__file__).with_name(name).read_bytes(), mime[name.split(".")[-1]])
        else:
            self.respond(404)

    def do_POST(self):
        if not self.authorized():
            return
        if (self.path != "/control" or self.headers.get("Origin") != "http://" + self.headers["Host"]
                or self.headers.get("Content-Type") != "application/json"):
            return self.respond(403)
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 < length <= 512:
                return self.respond(400)
            data = json.loads(self.rfile.read(length))
        except ValueError:
            return self.respond(400)
        self.respond(400 if data is None else self.server.stream.execute(data))


class Server(ThreadingHTTPServer):
    def service_actions(self):
        self.stream.execute()


if __name__ == "__main__":
    server = Server(("0.0.0.0", 8090), Handler)
    password = console_password(Path("/run/lab/password"))
    server.auth = b"Basic " + base64.b64encode(("lab:" + password).encode())
    server.stream = Stream()
    server.stream.execute()
    server.serve_forever()
