"""放行公司 BGE 域名：备份单项配置、事务追加、通知运行实例并验证。

在目标服务器以具有 Docker 运维权限的账号运行，仅用于已获授权的维护。
不借用平台用户身份；维护审计标记为 operator，记录修改前后值和操作目录。
可由调用器在内存中传入 _probe_token 以直测模型，凭据不写入文件或输出。
"""
import datetime
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import time
import urllib.error
import urllib.request
import uuid


HOST = 'algoagent.zhuaninc.com'
KEY = 'ssrf.whitelist'
APP = 'weknora-images-app'
REDIS = 'weknora-images-redis'
BASE = Path('/home/work/apps/weknora-mcp-images-20261109')
token = globals().pop('_probe_token', None)
os.umask(0o077)


def run(*args, data=None):
    return subprocess.check_output(args, input=data, stderr=subprocess.PIPE, timeout=20)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -v ON_ERROR_STOP=1 -qAt -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               data=query.encode()).decode().strip()


def literal(value):
    return "'" + value.replace("'", "''") + "'"


def setting():
    raw = sql("SELECT to_jsonb(s)::text FROM system_settings s WHERE key='ssrf.whitelist'")
    return json.loads(raw) if raw else None


def protected():
    # 模型包含凭据，只记录不可逆摘要，不导出凭据。
    queries = []
    for name in ('models', 'system_settings'):
        exclude = " WHERE key<>'ssrf.whitelist'" if name == 'system_settings' else ''
        queries.append("SELECT '%s',count(*),md5(coalesce(string_agg(h,'' ORDER BY h),'')) "
                       "FROM (SELECT md5(to_jsonb(t)::text) h FROM %s t%s) q" % (name, name, exclude))
    return sql(';'.join(queries))


def containers():
    names = run('docker', 'ps', '--format', '{{.Names}}').decode().split()
    result = {}
    for name in names:
        obj = inspect(name)
        result[name] = {'id': obj['Id'], 'image': obj['Image'],
                        'started': obj['State']['StartedAt'], 'restarts': obj['RestartCount']}
    return result


class RedisConnection:
    def __init__(self, env):
        app_networks = inspect(APP)['NetworkSettings']['Networks']
        redis_networks = inspect(REDIS)['NetworkSettings']['Networks']
        common = sorted(set(app_networks) & set(redis_networks))
        assert common, '应用与 Redis 无公共网络，停止修改'
        self.sock = socket.create_connection((redis_networks[common[0]]['IPAddress'], 6379), timeout=5)
        self.file = self.sock.makefile('rb')
        password = env.get('REDIS_PASSWORD', '')
        if password:
            username = env.get('REDIS_USERNAME', '')
            args = ('AUTH', username, password) if username else ('AUTH', password)
            assert self.command(*args) == 'OK', 'Redis 认证失败'

    def read(self):
        line = self.file.readline()
        assert line.endswith(b'\r\n'), 'Redis 响应不完整'
        kind, content = line[:1], line[1:-2]
        if kind == b'+':
            return content.decode()
        if kind == b':':
            return int(content)
        if kind == b'*':
            return [self.read() for _ in range(int(content))]
        if kind == b'$':
            length = int(content)
            if length == -1:
                return None
            data = self.file.read(length + 2)
            assert len(data) == length + 2 and data.endswith(b'\r\n')
            return data[:-2].decode()
        raise RuntimeError('Redis 命令失败；未输出服务端内容以保护凭据')

    def command(self, *parts):
        encoded = [str(x).encode() for x in parts]
        raw = ('*%d\r\n' % len(encoded)).encode()
        raw += b''.join(('$%d\r\n' % len(x)).encode() + x + b'\r\n' for x in encoded)
        self.sock.sendall(raw)
        return self.read()

    def close(self):
        self.file.close()
        self.sock.close()


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def fetch(path):
    with opener.open('http://192.168.24.143:8081' + path, timeout=8) as response:
        assert response.status == 200
        return response.read()


def probe_models():
    if not token:
        return {'executed': False, 'reason': '未提供内存凭据'}
    cases = [
        ('embedding', '/embeddings', {'model': 'bge-m3', 'input': ['知识库连接测试'], 'encoding_format': 'float'}),
        ('rerank', '/rerank', {'model': 'bge-reranker-base', 'query': '知识库',
                               'documents': ['知识库用于管理业务知识', '今天的天气很好']}),
    ]
    result = {}
    for name, path, body in cases:
        req = urllib.request.Request('http://' + HOST + '/algo' + path,
                                     data=json.dumps(body, ensure_ascii=False).encode(),
                                     headers={'Content-Type': 'application/json',
                                              'Authorization': 'Bearer ' + token}, method='POST')
        with opener.open(req, timeout=15) as response:
            assert response.status == 200, '模型接口未返回 200'
            obj = json.load(response)
            if name == 'embedding':
                assert len(obj['data']) == 1 and len(obj['data'][0]['embedding']) == 1024
                result[name] = {'status': 200, 'dimension': 1024}
            else:
                assert sorted(x['index'] for x in obj['results']) == [0, 1]
                assert all(isinstance(x['relevance_score'], (int, float)) for x in obj['results'])
                result[name] = {'status': 200, 'results': len(obj['results'])}
    return result


