"""CI 专用空卷验证。运行前须由工作流准备只读合成来源和对应 Compose 环境。"""

import http.cookiejar
import hashlib
import json
import os
import re
import secrets
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path


def web_origin():
    """只访问当前 CI 项目发布的本机端口，避免误写占用默认端口的工作台。"""
    address = subprocess.check_output(
        ["docker", "compose", "port", "web", "8080"], text=True, timeout=15
    ).strip()
    match = re.fullmatch(r"127\.0\.0\.1:([0-9]{1,5})", address)
    if not match or not 1 <= int(match[1]) <= 65535:
        raise RuntimeError("CI 工作台需要唯一的 IPv4 回环端口映射")
    return "http://" + address


def main():
    if not __debug__:
        raise RuntimeError("烟测不可禁用 assert")
    fixture = Path(os.environ["RUNNER_TEMP"]) / "netsentinel-collection"
    if os.environ.get("COMPOSE_PROJECT_NAME") != "netsentinel-ci" or not (fixture / "export" / "ssh.log").is_file():
        raise RuntimeError("需要 CI 专用 Compose 空卷和合成日志源")
    origin = web_origin()
    username = "smoke_admin"
    password = secrets.token_urlsafe(24)
    subprocess.run(
        ["docker", "compose", "exec", "-T", "api", "/app/server", "-init-admin", username],
        input=password + "\n", text=True, check=True,
    )
    browser = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                          urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    credentials = json.dumps({"username": username, "password": password}).encode()
    headers = {"Origin": origin, "Content-Type": "application/json"}
    login = urllib.request.Request(origin + "/api/v1/auth/login", data=credentials, headers=headers)
    with browser.open(login, timeout=5) as response:
        session = json.load(response)["data"]
        assert session["user"]["username"] == username
    with browser.open(origin + "/api/v1/auth/me", timeout=5) as response:
        assert json.load(response)["data"] == session
    boundary = secrets.token_hex(16)
    raw = Path("backend/testdata/logs/ssh_r001_hit.log").read_bytes()
    config = json.dumps({"format": "ssh_rfc3339", "source_host": "server-node-01"}).encode()
    upload_body = (
        f'--{boundary}\r\nContent-Disposition: form-data; name="config"\r\n\r\n'.encode()
        + config
        + f'\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="synthetic.log"\r\n\r\n'.encode()
        + raw + f'\r\n--{boundary}--\r\n'.encode()
    )
    upload_headers = {
        "Origin": origin, "X-CSRF-Token": session["csrf_token"],
        "Content-Type": f"multipart/form-data; boundary={boundary}",
    }
    dataset_id = None
    for expected_status in (201, 200):
        upload = urllib.request.Request(origin + "/api/v1/datasets", data=upload_body, headers=upload_headers)
        with browser.open(upload, timeout=15) as response:
            assert response.status == expected_status
            imported = json.load(response)["data"]
            assert imported["reused"] == (expected_status == 200)
            dataset = imported["dataset"]
            assert dataset["status"] == "ready" and dataset["valid_lines"] == 5
            if dataset_id is not None:
                assert dataset["id"] == dataset_id
            dataset_id = dataset["id"]
    with browser.open(origin + f"/api/v1/datasets/{dataset_id}/events?limit=2", timeout=5) as response:
        page = json.load(response)["data"]
        assert page["has_more"] and len(page["items"]) == 2
        assert [item["event_index"] for item in page["items"]] == [1, 2]
    with browser.open(origin + f"/api/v1/datasets/{dataset_id}/lines/1", timeout=5) as response:
        line = json.load(response)["data"]
        assert hashlib.sha256(line["text"].encode()).hexdigest() == line["raw_hash"]
    def get(client, path):
        with client.open(origin + "/api/v1" + path, timeout=10) as response:
            return json.load(response)["data"]

    def write(client, token, path, data, key=None, method="POST"):
        headers = {"Origin": origin, "Content-Type": "application/json", "X-CSRF-Token": token}
        if key:
            headers["Idempotency-Key"] = key
        request = urllib.request.Request(origin + "/api/v1" + path, data=json.dumps(data).encode(), headers=headers, method=method)
        with client.open(request, timeout=10) as response:
            return json.load(response)["data"]

    def completed(client, task_id):
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            task = get(client, "/tasks/" + task_id)
            assert task["status"] != "failed", task
            if task["status"] == "succeeded":
                return task
            time.sleep(0.2)
        raise AssertionError("analysis did not finish")

    tasks = get(browser, f"/tasks?dataset_id={dataset_id}")["items"]
    assert len(tasks) == 1 and tasks[0]["origin"] == "automatic"
    automatic = completed(browser, tasks[0]["id"])
    assert automatic["new_alerts"] == 1 and automatic["processed_events"] == 5
    alerts = get(browser, "/alerts")["items"]
    assert len(alerts) == 1
    alert_id = alerts[0]["id"]
    summary = get(browser, "/alerts?status=active&limit=3&view=summary")
    assert summary["total"] == 1 and len(summary["items"]) == 1
    item = summary["items"][0]
    assert item["id"] == alert_id and item["status"] == alerts[0]["status"]
    assert item["finding"] == {key: alerts[0]["finding"][key] for key in (
        "rule_id", "rule_version", "severity", "trigger_time_us", "group_values"
    )}
    assert len(get(browser, f"/alerts/{alert_id}")["finding"]["evidence"]) == 5
    evidence = get(browser, f"/alerts/{alert_id}/evidence")["items"]
    assert len(evidence) == 5
    assert [item["event"]["event_index"] for item in evidence] == [1, 2, 3, 4, 5]
    for role in ("analyst", "auditor"):
        member_name = "smoke_" + role
        member_password = secrets.token_urlsafe(24)
        write(browser, session["csrf_token"], "/users", {
            "username": member_name, "password": member_password, "role": role,
        })
        member = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                             urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        member_session = write(member, "", "/auth/login", {"username": member_name, "password": member_password})
        assert member_session["user"]["role"] == role
        assert len(get(member, f"/alerts/{alert_id}/evidence")["items"]) == 5
        if role == "analyst":
            key = secrets.token_hex(16)
            path = f'/tasks/{automatic["id"]}/rerun'
            rerun = write(member, member_session["csrf_token"], path, {}, key)
            assert write(member, member_session["csrf_token"], path, {}, key)["id"] == rerun["id"]
            result = completed(member, rerun["id"])
            assert result["snapshot_hash"] == automatic["snapshot_hash"]
            assert result["new_alerts"] == 0 and result["reused_alerts"] == 1
        else:
            try:
                write(member, member_session["csrf_token"], "/tasks", {"dataset_id": dataset_id}, secrets.token_hex(16))
            except urllib.error.HTTPError as error:
                assert error.code == 403
            else:
                raise AssertionError("auditor created an analysis task")
    assert len(get(browser, "/alerts")["items"]) == 1

    # 从空源启动并等待下一次计划拉取。
    csrf = session["csrf_token"]
    assert get(browser, "/log-sources/options")[0]["source_ref"] == "synthetic-source"
    source = write(browser, csrf, "/log-sources", {
        "source_ref": "synthetic-source", "name": "server-node-01",
        "format": "ssh_rfc3339", "interval_seconds": 30, "enabled": True,
    }, secrets.token_hex(16))
    source_path = "/log-sources/" + source["id"]

    def until(fetch, predicate, seconds):
        deadline = time.monotonic() + seconds
        result = None
        while time.monotonic() < deadline:
            result = fetch()
            if predicate(result):
                return result
            time.sleep(0.25)
        raise AssertionError(f"未观察到预期状态，最后结果为 {result}")

    def source_state():
        state = get(browser, source_path)
        assert not state["last_error"], state
        return state

    assert until(source_state, lambda state: state["last_success_at_us"] is not None, 15)["next_offset"] == 0
    start = time.monotonic()
    with (fixture / "export" / "ssh.log").open("ab") as file:
        file.write(raw)
    datasets_path = "/datasets?log_source_id=" + source["id"]
    batch = until(lambda: get(browser, datasets_path)["items"], bool, 45)[0]
    assert batch["batch"]["generation"] == "synthetic-1"
    assert batch["batch"]["start_offset"] == 0 and batch["batch"]["end_offset"] == len(raw)
    assert source_state()["next_offset"] == len(raw)
    collected_tasks = get(browser, "/tasks?dataset_id=" + batch["id"])["items"]
    assert len(collected_tasks) == 1 and collected_tasks[0]["origin"] == "automatic"
    collected_task = completed(browser, collected_tasks[0]["id"])
    assert collected_task["new_alerts"] == 1 and collected_task["total_events"] == 5
    collected_alerts = get(browser, "/alerts?dataset_id=" + batch["id"])["items"]
    assert len(collected_alerts) == 1
    collected_evidence = get(browser, "/alerts/" + collected_alerts[0]["id"] + "/evidence")["items"]
    assert len(collected_evidence) == 5
    for ordinal in range(1, 6):
        line = get(browser, "/datasets/" + batch["id"] + "/lines/" + str(ordinal))
        assert hashlib.sha256(line["text"].encode()).hexdigest() == line["raw_hash"]
    print(f"合成日志追加至告警与证据可查耗时 {time.monotonic()-start:.2f}s")

    # 同一批五条日志在新阈值下不再触发，历史任务重跑仍复用 v1 告警。
    rule_path = "/rules/R-001"
    original = get(browser, rule_path + "/versions/1")["snapshot"]
    spec = {**original["spec"], "threshold": 6}
    draft = write(browser, csrf, rule_path + "/draft", {"spec": spec, "draft_revision": 0}, method="PUT")
    published = write(browser, csrf, rule_path + "/publish", {
        "draft_revision": draft["draft_revision"], "row_version": draft["row_version"],
    })
    assert published["snapshot"]["version"] == 2
    updated = write(browser, csrf, "/tasks", {"dataset_id": dataset_id}, secrets.token_hex(16))
    result = completed(browser, updated["id"])
    assert published["snapshot"] in result["snapshot"]["rules"]
    assert result["new_alerts"] == result["reused_alerts"] == 0
    disabled = write(browser, csrf, rule_path + "/enabled", {
        "enabled": False, "row_version": published["row_version"],
    }, method="PATCH")
    assert disabled["enabled"] is False
    assert {r["rule_id"] for r in get(browser, "/rules?enabled=true")} == {"R-003", "R-004", "R-005"}
    history = get(browser, rule_path + "/versions")["items"]
    assert [item["snapshot"]["version"] for item in history] == [2, 1]
    assert history[1]["snapshot"] == original
    rerun = write(browser, csrf, "/tasks/" + automatic["id"] + "/rerun", {}, secrets.token_hex(16))
    result = completed(browser, rerun["id"])
    assert result["snapshot_hash"] == automatic["snapshot_hash"]
    assert result["reused_alerts"] == 1 and result["new_alerts"] == 0

    logout = urllib.request.Request(origin + "/api/v1/auth/logout", method="POST", headers={
        "Origin": origin, "X-CSRF-Token": session["csrf_token"],
    })
    with browser.open(logout, timeout=5) as response:
        assert response.status == 204
    try:
        browser.open(origin + "/api/v1/auth/me", timeout=5).close()
    except urllib.error.HTTPError as error:
        assert error.code == 401
    else:
        raise AssertionError("logout left a valid session")
    try:
        browser.open(origin + "/api/v1/datasets", timeout=5).close()
    except urllib.error.HTTPError as error:
        assert error.code == 401
    else:
        raise AssertionError("anonymous dataset query succeeded")


if __name__ == "__main__":
    main()
