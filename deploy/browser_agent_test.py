"""仅用于隔离浏览器回归的本地工具协议对端，不接触真实实例。"""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from threading import Thread


class TestModel(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        if self.path != '/v1/chat/completions':
            self.send_error(404)
            return
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        messages = body['messages']
        if body.get('tool_choice') == 'auto':
            self.workspace(messages)
            return
        initial = json.loads(messages[1]['content'])
        root = initial['alert']
        args = {'alert': root, 'purpose': '核对事件', 'offset': 0}
        name = 'list_evidence'
        if len(messages) > 2 and initial['goal'] == '解释本次命中':
            # 模拟读到命中证据后始终提交无效引用，核对上限和部分结果。
            name = 'finish_investigation'
            args = {'purpose': '提交报告', 'hypothesis': '暂无法判断', 'check': '复核规则与业务基线',
                    'refs': ['E_foreign'], 'decision': 'explained'}
        elif len(messages) > 2:
            observed = json.loads(messages[-1]['content'])['data']
            if 'scope' not in observed:
                name = 'search_context_events'
                args['mode'] = 'later_success'
            else:
                evidence = json.loads(messages[3]['content'])['data']['items']
                successes = observed['items']
                name = 'finish_investigation'
                args = {'purpose': '提交报告', 'hypothesis': '暂无法判断', 'check': '核实账户操作人',
                        'refs': [evidence[0]['ref'], successes[0]['ref'] if successes else observed['ref']],
                        'decision': 'later_success' if successes else 'no_success_in_scope'}
        self.tool_call(messages, name, args)

    def workspace(self, messages):
        if messages[-1]['role'] == 'tool':
            page = json.loads(messages[-1]['content'])
            self.reply({'role': 'assistant', 'content': f"查到 {len(page['items'])} 条高危告警，请核对下方记录。"})
        elif len(messages) == 2:
            self.tool_call(messages, 'list_alerts', {'severity': 'high'})
        else:
            target = json.loads(messages[-2]['content'])['references'][0]
            self.tool_call(messages, 'prepare_alert', {'id': target, 'action': 'claim'})

    def tool_call(self, messages, name, args):
        call = {'id': str(len(messages)), 'type': 'function',
                'function': {'name': name, 'arguments': json.dumps(args)}}
        self.reply({'role': 'assistant', 'tool_calls': [call]})

    def reply(self, message):
        data = json.dumps({'choices': [{'message': message}]}).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)


@contextmanager
def test_model():
    with ThreadingHTTPServer(('127.0.0.1', 0), TestModel) as server:
        worker = Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield f'http://127.0.0.1:{server.server_port}/v1'
        finally:
            server.shutdown()
            worker.join()
