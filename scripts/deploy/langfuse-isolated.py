#!/usr/bin/env python3
"""为 192.168.24.143 的 MCP 图片版实例接入独立 Langfuse；凭证仅在服务器生成。"""
import argparse
import base64
import datetime
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import urllib.parse
import urllib.request

BASE = Path('/home/work/apps/weknora-mcp-images-20261109')
ROOT = Path('/home/work/apps/weknora-langfuse-20261110')
PREFIX = 'weknora-observe-'
PROJECT = 'weknora-observe'
DB = 'weknora_langfuse'
SERVICES = ['redis', 'clickhouse', 'minio', 'worker', 'web']


def run(args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def output(args):
    return subprocess.check_output(args, text=True)


def write_private(path, data):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, 'w') as f:
        f.write(data)


def compose(*args):
    run(['docker', 'compose', '--progress', 'plain', '-p', PROJECT, '-f', str(ROOT / 'compose.json'), *args])


def env_dict(value):
    if isinstance(value, dict):
        return dict(value)
    return dict(x.split('=', 1) for x in value if '=' in x)


def inspect(name):
    return json.loads(output(['docker', 'inspect', name]))[0]


def snapshot():
    names = output(['docker', 'ps', '--format', '{{.Names}}']).splitlines()
    return {n: {k: inspect(n)[k] for k in ('Id', 'Image', 'State')} for n in names}


def pg(sql):
    return output_pg(sql)


def output_pg(sql):
    return subprocess.check_output([
        'docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
        'exec psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At',
    ], input=sql, text=True)


