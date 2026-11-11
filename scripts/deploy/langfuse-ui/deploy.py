#!/usr/bin/env python3
"""仅针对 192.168.24.143 现有观测实例的语言代理部署。"""
import argparse
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import urllib.request

ROOT = Path('/home/work/apps/weknora-langfuse-20261110')
TASK = ROOT / 'language-20261111'
CONFIG = ROOT / 'compose.json'
BACKUP = TASK / 'compose.before.json'


def inspect(name):
    return json.loads(subprocess.check_output(['docker', 'inspect', name]))[0]


def save(path, value):
    with open(path, 'x', encoding='utf8') as f:
        json.dump(value, f, indent=2)
    os.chmod(path, 0o600)


def up(*names):
    subprocess.run(['docker', 'compose', '--progress', 'plain', '-p', 'weknora-observe',
        '-f', str(CONFIG), 'up', '-d', '--no-deps', '--no-build', '--pull', 'never', *names], check=True)


def check(url):
    with urllib.request.urlopen(url, timeout=20) as r:
        assert r.status == 200
        return r.read()


def stage():
    assert socket.gethostname().split('.')[0] == 'tjtx168-24-143'
    assert not BACKUP.exists(), '已准备过，先核对当前进度'
    with socket.socket() as s:
        s.bind(('192.168.24.143', 3001))
    names = subprocess.check_output(['docker', 'ps', '--format', '{{.Names}}'], text=True).splitlines()
    runtime = {name: {k: inspect(name)[k] for k in ['Id', 'Image', 'State']} for name in names}
    save(TASK / 'runtime.before.json', runtime)
    d = json.loads(CONFIG.read_text())
    assert set(d['services']) == {'web', 'worker', 'redis', 'minio', 'clickhouse'}
    assert d['services']['web']['ports'] == ['192.168.24.143:3000:3000']
    shutil.copyfile(CONFIG, BACKUP)
    os.chmod(BACKUP, 0o600)
    d['services']['language-proxy'] = {
        'image': d['services']['worker']['image'], 'container_name': 'weknora-observe-language-proxy',
        'restart': 'unless-stopped', 'entrypoint': ['node'], 'command': ['/ui/server.cjs'],
        'working_dir': '/ui', 'environment': {'NODE_OPTIONS': '--max-old-space-size=64',
            'UPSTREAM_HOST': 'weknora-observe-web', 'PORT': '3000'},
        'volumes': [str(TASK / 'ui') + ':/ui:ro'], 'networks': ['observe'],
        'ports': ['192.168.24.143:3001:3000'], 'mem_limit': '128m', 'cpus': 0.25,
        'read_only': True, 'cap_drop': ['ALL'], 'security_opt': ['no-new-privileges:true'],
        'logging': {'driver': 'json-file', 'options': {'max-size': '10m', 'max-file': '3'}},
        'healthcheck': {'test': ['CMD', 'node', '-e', "fetch('http://127.0.0.1:3000/__langfuse_ui/health').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"],
            'interval': '10s', 'timeout': '5s', 'retries': 5},
    }
    save(TASK / 'compose.staged.json', d)
    CONFIG.write_text(json.dumps(d, indent=2))
    up('language-proxy')
    print('STAGED: 3001 临时入口启动，3000 仍为原版。')


def cutover():
    d = json.loads(CONFIG.read_text())
    assert d['services']['language-proxy']['ports'] == ['192.168.24.143:3001:3000']
    save(TASK / 'compose.before-cutover.json', d)
    d['services']['web']['ports'] = []
    d['services']['language-proxy']['ports'] = ['192.168.24.143:3000:3000']
    save(TASK / 'compose.final.json', d)
    CONFIG.write_text(json.dumps(d, indent=2))
    try:
        up('web')
        up('language-proxy')
    except Exception:
        # 失败仅恢复端口分配；已部署的语言层文件和卷均保留。
        staged = json.loads((TASK / 'compose.before-cutover.json').read_text())
        CONFIG.write_text(json.dumps(staged, indent=2))
        up('language-proxy')
        up('web')
        raise
    print('CUTOVER: 3000 已切换，WeKnora 的内部追踪地址保持原样。')


def verify():
    before = json.loads((TASK / 'runtime.before.json').read_text())
    reviewed_path = TASK / 'runtime.reviewed.json'
    reviewed = json.loads(reviewed_path.read_text()) if reviewed_path.exists() else {}
    for name, old in before.items():
        now = inspect(name)
        assert now['State']['Running'], name
        assert now['Image'] == old['Image'], name + ' 镜像变化'
        if name not in {'weknora-observe-web', 'weknora-observe-clickhouse'}:
            baseline = reviewed.get(name, old)
            assert now['Id'] == baseline['Id'] and now['State']['StartedAt'] == baseline['State']['StartedAt'], name + ' 意外重启'
            if name in reviewed:
                print('REVIEWED:', name, reviewed[name]['reason'])
    for name in ['weknora-observe-web', 'weknora-observe-language-proxy', 'weknora-observe-clickhouse']:
        i = inspect(name)
        assert i['State']['Health']['Status'] == 'healthy', name
        assert not i['State']['OOMKilled'] and i['RestartCount'] == 0, name
    host = 'http://192.168.24.143:3000'
    assert b'ui.js' in check(host + '/auth/sign-in')
    assert json.loads(check(host + '/api/public/health'))['version'] == '3.227.0'
    check('http://192.168.24.143:8081/')
    check('http://127.0.0.1:18081/health')
    check('http://127.0.0.1:8080/health')
    print('VERIFIED: 正式入口、旧容器和业务健康检查通过。')


if __name__ == '__main__':
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['stage', 'cutover', 'verify'])
    globals()[parser.parse_args().action]()
