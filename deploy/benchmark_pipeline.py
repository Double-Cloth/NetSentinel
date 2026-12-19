"""用独立临时服务器验证两个来源的首次导入、自动分析、证据与重跑。"""

import argparse
import ctypes
import hashlib
import http.cookiejar
import json
import os
import secrets
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from pathlib import Path

from smoke_release import ensure_fixture_rule, get, post, require


RULES = Path(__file__).resolve().parents[1] / "engine/testdata/rules"
# 按单来源的事件序号列出触发位置和连续证据数，独立于引擎的实际输出。
GOLD = {
    "ssh_rfc3339": [(1, 55, 5), (3, 56, 6), (4, 105, 5), (4, 155, 5), (5, 160, 10)],
    "nginx_combined": [(2, 70, 20), (6, 101, 1), (7, 170, 20), (8, 210, 10)],
}
RESULT_SHA256 = {
    "ssh_rfc3339": "cbd91b10bc838f0614f4585b702bf63d978df7b67ee0cdd8d04f6c56177b214e",
    "nginx_combined": "e94ad7b574aa63d7cb13d48606b9277250f1b6958cf9d91e67cb2d105d5432f6",
}


def fixtures(total):
    """沿用引擎基准的触发顺序，固定主机和常规流量，使每份原文不超过 4 MiB。"""
    ssh, web = [], []
    start = datetime(2026, 1, 1, tzinfo=timezone.utc)
    for n in range(1, total // 2 + 1):
        at = start + timedelta(seconds=2 * (n - 1))
        ip = f"192.0.2.{n % 100 + 1}"
        actor, method, peer = f"u{n % 8}", "Accepted", ip
        if 51 <= n <= 56:
            actor, peer = "root", "192.0.2.201"
            if n != 56:
                method = "Failed"
        elif 101 <= n <= 105:
            actor, method, peer = f"u{n}", "Failed", "192.0.2.202"
        elif 151 <= n <= 160:
            actor, method, peer = f"invalid user u{n}", "Failed", "192.0.2.203"
        ssh.append(f"{at:%Y-%m-%dT%H:%M:%SZ} lab sshd: {method} password for {actor} from {peer} port 1\n")

        path, status = "/", 200
        if 51 <= n <= 70:
            path, status, ip = f"/missing/{n}", 404, "192.0.2.211"
        elif n == 101:
            path, ip = "/.env", "192.0.2.212"
        elif 151 <= n <= 170:
            status = 503
        elif 201 <= n <= 210:
            path, status, ip = f"/denied/{n}", 403, "192.0.2.213"
        # 明确用英文月份，避免操作系统区域设置改变 Nginx 时间戳。
        stamp = (at + timedelta(seconds=1)).strftime("%d/Jan/%Y:%H:%M:%S +0000")
        web.append(f'{ip} - - [{stamp}] "GET {path} HTTP/1.1" {status} 0 "-" "-"\n')
    return {"ssh_rfc3339": "".join(ssh).encode(), "nginx_combined": "".join(web).encode()}


def peak_bytes(process):
    if sys.platform == "win32":
        from ctypes import wintypes

        class Counters(ctypes.Structure):
            _fields_ = [("size", wintypes.DWORD), ("faults", wintypes.DWORD),
                        ("peak", ctypes.c_size_t), ("rest", ctypes.c_size_t * 7)]

        info = Counters()
        size = ctypes.sizeof(info)
        handle = wintypes.HANDLE(int(process._handle))
        if not ctypes.windll.psapi.GetProcessMemoryInfo(handle, ctypes.byref(info), size):
            raise ctypes.WinError()
        return info.peak
    if sys.platform.startswith("linux"):
        for line in Path(f"/proc/{process.pid}/status").read_text().splitlines():
            if line.startswith("VmHWM:"):
                return int(line.split()[1]) * 1024
    raise RuntimeError("需要支持峰值工作集的 Windows 或带 /proc 的 Linux")


@contextmanager
def server(binary):
    with tempfile.TemporaryDirectory(prefix="netsentinel-pipeline-") as temp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            address = "127.0.0.1:" + str(sock.getsockname()[1])
        origin = "http://" + address
        env = dict(os.environ, NETSENTINEL_ADDR=address, NETSENTINEL_DATA_DIR=temp,
                   NETSENTINEL_NOTIFICATION_KEY="", NETSENTINEL_SOURCES_DIR="", NETSENTINEL_PUBLIC_ORIGIN="")
        password = secrets.token_urlsafe(32)
        for args, data in [(["-migrate"], b""), (["-init-admin", "measure"], (password + "\n").encode())]:
            subprocess.run([binary, *args], input=data, check=True, env=env, capture_output=True, timeout=30)
        browser = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                              urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        with subprocess.Popen([binary], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as child:
            try:
                deadline = time.monotonic() + 15
                while True:
                    require(child.poll() is None, "临时服务器提前退出")
                    try:
                        get(browser, origin, "/health/ready")
                        break
                    except urllib.error.URLError:
                        if time.monotonic() > deadline:
                            raise
                        time.sleep(0.04)
                login = post(browser, origin, "", "/auth/login", {"username": "measure", "password": password}, 200)
                yield child, browser, origin, login["csrf_token"]
            finally:
                child.terminate()
                try:
                    child.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    child.kill()


def upload(browser, origin, csrf, fmt, raw):
    boundary = secrets.token_hex(16)
    config = json.dumps({"format": fmt, "source_host": "lab"}).encode()
    data = (f'--{boundary}\r\nContent-Disposition: form-data; name="config"\r\n\r\n'.encode() + config
            + f'\r\n--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="fixture.log"\r\n\r\n'.encode()
            + raw + f"\r\n--{boundary}--\r\n".encode())
    req = urllib.request.Request(origin + "/api/v1/datasets", data=data, headers={
        "Origin": origin, "X-CSRF-Token": csrf, "Content-Type": "multipart/form-data; boundary=" + boundary,
    })
    with browser.open(req, timeout=150) as response:
        require(response.status == 201, "未发生首次导入")
        return json.load(response)["data"]["dataset"]


def wait_task(browser, origin, task_id):
    deadline = time.monotonic() + 150
    while time.monotonic() < deadline:
        task = get(browser, origin, "/tasks/" + task_id)
        if task["status"] == "succeeded":
            require(task["created_at_us"] <= task["started_at_us"] <= task["finished_at_us"],
                    "任务入队、领取和完成时间错序")
            return task
        require(task["status"] != "failed", f'分析失败 {task["phase"]} {task.get("error_code")} {task["processed_events"]}')
        time.sleep(0.05)
    raise TimeoutError("等待分析终态超时")


def check_output(fmt, dataset, lines, alerts):
    expected = {(f"R-{rule:03d}", end): size for rule, end, size in GOLD[fmt]}
    require(len(alerts) == len(expected), "告警条数不符")
    rows = []
    for alert in alerts:
        finding = alert["finding"]
        rule, end = finding["rule_id"], finding["trigger_event_index"]
        size = expected.pop((rule, end))
        require(finding["dataset_id"] == dataset and finding["rule_version"] == 1, "规则版本或数据集不符")
        require(finding["engine_semantics_version"] == "1.0.0", "语义版本有变化，请复核金标准")
        count = size - 1 if rule == "R-003" else size
        reason = "COUNT_THRESHOLD_ENTERED"
        if rule == "R-003":
            reason = "SEQUENCE_COMPLETED"
            require(finding["stage_counts"] == {"start": 5, "finish": 1}, "序列阶段计数不符")
        if rule in ("R-002", "R-004", "R-008"):
            reason = "DISTINCT_THRESHOLD_ENTERED"
            require(finding["actual_distinct"] == count, "去重数不符")
        require(finding["reason_code"] == reason and finding["actual_count"] == finding["threshold"] == count,
                f"{rule} 原因或阈值不符")
        evidence = finding["evidence"]
        require(len(evidence) == size, "证据条数不符")
        for i, item in enumerate(evidence, end - size + 1):
            ref = item["raw_ref"]
            require(item["event_index"] == ref["line_no"] == i, "证据位置不符")
            require(ref["raw_hash"] == hashlib.sha256(lines[i - 1]).hexdigest(), "原始证据摘要不符")
            if rule == "R-003":
                require(item["stage_id"] == ("finish" if i == end else "start"), "序列顺序不符")
        rows.append([rule, end, reason, count, [e["raw_ref"]["raw_hash"] for e in evidence]])
    require(not expected, "缺少预期告警")
    return hashlib.sha256(json.dumps(sorted(rows), separators=(",", ":")).encode()).hexdigest()


def measure(binary, inputs):
    with server(binary) as (process, browser, origin, csrf):
        installed = {r["rule_id"]: r["snapshot"] for r in get(browser, origin, "/rules?enabled=true")}
        require("R-001" in installed, "缺少内置 R-001")
        for n in range(1, 9):
            ensure_fixture_rule(browser, origin, csrf, installed, RULES, f"R-{n:03d}")
        cases = []
        begin = time.perf_counter()
        for fmt, raw in inputs.items():
            started = time.perf_counter()
            dataset = upload(browser, origin, csrf, fmt, raw)
            imported = time.perf_counter()
            require(dataset["status"] == "ready" and dataset["valid_lines"] == raw.count(b"\n"), "解析行数不符")
            tasks = get(browser, origin, "/tasks?dataset_id=" + dataset["id"])["items"]
            require(len(tasks) == 1 and tasks[0]["origin"] == "automatic", "没有唯一自动任务")
            task = wait_task(browser, origin, tasks[0]["id"])
            path = "/alerts?dataset_id=" + dataset["id"]
            page = get(browser, origin, path)
            alerts = page["items"]
            require(page["total"] == len(alerts) and not page["has_more"], "告警总数或分页不符")
            cases.append((fmt, raw, task, path, alerts, imported - started))
        elapsed = time.perf_counter() - begin
        report = {"wall_ms": round(elapsed * 1000, 3), "peak_bytes": peak_bytes(process)}
        for fmt, raw, task, path, alerts, imported in cases:
            stats = task["stats"]
            require(stats["input_events"] == task["processed_events"] == raw.count(b"\n"), "事件计数不符")
            require(stats["findings"] == task["new_alerts"] == len(alerts), "新增计数不符")
            require(len(stats["rules"]) == 4 and all(x["evaluated_events"] == stats["input_events"]
                                                    for x in stats["rules"].values()), "规则求值数不符")
            digest = check_output(fmt, task["dataset_id"], raw.splitlines(keepends=True), alerts)
            require(digest == RESULT_SHA256[fmt], "规则、触发位置、原因或证据摘要有变化")
            rerun = post(browser, origin, csrf, f'/tasks/{task["id"]}/rerun', {}, 202, secrets.token_hex(16))
            replay = wait_task(browser, origin, rerun["id"])
            require(replay["snapshot_hash"] == task["snapshot_hash"] and replay["new_alerts"] == 0
                    and replay["reused_alerts"] == len(alerts), "重跑未完全复用")
            after = get(browser, origin, path)["items"]
            fingerprints = lambda items: sorted((a["id"], a["finding"]["fingerprint"],
                                                 a["finding"]["result_digest"]) for a in items)
            require(fingerprints(alerts) == fingerprints(after), "重跑改变了告警、指纹或摘要")
            report[fmt] = {
                "upload_ms": round(imported * 1000, 3),
                "queue_ms": (task["started_at_us"] - task["created_at_us"]) / 1000,
                "task_ms": (task["finished_at_us"] - task["started_at_us"]) / 1000,
                "engine_ns": stats["engine_elapsed_ns"], "groups": stats["peak_groups"],
                "refs": stats["peak_buffered_refs"], "alerts": stats["findings"],
                "evidence": stats["evidence_refs"], "reused": replay["reused_alerts"], "gold_sha256": digest,
            }
        return report


def query_benchmark(binary):
    """按单任务两千条告警上限分五批导入十万行，其中一万个独立分组各命中一次 R-006。"""
    with server(binary) as (_, browser, origin, csrf):
        installed = {r["rule_id"]: r["snapshot"] for r in get(browser, origin, "/rules?enabled=true")}
        ensure_fixture_rule(browser, origin, csrf, installed, RULES, "R-006")
        for batch in range(5):
            lines = []
            for n in range(batch * 20000, (batch + 1) * 20000):
                ip = f"198.{18 + n // 65536}.{n // 256 % 256}.{n % 256}"
                path = "/.env" if n % 10 == 0 else "/"
                lines.append(f'{ip} - - [01/Jan/2026:00:00:00 +0000] "GET {path} HTTP/1.1" 200 0 "-" "-"\n')
            raw = "".join(lines).encode()
            require(len(raw) <= 4 * 1024 * 1024, "查询夹具过大")
            dataset = upload(browser, origin, csrf, "nginx_combined", raw)
            tasks = get(browser, origin, "/tasks?dataset_id=" + dataset["id"])["items"]
            done = wait_task(browser, origin, tasks[0]["id"])
            require(done["new_alerts"] == 2000 and done["processed_events"] == 20000, "查询负载不符")
        prefix = "/alerts?status=active&rule_id=R-006&severity=high&limit=25"
        latencies = {"full": [], "summary": []}
        sizes = {"full": 0, "summary": 0}
        ids = []
        for index, offset in enumerate(range(0, 2500, 25)):
            pages = {}
            # 交替先后次序，两种视图使用同一库、同一筛选和同一页。
            for view in (("summary", "full") if index % 2 else ("full", "summary")):
                path = prefix + "&offset=" + str(offset) + ("&view=summary" if view == "summary" else "")
                start = time.perf_counter()
                with browser.open(origin + "/api/v1" + path, timeout=10) as response:
                    raw = response.read()
                page = json.loads(raw)["data"]
                latencies[view].append(round((time.perf_counter() - start) * 1000, 3))
                sizes[view] += len(raw)
                require(page["total"] == 10000 and len(page["items"]) == 25 and page["has_more"], "分页错误")
                pages[view] = page["items"]
            for full, summary in zip(pages["full"], pages["summary"]):
                expected = {key: full["finding"][key] for key in (
                    "rule_id", "rule_version", "severity", "trigger_time_us", "group_values"
                )}
                require(summary == {**full, "finding": expected}, "摘要与完整列表不一致")
                ids.append(full["id"])
        require(ids == sorted(set(ids)), "同一触发时间的多个页存在重复或错序")
        return {"query": prefix, "offset_step": 25, "ms": latencies["full"],
                "p95_ms": sorted(latencies["full"])[94], "summary_ms": latencies["summary"],
                "summary_p95_ms": sorted(latencies["summary"])[94], "response_bytes": sizes}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("server", type=Path, help="本地编译的 backend/cmd/server")
    parser.add_argument("--events", type=int, choices=(10000, 100000))
    parser.add_argument("--check-only", action="store_true", help="每种规模只核对一轮")
    parser.add_argument("--queries", action="store_true", help="只运行十万事件、一万告警的列表查询")
    args = parser.parse_args()
    binary = args.server.resolve(strict=True)
    if args.queries:
        print(json.dumps(query_benchmark(binary), sort_keys=True))
        return
    for size in [args.events] if args.events else [10000, 100000]:
        inputs = fixtures(size)
        require(all(len(data) <= 4 * 1024 * 1024 for data in inputs.values()), "夹具超出单文件限额")
        meta = {"events": size, "server_sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
                "input_sha256": {fmt: hashlib.sha256(data).hexdigest() for fmt, data in inputs.items()}}
        print(json.dumps(meta, sort_keys=True), flush=True)
        for index in range(1 if args.check_only else 6):
            report = measure(binary, inputs)
            report.update(events=size, round=index, events_per_s=round(size * 1000 / report["wall_ms"], 2))
            print(json.dumps(report, sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
