#!/usr/bin/env python3
"""验证本次 Langfuse 登录、OTLP 写入、Session 关联与 Token 展示；不调用模型。"""
import base64
import http.cookiejar
import json
from pathlib import Path
import secrets
import struct
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT = Path('/home/work/apps/weknora-langfuse-20261110')
HOST = 'http://192.168.24.143:3000'


def varint(n):
    b = bytearray()
    while n > 127:
        b.append((n & 127) | 128)
        n >>= 7
    return bytes(b) + bytes([n])


def field(n, value):
    if isinstance(value, str):
        value = value.encode()
    return varint(n * 8 + 2) + varint(len(value)) + value


def attr(key, value):
    return field(9, field(1, key) + field(2, field(1, value)))


def main():
    secret = json.loads((ROOT / 'credentials.json').read_text())
    auth = 'Basic ' + base64.b64encode((secret['public_key'] + ':' + secret['secret_key']).encode()).decode()

    def api(path, data=None, content_type='application/json'):
        req = urllib.request.Request(HOST + path, data=data, headers={'Authorization': auth, 'Content-Type': content_type,
            'x-langfuse-ingestion-version': '4', 'x-langfuse-sdk-name': 'python', 'x-langfuse-sdk-version': '4.0.0'})
        with urllib.request.urlopen(req, timeout=30) as r:
            body = r.read()
            return json.loads(body) if body and 'json' in r.headers.get('Content-Type', '') else body

    # 首登验证不输出口令、Cookie 或用户资料。
    browser = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    with browser.open(HOST + '/api/auth/csrf', timeout=30) as r:
        csrf = json.load(r)['csrfToken']
    form = urllib.parse.urlencode({'email': 'admin@weknora.local', 'password': secret['admin'],
        'csrfToken': csrf, 'callbackUrl': HOST, 'json': 'true'}).encode()
    with browser.open(urllib.request.Request(HOST + '/api/auth/callback/credentials', data=form), timeout=30) as r:
        r.read()
    with browser.open(HOST + '/api/auth/session', timeout=30) as r:
        assert json.load(r).get('user'), '管理员登录未成功'
    print('PASS 管理员登录及项目 API 认证', flush=True)
    api('/api/public/projects')

    # 走与 WeKnora exporter 相同的 protobuf OTLP 接口；测试数字明确标为合成数据。
    trace_id = secrets.token_bytes(16)
    root_id = secrets.token_bytes(8)
    now = time.time_ns()
    session_id = 'deployment-check-' + time.strftime('%Y%m%d-%H%M%S')

    def span(span_id, name, attrs, parent=None):
        b = field(1, trace_id) + field(2, span_id) + field(5, name)
        if parent:
            b += field(4, parent)
        b += varint(6 * 8) + varint(1)
        b += varint(7 * 8 + 1) + struct.pack('<Q', now)
        b += varint(8 * 8 + 1) + struct.pack('<Q', now + 10000000)
        return b + b''.join(attr(k, v) for k, v in attrs.items())

    common = {'session.id': session_id, 'langfuse.trace.name': '部署验收（合成数据，无模型调用）',
        'langfuse.trace.metadata': json.dumps({'synthetic': True, 'purpose': 'deployment-smoke'})}
    root = span(root_id, 'deployment.smoke', dict(common, **{'langfuse.observation.type': 'SPAN'}))
    generation = span(secrets.token_bytes(8), 'synthetic.token-check', dict(common, **{
        'langfuse.observation.type': 'GENERATION', 'langfuse.observation.model.name': 'deployment-test-no-real-model',
        'langfuse.observation.usage_details': json.dumps({'input': 10, 'output': 5, 'total': 15}),
        'langfuse.observation.input': 'Synthetic test only; no model request.',
        'langfuse.observation.output': 'Synthetic response.',
        'langfuse.observation.metadata': json.dumps({'synthetic': True}),
    }), parent=root_id)
    scope = field(1, field(1, 'langfuse-sdk') + field(2, '4.0.0'))
    payload = field(1, field(2, scope + field(2, root) + field(2, generation)))
    api('/api/public/otel/v1/traces', payload, 'application/x-protobuf')
    print('PASS protobuf OTLP 写入', flush=True)
    trace = None
    for attempt in range(12):
        try:
            trace = api('/api/public/traces/' + trace_id.hex())
            if trace.get('sessionId') == session_id and len(trace.get('observations', [])) >= 2:
                break
        except urllib.error.HTTPError as e:
            if e.code != 404:
                raise
        time.sleep(5)
    assert trace and trace.get('sessionId') == session_id, 'Session 关联未写入'
    observations = trace.get('observations', [])
    gen = next(x for x in observations if x.get('name') == 'synthetic.token-check')
    usage = gen.get('usage', {})
    assert usage.get('input') == 10 and usage.get('output') == 5 and usage.get('total') == 15, 'Token 数量未正确读回'
    result = {'trace_id': trace_id.hex(), 'session_id': session_id, 'synthetic': True,
        'input': 10, 'output': 5, 'total': 15, 'observations': len(observations),
        'url': HOST + '/project/weknora-mcp-images/traces/' + trace_id.hex()}
    path = ROOT / 'smoke-result.json'
    path.write_text(json.dumps(result, ensure_ascii=False, indent=2))
    print('PASS Session 关联、两层调用树及 Token 10/5/15 读回（合成测试）', flush=True)
    print(json.dumps(result, ensure_ascii=False), flush=True)


if __name__ == '__main__':
    main()
