"""在临时数据库和随机回环端口运行浏览器回归，不复用任何工作实例。"""
import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import secrets
import signal
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

from browser_agent_test import test_model


def free_port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


@contextmanager
def process(command, env, cwd, log):
    child = subprocess.Popen(command, env=env, cwd=cwd, stdout=log, stderr=log,
        start_new_session=os.name != 'nt')
    try:
        yield child
    finally:
        if child.poll() is None:
            if os.name == 'nt':
                subprocess.run(['taskkill', '/PID', str(child.pid), '/T', '/F'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            else:
                os.killpg(child.pid, signal.SIGTERM)
            try:
                child.wait(timeout=10)
            except subprocess.TimeoutExpired:
                if os.name != 'nt':
                    os.killpg(child.pid, signal.SIGKILL)
                else:
                    child.kill()
                child.wait()


def ready(child, url, seconds=20):
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if child.poll() is not None:
            raise RuntimeError('隔离服务提前退出')
        try:
            with client.open(url, timeout=1) as response:
                if response.status == 200:
                    return
        except (urllib.error.URLError, TimeoutError):
            pass
        time.sleep(.1)
    raise TimeoutError('隔离服务未就绪')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('server', type=Path, help='从当前源码构建的后端可执行文件')
    args = parser.parse_args()
    binary = args.server.resolve(strict=True)
    root = Path(__file__).resolve().parents[1]
    web = root / 'frontend'
    if not (web / 'dist/index.html').is_file():
        raise RuntimeError('请先在 frontend 执行 npm ci 和 npm run build')
    subprocess.run(['node', str(web / 'node_modules/typescript/bin/tsc'), '--noEmit', '-p', 'tsconfig.e2e.json'], cwd=web, check=True)
    with tempfile.TemporaryDirectory(prefix='netsentinel-browser-') as temporary, test_model() as model_url:
        temp = Path(temporary)
        (temp / 'data').mkdir()
        (temp / 'sources').mkdir()
        api_port, web_port = free_port(), free_port()
        while web_port == api_port:
            web_port = free_port()
        origin = f'http://127.0.0.1:{web_port}'
        env = dict(os.environ, NETSENTINEL_ADDR=f'127.0.0.1:{api_port}',
            NETSENTINEL_DATA_DIR=str(temp / 'data'), NETSENTINEL_PUBLIC_ORIGIN=origin,
            NETSENTINEL_SOURCES_DIR=str(temp / 'sources'), NETSENTINEL_SOURCE_TARGETS='',
            NETSENTINEL_NOTIFICATION_KEY='', NETSENTINEL_E2E_ORIGIN=origin,
            NETSENTINEL_AGENT_ENABLED='true', NETSENTINEL_AGENT_BASE_URL=model_url,
            NETSENTINEL_AGENT_MODEL='offline', NETSENTINEL_AGENT_API_KEY='synthetic',
            NETSENTINEL_E2E_PASSWORD=secrets.token_urlsafe(24))
        for command, data in [(['-migrate'], ''), (['-init-admin', 'browser_admin'], env['NETSENTINEL_E2E_PASSWORD'] + '\n')]:
            result = subprocess.run([str(binary), *command], env=env, input=data, encoding="utf-8",
                capture_output=True, timeout=30)
            if result.returncode:
                raise RuntimeError('隔离数据库初始化失败，请核对后端版本')
        config = temp / 'vite.config.mjs'
        config.write_text('export default ' + json.dumps({'root':str(web), 'preview':{
            'host':'127.0.0.1', 'port':web_port, 'strictPort':True,
            'proxy':{'/api':{'target':f'http://127.0.0.1:{api_port}'}}
        }}) + '\n', encoding='utf-8')
        with (temp / 'server.log').open('wb') as api_log, (temp / 'web.log').open('wb') as web_log:
            with process([str(binary)], env, root, api_log) as api:
                ready(api, f'http://127.0.0.1:{api_port}/api/v1/health/ready')
                with process(['node', str(web / 'node_modules/vite/bin/vite.js'), 'preview', '--config', str(config)], env, web, web_log) as frontend:
                    ready(frontend, origin)
                    # 直接运行 Node 入口，避免 npm 包装进程在超时后遗留浏览器子进程。
                    with process(['node', str(web / 'node_modules/@playwright/test/cli.js'), 'test'], env, web, None) as checks:
                        result = checks.wait(timeout=240)
                    if result:
                        raise RuntimeError('浏览器回归失败，见 frontend/playwright-report 和 test-results')
    print('隔离浏览器回归通过；临时服务、合成账号和数据已清理')


if __name__ == '__main__':
    main()