def main():
    app = inspect(APP)
    assert app['State'].get('Health', {}).get('Status') == 'healthy', '后端不健康，停止修改'
    env = dict(x.split('=', 1) for x in app['Config']['Env'] if '=' in x)
    channel = 'weknora:system_settings:changed'
    if env.get('WEKNORA_REDIS_NAMESPACE', '').strip():
        channel += ':' + env['WEKNORA_REDIS_NAMESPACE'].strip()
    redis = RedisConnection(env)
    try:
        subscribers = redis.command('PUBSUB', 'NUMSUB', channel)
        assert subscribers[1] >= 1, '无动态配置订阅者，停止修改'
        previous = setting()
        old_list = previous['value'] if previous else [x.strip() for x in env.get('SSRF_WHITELIST', '').split(',') if x.strip()]
        assert isinstance(old_list, list) and all(isinstance(x, str) for x in old_list)
        new_list = list(old_list)
        if HOST not in {x.lower() for x in new_list}:
            new_list.append(HOST)
        root = Path('/home/work/apps/weknora-bge-whitelist-' + datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ') + '-' + uuid.uuid4().hex[:6])
        root.mkdir(mode=0o700)
        before = {'setting': previous, 'effective_primary': old_list,
                  'extra': env.get('SSRF_WHITELIST_EXTRA', ''), 'containers': containers(),
                  'protected': protected(), 'compose_sha256': hashlib.sha256((BASE / 'compose.json').read_bytes()).hexdigest(),
                  'config_sha256': hashlib.sha256((BASE / 'config.yaml').read_bytes()).hexdigest()}
        (root / 'before.json').write_text(json.dumps(before, ensure_ascii=False, indent=2))
        since = datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        assert inspect(APP)['Id'] == app['Id'], '实例发生变化，停止修改'
        expected = json.dumps(previous, ensure_ascii=False)
        encoded = json.dumps(new_list, ensure_ascii=False)
        description = ('SSRF 防护白名单。可填入 example.com / *.foo.com / 10.0.0.0/8 / 2001:db8::1。'
                       '修改后立即生效。SSRF_WHITELIST_EXTRA 环境变量仍由部署方维护，不在此处覆盖。')
        details = json.dumps({'key': KEY, 'value_type': 'string_list', 'old_value': old_list,
                              'new_value': new_list, 'mechanism': 'authorized_maintenance',
                              'record_directory': str(root)}, ensure_ascii=False)
        # 短事务锁定设置表，比较备份快照后仅更新这一项；不伪造平台账号。
        query = """BEGIN;
SET LOCAL lock_timeout='5s';
LOCK TABLE system_settings IN SHARE ROW EXCLUSIVE MODE;
DO $check$ BEGIN
 IF coalesce((SELECT to_jsonb(s) FROM system_settings s WHERE key='ssrf.whitelist'),'null'::jsonb)
    IS DISTINCT FROM %s::jsonb THEN RAISE EXCEPTION '配置已变化，停止修改'; END IF;
END $check$;
INSERT INTO system_settings (key,value,value_type,category,description,is_secret,requires_restart,last_modified_by,created_at,updated_at)
VALUES ('ssrf.whitelist',%s::jsonb,'string_list','security',%s,false,false,'',now(),now())
ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value,value_type=EXCLUDED.value_type,last_modified_by='',updated_at=now();
INSERT INTO audit_logs (tenant_id,actor_user_id,actor_role,action,target_type,target_id,outcome,details)
VALUES (0,'','operator','system.setting_changed','system_setting','ssrf.whitelist','success',%s::jsonb);
COMMIT;
""" % (literal(expected), literal(encoded), literal(description), literal(details))
        sql(query)
        current = setting()
        assert current['value'] == new_list, '配置写入后核对失败'
        recipients = redis.command('PUBLISH', channel, json.dumps({'key': KEY, 'origin_id': 'authorized-maintenance-' + root.name}))
        assert recipients >= 1, '配置已保存但通知失败，需重新发布通知'
        applied = []
        for _ in range(20):
            logs = run('docker', 'logs', '--since', since, APP).decode(errors='replace')
            applied = [x for x in logs.splitlines() if 'SSRF whitelist applied (%d primary entries' % len(new_list) in x]
            if applied:
                break
            time.sleep(0.2)
        assert applied, '配置已保存，但尚未观测到运行实例加载确认'
        (root / 'applied.log').write_text('\n'.join(applied))
        assert inspect(APP)['Id'] == app['Id'], '实例发生变化，需核对重新加载状态'
        assert before['protected'] == protected(), '检测到模型或其他设置变化，请核对并发操作；不覆盖它们'
        assert before['containers'] == containers(), '检测到容器变化，请核对并发操作；不重启或还原它们'
        assert before['compose_sha256'] == hashlib.sha256((BASE / 'compose.json').read_bytes()).hexdigest()
        assert before['config_sha256'] == hashlib.sha256((BASE / 'config.yaml').read_bytes()).hexdigest()
        assert inspect(APP)['State']['Health']['Status'] == 'healthy'
        # 8081 是前端，/health 可能回退到 SPA；直接检查后端真实健康接口。
        network = next(iter(inspect(APP)['NetworkSettings']['Networks'].values()))
        with opener.open('http://' + network['IPAddress'] + ':8080/health', timeout=8) as response:
            assert response.status == 200 and json.load(response)['status'] == 'ok'
        assert fetch('/').lstrip().lower().startswith(b'<!doctype html>')
        probes = probe_models()
        verified = {'host': HOST, 'primary': new_list, 'extra_preserved': True,
                    'runtime_applied': True, 'notified_subscribers': recipients,
                    'containers_unchanged': True, 'models_and_other_settings_unchanged': True,
                    'compose_and_config_unchanged': True, 'health': 200, 'probes': probes,
                    'record_directory': str(root)}
        (root / 'verified.json').write_text(json.dumps(verified, ensure_ascii=False, indent=2))
        print(json.dumps(verified, ensure_ascii=False))
    finally:
        redis.close()


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        # 仅输出异常类型，避免 HTTP/命令异常将认证载荷写入日志。
        print(json.dumps({'status': 'incomplete', 'error_type': type(error).__name__}, ensure_ascii=False))
        raise SystemExit(1)