def prepare():
    assert socket.gethostname().split('.')[0] == 'tjtx168-24-143'
    ROOT.mkdir(mode=0o700, exist_ok=True)
    os.chmod(ROOT, 0o700)
    assert not (ROOT / 'compose.json').exists(), '配置已存在，请核对进度后继续'
    assert shutil.disk_usage(ROOT).free > 5 * 1024**3, '磁盘不足 5 GiB'
    with socket.socket() as sock:
        sock.bind(('192.168.24.143', 3000))
    original = json.loads((BASE / 'compose.json').read_text())
    assert original['name'] == 'weknora-mcp-images'
    assert set(original['services']) == {'app', 'frontend', 'postgres', 'redis', 'docreader'}
    app = inspect('weknora-images-app')
    networks = list(app['NetworkSettings']['Networks'])
    assert len(networks) == 1
    write_private(ROOT / 'compose.app.before.json', (BASE / 'compose.json').read_text())
    write_private(ROOT / 'runtime.before.json', json.dumps(snapshot()))
    sql = (BASE / 'core-data-check.sh').read_text()
    sql = '\n'.join(line for line in sql.splitlines() if line.startswith('SELECT '))
    assert sql
    write_private(ROOT / 'data-fingerprints.before.txt', pg(sql))
    write_private(ROOT / 'fingerprint.sql', sql)
    secret = {k: secrets.token_hex(32) for k in ('db', 'redis', 'clickhouse', 'minio', 'salt', 'encryption', 'auth', 'admin')}
    secret.update(public_key='pk-lf-' + secrets.token_hex(16), secret_key='sk-lf-' + secrets.token_hex(32))
    write_private(ROOT / 'credentials.json', json.dumps(secret))
    write_private(ROOT / 'first-login.txt', 'URL: http://192.168.24.143:3000\nEmail: admin@weknora.local\nPassword: ' + secret['admin'] + '\n')
    # 数据库及角色单独创建，既有业务表、模板和 Redis 配置保持原样。
    assert pg("SELECT count(*) FROM pg_database WHERE datname='weknora_langfuse';").strip() == '0'
    assert pg("SELECT count(*) FROM pg_roles WHERE rolname='weknora_langfuse';").strip() == '0'
    pg("CREATE ROLE weknora_langfuse LOGIN PASSWORD '" + secret['db'] + "';\nCREATE DATABASE weknora_langfuse OWNER weknora_langfuse TEMPLATE template0;\n")
    env = {
        'DATABASE_URL': 'postgresql://weknora_langfuse:' + secret['db'] + '@weknora-images-postgres:5432/weknora_langfuse',
        'REDIS_CONNECTION_STRING': 'redis://:' + secret['redis'] + '@weknora-observe-redis:6379/0',
        'REDIS_HOST': 'weknora-observe-redis', 'REDIS_PORT': '6379', 'REDIS_AUTH': secret['redis'],
        'SALT': secret['salt'], 'ENCRYPTION_KEY': secret['encryption'],
        'NEXTAUTH_SECRET': secret['auth'], 'NEXTAUTH_URL': 'http://192.168.24.143:3000',
        'TELEMETRY_ENABLED': 'false', 'CLICKHOUSE_URL': 'http://clickhouse:8123',
        'CLICKHOUSE_MIGRATION_URL': 'clickhouse://clickhouse:9000',
        'CLICKHOUSE_USER': 'langfuse', 'CLICKHOUSE_PASSWORD': secret['clickhouse'],
        'CLICKHOUSE_CLUSTER_ENABLED': 'false', 'NODE_OPTIONS': '--max-old-space-size=768',
        'LANGFUSE_S3_EVENT_UPLOAD_BUCKET': 'langfuse', 'LANGFUSE_S3_EVENT_UPLOAD_REGION': 'auto',
        'LANGFUSE_S3_EVENT_UPLOAD_ACCESS_KEY_ID': 'langfuse',
        'LANGFUSE_S3_EVENT_UPLOAD_SECRET_ACCESS_KEY': secret['minio'],
        'LANGFUSE_S3_EVENT_UPLOAD_ENDPOINT': 'http://minio:9000',
        'LANGFUSE_S3_EVENT_UPLOAD_FORCE_PATH_STYLE': 'true',
        'LANGFUSE_S3_EVENT_UPLOAD_PREFIX': 'events/',
        'LANGFUSE_S3_MEDIA_UPLOAD_BUCKET': 'langfuse', 'LANGFUSE_S3_MEDIA_UPLOAD_REGION': 'auto',
        'LANGFUSE_S3_MEDIA_UPLOAD_ACCESS_KEY_ID': 'langfuse',
        'LANGFUSE_S3_MEDIA_UPLOAD_SECRET_ACCESS_KEY': secret['minio'],
        'LANGFUSE_S3_MEDIA_UPLOAD_ENDPOINT': 'http://minio:9000',
        'LANGFUSE_S3_MEDIA_UPLOAD_FORCE_PATH_STYLE': 'true',
        'LANGFUSE_S3_MEDIA_UPLOAD_PREFIX': 'media/',
    }
    doc = {'name': PROJECT, 'services': {}, 'networks': {
        'observe': {}, 'weknora': {'external': True, 'name': networks[0]},
    }, 'volumes': {n: {} for n in ('redis', 'clickhouse', 'clickhouse-logs', 'minio')}}

    def service(name, image, memory, cpus, **options):
        spec = {'image': image, 'container_name': PREFIX + name, 'restart': 'unless-stopped',
                'networks': ['observe'], 'mem_limit': memory, 'cpus': cpus,
                'logging': {'driver': 'json-file', 'options': {'max-size': '10m', 'max-file': '3'}}}
        spec.update(options)
        doc['services'][name] = spec

    health = lambda command: {'test': ['CMD-SHELL', command], 'interval': '10s', 'timeout': '5s', 'retries': 20, 'start_period': '30s'}
    service('redis', original['services']['redis']['image'], '128m', 0.25,
            command=['redis-server', '--requirepass', secret['redis'], '--maxmemory', '80mb', '--maxmemory-policy', 'noeviction', '--appendonly', 'yes'],
            volumes=['redis:/data'], environment={'REDISCLI_AUTH': secret['redis']},
            healthcheck=health('redis-cli ping | grep -q PONG'))
    write_private(ROOT / 'clickhouse-limits.xml', '<clickhouse><logger><level>warning</level><size>10M</size><count>3</count></logger><max_server_memory_usage>805306368</max_server_memory_usage><max_thread_pool_size>128</max_thread_pool_size><background_pool_size>16</background_pool_size><background_move_pool_size>2</background_move_pool_size><background_schedule_pool_size>4</background_schedule_pool_size><background_fetches_pool_size>2</background_fetches_pool_size><background_common_pool_size>2</background_common_pool_size></clickhouse>\n')
    # ClickHouse 以 uid 101 读取此非敏感配置。
    os.chmod(ROOT / 'clickhouse-limits.xml', 0o644)
    service('clickhouse', 'mirror.ccs.tencentyun.com/clickhouse/clickhouse-server@sha256:1ffa82edee000a42c09313bd9f1293d94c570aee74babc1b3ca9983a35fa597b', '1024m', 1.0,
            environment={'CLICKHOUSE_DB': 'default', 'CLICKHOUSE_USER': 'langfuse', 'CLICKHOUSE_PASSWORD': secret['clickhouse']},
            volumes=['clickhouse:/var/lib/clickhouse', 'clickhouse-logs:/var/log/clickhouse-server', './clickhouse-limits.xml:/etc/clickhouse-server/config.d/limits.xml:ro'],
            healthcheck=health('wget -q -O - http://localhost:8123/ping | grep -q Ok'))
    service('minio', 'mirror.ccs.tencentyun.com/pgsty/minio@sha256:b6bfe7239bfc83fb90d31612d9704d86039dd714f7904b3f1ad68f211e602372', '256m', 0.5,
            entrypoint=['sh', '-c'], command=['mkdir -p /data/langfuse && exec minio server --address :9000 /data'],
            environment={'MINIO_ROOT_USER': 'langfuse', 'MINIO_ROOT_PASSWORD': secret['minio']},
            volumes=['minio:/data'], healthcheck=health('mc ready local'))
    deps = {n: {'condition': 'service_healthy'} for n in ('redis', 'clickhouse', 'minio')}
    service('worker', 'mirror.ccs.tencentyun.com/langfuse/langfuse-worker@sha256:e61df79e7ee7b421099e876f6e9418ea8eee7e27b234acfb995ccf0fd4fcd3d0', '768m', 1.0,
            environment=dict(env, NODE_OPTIONS='--max-old-space-size=512'), depends_on=deps, networks=['observe', 'weknora'])
    webenv = dict(env, LANGFUSE_INIT_ORG_ID='weknora-observe', LANGFUSE_INIT_ORG_NAME='WeKnora',
                 LANGFUSE_INIT_PROJECT_ID='weknora-mcp-images', LANGFUSE_INIT_PROJECT_NAME='WeKnora MCP Images',
                 LANGFUSE_INIT_PROJECT_PUBLIC_KEY=secret['public_key'], LANGFUSE_INIT_PROJECT_SECRET_KEY=secret['secret_key'],
                 LANGFUSE_INIT_USER_EMAIL='admin@weknora.local', LANGFUSE_INIT_USER_NAME='WeKnora Admin',
                 LANGFUSE_INIT_USER_PASSWORD=secret['admin'], AUTH_DISABLE_SIGNUP='true', HOSTNAME='0.0.0.0',
                 NODE_OPTIONS='--max-old-space-size=1536')
    service('web', 'mirror.ccs.tencentyun.com/langfuse/langfuse@sha256:49411a0367e6aa8701df74ca97d67ad648e9b5fcc5b5f130cfdff90f5b80edcc', '2048m', 1.0, environment=webenv,
            ports=['192.168.24.143:3000:3000'], depends_on=deps, networks=['observe', 'weknora'],
            healthcheck=health('node -e "fetch(\'http://127.0.0.1:3000/api/public/health\').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"'))
    write_private(ROOT / 'compose.json', json.dumps(doc, indent=2))
    compose('config', '--quiet')
    print('PREPARED: 独立数据库、五服务配置及首登凭证已生成；WeKnora 尚未重启。')


