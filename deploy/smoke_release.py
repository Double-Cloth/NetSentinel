"""在全新隔离 Compose 部署上验证迁移、补录、告警和原文证据。"""

import argparse
import hashlib
import http.cookiejar
import json
import secrets
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def get(browser, origin, path, timeout=10):
    with browser.open(origin + "/api/v1" + path, timeout=timeout) as response:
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


def ensure_fixture_rule(browser, origin, csrf, installed, directory, rule):
    """仅在隔离新库补齐缺失规则。内置版本须与夹具一致，不能重新发布覆盖。"""
    spec = json.loads((directory / (rule + ".json")).read_text(encoding="utf-8"))
    require(spec["rule_id"] == rule, "规则文件与编号不符")
    if rule in installed:
        snapshot = installed[rule]
        require(snapshot["version"] == 1 and snapshot["spec"] == spec, f"{rule} 内置版本与夹具不符")
        return False
    post(browser, origin, csrf, "/rules", spec, 201)
    post(browser, origin, csrf, f"/rules/{rule}/publish", {"draft_revision": 1, "row_version": 0}, 201)
    return True


def completed(browser, origin, task_id):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        task = get(browser, origin, "/tasks/" + task_id)
        if task["status"] == "succeeded":
            return task
        if task["status"] == "failed":
            raise ValueError(f'分析任务 {task_id} 失败，阶段 {task.get("phase")}，错误码 {task.get("error_code")}')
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
    installed = {r["rule_id"]: r["snapshot"] for r in get(browser, args.origin, "/rules?enabled=true")}
    published = set()
    for rule, body, count in (("R-002", nginx, 20), ("R-003", ssh, 6)):
        if ensure_fixture_rule(browser, args.origin, csrf, installed, args.rules_dir, rule):
            published.add(rule)
        rules[rule] = check_fixture(browser, args.origin, csrf, rule, body, count)
    report = {"readiness": ready, "dataset_count": len(rules), "rules": rules}
    if args.roles:
        report["roles"] = check_roles(browser, args.origin, session, basic["dataset_id"], published)
    return report


def check_roles(admin, origin, session, dataset_id, published):
    """仅在本次空卷创建合成账号，验证并发、审计及旧会话失效。"""
    clients = {"admin": (admin, session)}
    for role in ("analyst", "auditor"):
        credentials = {"username": "wp18_" + role, "password": secrets.token_urlsafe(32)}
        post(admin, origin, session["csrf_token"], "/users", {**credentials, "role": role}, 201)
        client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        member = post(client, origin, "", "/auth/login", credentials, 200)
        require(member["user"]["role"] == role, "账号角色不符")
        clients[role] = (client, member)

    auditor, _ = clients["auditor"]
    analyst, member = clients["analyst"]
    alerts = get(auditor, origin, "/alerts?dataset_id=" + dataset_id)
    require(alerts["total"] == len(alerts["items"]) == 1, "认领样本不唯一")
    alert = alerts["items"][0]
    path = "/alerts/" + alert["id"]
    barrier = threading.Barrier(2, timeout=10)

    def claim(role):
        client, user = clients[role]
        if role != "auditor":
            barrier.wait()
        try:
            post(client, origin, user["csrf_token"], path + "/claim",
                 {"row_version": alert["row_version"]}, 200, secrets.token_hex(16))
            return 200
        except urllib.error.HTTPError as error:
            return error.code

    require(claim("auditor") == 403, "审计者认领未被拒绝")
    roles = ("admin", "analyst")
    with ThreadPoolExecutor(max_workers=2) as pool:
        codes = list(pool.map(claim, roles))
    require(sorted(codes) == [200, 409], "并发认领不是一人成功、一人冲突")
    owner, identity = clients[roles[codes.index(200)]]
    claimed = get(auditor, origin, path)
    require(claimed["assignee_id"] == identity["user"]["id"], "认领人不一致")
    post(owner, origin, identity["csrf_token"], path + "/actions",
         {"row_version": claimed["row_version"], "action": "false_positive", "reason": "合成验收样本"},
         200, secrets.token_hex(16))
    before = get(auditor, origin, path)
    history = get(auditor, origin, path + "/actions")["items"]
    require(before["status"] == "false_positive" and
            [item["action"] for item in history] == ["false_positive", "claim"], "处置历史不完整")
    task = get(analyst, origin, "/tasks?dataset_id=" + dataset_id)["items"][0]
    rerun = post(analyst, origin, member["csrf_token"], "/tasks/" + task["id"] + "/rerun",
                 {}, 202, secrets.token_hex(16))
    result = completed(analyst, origin, rerun["id"])
    require(result["snapshot_hash"] == task["snapshot_hash"] and result["new_alerts"] == 0
            and result["reused_alerts"] == 1 and before == get(auditor, origin, path)
            and history == get(auditor, origin, path + "/actions")["items"], "重跑改变了处置或证据")
    audit = get(auditor, origin, "/audit-logs?action=rule.publish&actor_id=" + session["user"]["id"])["items"]
    require({entry["object_id"] for entry in audit} == published and
            all(entry["created_at_us"] and entry["change"]["version"] == 1 and entry["change"]["spec_hash"]
                for entry in audit), "无法核对规则发布审计")
    account = next(u for u in get(admin, origin, "/users")["items"] if u["id"] == member["user"]["id"])
    disable = urllib.request.Request(origin + "/api/v1/users/" + account["id"], method="PATCH",
        data=json.dumps({"row_version": account["row_version"], "enabled": False}).encode(),
        headers={"Origin": origin, "X-CSRF-Token": session["csrf_token"], "Content-Type": "application/json"})
    with admin.open(disable, timeout=10) as response:
        require(response.status == 200, "停用账号失败")
    try:
        get(analyst, origin, "/auth/me")
    except urllib.error.HTTPError as error:
        require(error.code == 401, "停用后的旧会话应返回 401")
    else:
        raise ValueError("停用后旧会话仍可用")
    require(get(auditor, origin, "/audit-logs?action=users.update&object_id=" + account["id"])["items"],
            "停用未写入审计")
    return {"claim": dict(zip(roles, codes)), "auditor_claim": 403, "history": len(history),
            "rerun_reused": result["reused_alerts"], "disabled_session": 401, "publish_audits": len(audit)}


def dataset_request(origin, csrf, fmt, source_host, raw, *, filename="synthetic.log", boundary=None):
    """烟测与独立进程基准共用补录格式。重复提交时传入同一个分隔符以复现原请求体。"""
    boundary = boundary or secrets.token_hex(16)
    config = json.dumps({"format": fmt, "source_host": source_host}).encode()
    payload = (
        f'--{boundary}\r\nContent-Disposition: form-data; name="config"\r\n\r\n'.encode()
        + config
        + f'\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{filename}"\r\n\r\n'.encode()
        + raw + f'\r\n--{boundary}--\r\n'.encode()
    )
    return urllib.request.Request(
        origin + "/api/v1/datasets", data=payload,
        headers={"Origin": origin, "X-CSRF-Token": csrf,
                 "Content-Type": f"multipart/form-data; boundary={boundary}"},
    )


def check_fixture(browser, origin, csrf, rule, raw, count):
    fmt, host = ("nginx_json_v1", "web-node-01") if rule == "R-002" else ("ssh_rfc3339", "server-node-01")
    upload = dataset_request(origin, csrf, fmt, host, raw)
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
    parser.add_argument("--roles", action="store_true", help="在空卷追加三角色、并发处置、审计与会话验证")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    if args.roles and not args.rules_dir:
        parser.error("--roles 需要 --rules-dir 提供规则与审计样本")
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
