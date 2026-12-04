"""在全新隔离 Compose 部署上验证迁移、补录、告警和原文证据。"""

import argparse
import hashlib
import http.cookiejar
import json
import secrets
import subprocess
import sys
import time
import urllib.request
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def get(browser, origin, path):
    with browser.open(origin + "/api/v1" + path, timeout=10) as response:
        return json.load(response)["data"]


def smoke(args):
    compose = ["docker", "compose", "-p", args.project]
    for file in args.compose_file:
        compose.extend(("-f", str(file)))
    password = secrets.token_urlsafe(32)
    username = "wp18_smoke"
    subprocess.run(compose + ["exec", "-T", "api", "/app/server", "-init-admin", username],
                   input=password + "\n", text=True, encoding="utf-8", errors="replace",
                   check=True, capture_output=True)
    browser = urllib.request.build_opener(
        urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    login = urllib.request.Request(
        args.origin + "/api/v1/auth/login",
        data=json.dumps({"username": username, "password": password}).encode(),
        headers={"Origin": args.origin, "Content-Type": "application/json"},
    )
    with browser.open(login, timeout=10) as response:
        session = json.load(response)["data"]
    require(session["user"]["username"] == username, "管理员登录失败")
    with urllib.request.urlopen(args.origin + "/api/v1/health/ready", timeout=10) as response:
        ready = json.load(response)["data"]
    require(ready["status"] == "ok" and all(
        value == "ready" for value in ready["checks"].values()), "服务未就绪")

    raw = args.fixture.read_bytes()
    boundary = secrets.token_hex(16)
    config = json.dumps({"format": "ssh_rfc3339", "source_host": "server-node-01"}).encode()
    payload = (
        f'--{boundary}\r\nContent-Disposition: form-data; name="config"\r\n\r\n'.encode()
        + config
        + f'\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="synthetic.log"\r\n\r\n'.encode()
        + raw + f'\r\n--{boundary}--\r\n'.encode()
    )
    upload = urllib.request.Request(
        args.origin + "/api/v1/datasets", data=payload,
        headers={"Origin": args.origin, "X-CSRF-Token": session["csrf_token"],
                 "Content-Type": f"multipart/form-data; boundary={boundary}"},
    )
    with browser.open(upload, timeout=15) as response:
        require(response.status == 201, "首次补录未返回 201")
        dataset = json.load(response)["data"]["dataset"]
    require(dataset["status"] == "ready" and dataset["valid_lines"] == 5,
            "数据集内容与固定样例不符")

    tasks = get(browser, args.origin, f'/tasks?dataset_id={dataset["id"]}')["items"]
    require(len(tasks) == 1 and tasks[0]["origin"] == "automatic", "自动任务数量不符")
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        task = get(browser, args.origin, "/tasks/" + tasks[0]["id"])
        if task["status"] == "succeeded":
            break
        require(task["status"] != "failed", "自动分析任务失败")
        time.sleep(0.2)
    else:
        raise AssertionError("自动分析未在 30 秒内完成")
    alerts = get(browser, args.origin, f'/alerts?dataset_id={dataset["id"]}')["items"]
    require(len(alerts) == 1, "告警数量不符")
    evidence = get(browser, args.origin, "/alerts/" + alerts[0]["id"] + "/evidence")["items"]
    require(len(evidence) == 5, "证据数量不符")
    require([item["event"]["event_index"] for item in evidence] == [1, 2, 3, 4, 5],
            "证据顺序不符")
    for line_no in range(1, 6):
        line = get(browser, args.origin, f'/datasets/{dataset["id"]}/lines/{line_no}')
        require(hashlib.sha256(line["text"].encode()).hexdigest() == line["raw_hash"],
                f"第 {line_no} 行原文摘要不符")
    return {
        "readiness": ready, "dataset_id": dataset["id"],
        "dataset_count": 1, "alert_count": len(alerts), "evidence_count": len(evidence),
        "fixture_sha256": hashlib.sha256(raw).hexdigest(),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--compose-file", type=Path, action="append", required=True)
    parser.add_argument("--origin", required=True)
    parser.add_argument("--fixture", type=Path, required=True)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    try:
        result = json.dumps(smoke(args), ensure_ascii=False, indent=2) + "\n"
        if args.output:
            args.output.write_text(result, encoding="utf-8")
        print(result, end="")
    except (ValueError, OSError, KeyError, subprocess.CalledProcessError) as error:
        print(f"发布烟测失败: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