def connect():
    assert inspect(PREFIX + 'web')['State']['Health']['Status'] == 'healthy'
    assert inspect(PREFIX + 'worker')['State']['Running']
    apppath = BASE / 'compose.json'
    assert apppath.read_bytes() == (ROOT / 'compose.app.before.json').read_bytes(), '原配置已变化，停止接入'
    secret = json.loads((ROOT / 'credentials.json').read_text())
    d = json.loads(apppath.read_text())
    env = env_dict(d['services']['app']['environment'])
    env.update(LANGFUSE_ENABLED='true', LANGFUSE_HOST='http://weknora-observe-web:3000',
               LANGFUSE_PUBLIC_KEY=secret['public_key'], LANGFUSE_SECRET_KEY=secret['secret_key'],
               LANGFUSE_SAMPLE_RATE='1.0', LANGFUSE_ENVIRONMENT='production', LANGFUSE_RELEASE='203a2a7-20261109')
    d['services']['app']['environment'] = env
    pending = ROOT / 'compose.app.connected.json'
    write_private(pending, json.dumps(d, indent=2))
    run(['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(pending), '--project-directory', str(BASE), 'config', '--quiet'])
    shutil.copyfile(pending, apppath)
    os.chmod(apppath, 0o600)
    run(['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(apppath), 'up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'])
    print('CONNECTED: 仅重建新实例 app，其他现有服务未操作。')


def verify():
    before = json.loads((ROOT / 'runtime.before.json').read_text())
    for name, old in before.items():
        now = inspect(name)
        assert now['State']['Running'], name
        assert now['Image'] == old['Image'], name + ' 镜像变化'
        if name != 'weknora-images-app':
            assert now['Id'] == old['Id'] and now['State']['StartedAt'] == old['State']['StartedAt'], name + ' 被重启'
    assert pg((ROOT / 'fingerprint.sql').read_text()) == (ROOT / 'data-fingerprints.before.txt').read_text(), '业务数据指纹变化'
    for name in SERVICES:
        s = inspect(PREFIX + name)['State']
        assert s['Running'] and not s.get('OOMKilled'), name
        if 'Health' in s:
            assert s['Health']['Status'] == 'healthy', name
    assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
    for url in ('http://127.0.0.1:18081/health', 'http://192.168.24.143:8081/', 'http://127.0.0.1:8080/health', 'http://127.0.0.1/', 'http://192.168.24.143:3000/api/public/health'):
        with urllib.request.urlopen(url, timeout=15) as r:
            print('HTTP', r.status, url)
    logs = subprocess.check_output(['docker', 'logs', '--tail', '150', 'weknora-images-app'], text=True, stderr=subprocess.STDOUT)
    assert '[Langfuse] enabled host=http://weknora-observe-web:3000' in logs
    stamp = ROOT / 'deployment-verified.txt'
    if stamp.exists():
        stamp.write_text(datetime.datetime.now().isoformat() + '\n')
    else:
        write_private(stamp, datetime.datetime.now().isoformat() + '\n')
    print('VERIFIED: 业务数据指纹、旧容器、新观测服务及 WeKnora 接入均通过；真实 trace 另行验收。')


def status():
    for name in ('web', 'worker', 'clickhouse', 'minio'):
        p = ROOT / (name + '-pull.log')
        if p.exists():
            lines = p.read_text(errors='replace').splitlines()
            print(name, '\n'.join(lines[-3:]))
    print(output(['df', '-h', '/']))


if __name__ == '__main__':
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['prepare', 'start', 'connect', 'verify', 'status'])
    action = parser.parse_args().action
    if action == 'start':
        compose('up', '-d', '--no-build', '--pull', 'never')
    else:
        globals()[action]()
