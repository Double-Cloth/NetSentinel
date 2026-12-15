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


def post(browser, origin, csrf, path, data, status, key=None):
    headers = {"Origin": origin, "X-CSRF-Token": csrf, "Content-Type": "application/json"}
    if key:
        headers["Idempotency-Key"] = key
    request = urllib.request.Request(origin + "/api/v1" + path, data=json.dumps(data).encode(),
                                     headers=headers)
    with browser.open(request, timeout=15) as response:
        require(response.status == status, f"{path} 状态码不符")
        return json.load(response)["data"]


def completed(browser, origin, task_id):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        task = get(browser, origin, "/tasks/" + task_id)
        if task["status"] == "succeeded":
            return task
        require(task["status"] != "failed", "分析任务失败")
        time.sleep(0.2)
    raise ValueError("分析未在 30 秒内完成")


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
    csrf = session["csrf_token"]
    basic = check_fixture(browser, args.origin, csrf, "R-001", raw, 5)
    if not args.rules_dir:
        return {"readiness": ready, "dataset_count": 1, **basic}

    nginx = b"".join((json.dumps({
        "time_iso8601": f"2026-11-26T02:00:{i:02d}Z", "remote_addr": "192.0.2.20",
        "request_method": "GET", "request_uri": f"/fixture/{i:02d}", "status": 404,
        "body_bytes_sent": 0,
    }) + "\n").encode() for i in range(20))
    ssh = raw + (b"2026-11-26T10:05:00+08:00 server-node-01 sshd[21006]: "
                 b"Accepted password for root from 192.0.2.10 port 49106 ssh2\n")
    rules = {"R-001": basic}
    for rule, body, count in (("R-002", nginx, 20), ("R-003", ssh, 6)):
        spec = json.loads((args.rules_dir / (rule + ".json")).read_text(encoding="utf-8"))
        require(spec["rule_id"] == rule, "规则文件与编号不符")
        post(browser, args.origin, csrf, "/rules", spec, 201)
        post(browser, args.origin, csrf, f"/rules/{rule}/publish",
             {"draft_revision": 1, "row_version": 0}, 201)
        rules[rule] = check_fixture(browser, args.origin, csrf, rule, body, count)
    return {"readiness": ready, "dataset_count": len(rules), "rules": rules}


def check_fixture(browser, origin, csrf, rule, raw, count):
    boundary = secrets.token_hex(16)
    config = json.dumps(
        {"format": "nginx_json_v1", "source_host": "web-node-01"} if rule == "R-002"
        else {"format": "ssh_rfc3339", "source_host": "server-node-01"}
    ).encode()
    payload = (
        f'--{boundary}\r\nContent-Disposition: form-data; name="config"\r\n\r\n'.encode()
        + config
        + f'\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="synthetic.log"\r\n\r\n'.encode()
        + raw + f'\r\n--{boundary}--\r\n'.encode()
    )
    upload = urllib.request.Request(
        origin + "/api/v1/datasets", data=payload,
        headers={"Origin": origin, "X-CSRF-Token": csrf,
                 "Content-Type": f"multipart/form-data; boundary={boundary}"},
    )
    with browser.open(upload, timeout=15) as response:
        require(response.status == 201, "首次补录未返回 201")
        dataset = json.load(response)["data"]["dataset"]
    lines = raw.splitlines(keepends=True)
    require(dataset["status"] == "ready" and dataset["valid_lines"] == len(lines) == count,
            "数据集内容与固定样例不符")

    tasks = get(browser, origin, f'/tasks?dataset_id={dataset["id"]}')["items"]
    require(len(tasks) == 1 and tasks[0]["origin"] == "automatic", "自动任务数量不符")
    task = completed(browser, origin, tasks[0]["id"])
    path = f'/alerts?dataset_id={dataset["id"]}'
    alerts = get(browser, origin, path)["items"]
    # R-003 的前五行也命中默认启用的 R-001。
    expected = ["R-001", "R-003"] if rule == "R-003" else [rule]
    require(sorted(a["finding"]["rule_id"] for a in alerts) == expected, f"{rule} 告警集合不符")
    alert = next(a for a in alerts if a["finding"]["rule_id"] == rule)
    require(alert["finding"]["rule_version"] == 1, "规则版本不符")
    if rule == "R-002":
        require(alert["finding"]["actual_distinct"] == count, "去重路径数量不符")
    evidence = get(browser, origin, "/alerts/" + alert["id"] + "/evidence")["items"]
    require(len(evidence) == count, f"{rule} 证据数量不符")
    for line_no, item in enumerate(evidence, 1):
        event = item["event"]
        require(item["ordinal"] == event["event_index"] == line_no and event["dataset_id"] == dataset["id"],
                f"第 {line_no} 条证据顺序或归属不符")
        if rule == "R-003":
            require(item["stage_id"] == ("finish" if line_no == count else "start"), "阶段不符")
        line = get(browser, origin, f'/datasets/{dataset["id"]}/lines/{line_no}')
        require(line["text"].encode() == lines[line_no - 1] and
                hashlib.sha256(line["text"].encode()).hexdigest() == line["raw_hash"],
                f"第 {line_no} 行原文摘要不符")
    report = {"dataset_id": dataset["id"], "alert_count": len(alerts),
              "evidence_count": len(evidence), "fixture_sha256": hashlib.sha256(raw).hexdigest()}
    if rule != "R-001":
        replay = post(browser, origin, csrf, f'/tasks/{task["id"]}/rerun', {}, 202, secrets.token_hex(16))
        done = completed(browser, origin, replay["id"])
        require(done["snapshot_hash"] == task["snapshot_hash"] and done["new_alerts"] == 0
                and done["reused_alerts"] == len(alerts), f"{rule} 重跑未复用原快照和告警")
        after = get(browser, origin, path)["items"]
        require(sorted(a["id"] for a in after) == sorted(a["id"] for a in alerts), "重跑改变告警集合")
        report.update(new_on_rerun=done["new_alerts"], reused_on_rerun=done["reused_alerts"])
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--compose-file", type=Path, action="append", required=True)
    parser.add_argument("--origin", required=True)
    parser.add_argument("--fixture", type=Path, required=True)
    parser.add_argument("--rules-dir", type=Path, help="在空卷追加验证 v0.2 的 R-002、R-003 和重跑")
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
