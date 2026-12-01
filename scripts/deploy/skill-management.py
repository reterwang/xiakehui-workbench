"""仅向24.143测试实例发布Skill管理，保留配置、个人绑定和业务数据。"""
import grp
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import socket
import subprocess
import sys
import tarfile
import time
import urllib.error
import urllib.request

os.umask(0o077)
assert socket.gethostname() == 'tjtx168-24-143.zhuanos.com', '只允许24.143测试服务器'
ROOT = Path('/home/work/apps/weknora-skill-management-0190')
DEPLOY = Path('/home/work/apps/weknora-mcp-images-20261109')
PREFIX = 'weknora-images-'
ROLES = ('app', 'frontend', 'zloop-adapter')
EXPECTED = {
    'app': 'sha256:8c38fbceaf9993bf3838a018986abd39a2b3d3c812274ce2c07a6a86f196caf8',
    'frontend': 'sha256:83f1d02cfbcbd5579d88d0bf756b7a5a1e395f522780e00e3ec147c802744854',
    'zloop-adapter': 'sha256:3d75366b523bdd04a6119547371ba04a25b17a6fc63862bef8b2e2bebc8cce17',
}


def command(*args):
    argv = ['docker', *args]
    if grp.getgrnam('docker').gr_gid not in os.getgroups():
        argv = ['sg', 'docker', '-c', shlex.join(argv)]
    return argv


def run(*args, **kwargs):
    return subprocess.check_output(command(*args), **kwargs)


def inspect(name):
    return json.loads(run('inspect', name))[0]


def sha(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def note(name, data):
    (ROOT / name).write_text(json.dumps(data, ensure_ascii=False, indent=2))


def logged(*args):
    with (ROOT / 'operations.log').open('ab') as stream:
        subprocess.run(command(*args), stdout=stream, stderr=stream, check=True)


def helper(code):
    return run('run', '--rm', '--network', 'none', '--read-only', '--mount',
               f'type=bind,src={DEPLOY},dst=/deployment', '--mount',
               f'type=bind,src={ROOT},dst=/release', '--entrypoint', 'python3', EXPECTED['app'], '-c', code)


def compose(file, *args):
    result = ['compose', '-p', 'weknora-mcp-images', '--project-directory', str(DEPLOY)]
    if (ROOT / 'deployment.before.env').exists():
        result += ['--env-file', str(ROOT / 'deployment.before.env')]
    return (*result, '-f', str(file), *args)


def sql(query):
    return run('exec', '-i', PREFIX + 'postgres', 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1',
               '-U', app_env.get('DB_USER', 'postgres'), '-d', app_env['DB_NAME'],
               input=('BEGIN READ ONLY;' + query + ';COMMIT;').encode()).decode().strip()


def protected():
    data = {}
    for table in ('models', 'mcp_endpoints', 'tenant_members', 'tenant_sandbox_configs', 'system_settings',
                  'storage_backends', 'custom_agents', 'tenant_skills', 'tenant_skill_catalog',
                  'tenant_skill_revisions', 'tool_shares'):
        data[table] = sql("SELECT count(*),coalesce(md5(string_agg(h,'' ORDER BY h)),'') FROM "
                          "(SELECT md5((to_jsonb(t)-'updated_at'-'last_used_at')::text) h FROM " + table + ' t) q')
    data['schema'] = sql('SELECT version,dirty FROM schema_migrations')
    data['user_roles'] = sql("SELECT md5(string_agg(id||':'||is_active::text||':'||is_system_admin::text,'' ORDER BY id)) FROM users")
    data['feishu_bindings'] = sql("SELECT coalesce(md5(string_agg(tenant_id::text||user_id||client_id||client_fingerprint||open_id,'' ORDER BY tenant_id,user_id,client_id)),'') FROM feishu_wiki_oauth_grants")
    data['feishu_sources'] = sql("SELECT coalesce(md5(string_agg(id||tenant_id::text||knowledge_base_id||config::text||coalesce(feishu_user_id,''),'' ORDER BY id)),'') FROM data_sources WHERE type='feishu' AND deleted_at IS NULL")
    return data


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def get(path):
    try:
        with opener.open('http://192.168.24.143:8081' + path, timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def healthy():
    for _ in range(90):
        app = inspect(PREFIX + 'app')
        if app['State'].get('Health', {}).get('Status') == 'healthy':
            code = ('import urllib.request; '
                    'print(urllib.request.urlopen("http://zloop-adapter:8766/healthz",timeout=5).status)')
            try:
                if run('exec', PREFIX + 'app', 'python3', '-c', code, stderr=subprocess.DEVNULL).strip() == b'200':
                    return
            except subprocess.CalledProcessError:
                pass
        time.sleep(1)
    raise RuntimeError('应用或适配器未恢复健康')


assert ROOT.is_dir() and not ROOT.is_symlink()
manifest = json.loads((ROOT / 'manifest.json').read_text())
revision = manifest['revision']
assert re.fullmatch('[0-9a-f]{40}', revision)
images = {role: f'weknora-skill-management/{role}:{revision[:12]}' for role in ROLES}
app_env = dict(value.split('=', 1) for value in inspect(PREFIX + 'app')['Config']['Env'] if '=' in value)

if '--restore' in sys.argv:
    for role in ROLES:
        assert inspect(PREFIX + role)['Image'] == inspect(images[role])['Id'], '已有后续版本，停止恢复'
    current = helper("from pathlib import Path;import hashlib;print(hashlib.sha256(Path('/deployment/compose.json').read_bytes()).hexdigest())").decode().strip()
    assert current == sha(ROOT / 'compose.updated.json'), '部署配置已有变化，停止恢复'
    logged(*compose(ROOT / 'compose.before.json', 'up', '-d', '--no-deps', *ROLES))
    helper("import shutil;shutil.copyfile('/release/compose.before.json','/deployment/compose.json')")
    healthy()
    print(json.dumps({'restored': True, 'images': EXPECTED}))
    sys.exit(0)

assert not (ROOT / 'compose.before.json').exists(), '发布目录已有备份，停止覆盖'
assert shutil.disk_usage(ROOT).free > 1500 * 1024**2, '磁盘空间不足'
before = {role: inspect(PREFIX + role) for role in ROLES}
for role in ROLES:
    assert before[role]['Image'] == EXPECTED[role], '测试基线已变化，停止覆盖'
for name, digest in manifest['packages'].items():
    assert sha(ROOT / name) == digest, name

helper("from pathlib import Path\nimport os,shutil\nr=Path('/release');d=Path('/deployment')\n"
       "shutil.copyfile(d/'compose.json',r/'compose.before.json')\n"
       "if (d/'deployment.env').exists():shutil.copyfile(d/'deployment.env',r/'deployment.before.env')\n"
       "for p in (r/'compose.before.json',r/'deployment.before.env'):\n"
       " if p.exists():p.chmod(0o600);os.chown(p," + str(os.getuid()) + ',' + str(os.getgid()) + ")\n")
candidate = json.loads((ROOT / 'compose.before.json').read_text())
for role in ROLES:
    assert inspect(candidate['services'][role]['image'])['Id'] == EXPECTED[role]
    candidate['services'][role]['image'] = images[role]
note('compose.updated.json', candidate)
logged(*compose(ROOT / 'compose.updated.json', 'config', '--quiet'))
business = protected()
assert business['schema'] == '156|f', '本批不执行应用数据库迁移'
note('protected.before.json', business)
with (ROOT / 'database.before.dump').open('xb') as output:
    subprocess.run(command('exec', PREFIX + 'postgres', 'pg_dump', '-Fc', '-Z6',
                           '-U', app_env.get('DB_USER', 'postgres'), '-d', app_env['DB_NAME']), stdout=output, check=True)
with (ROOT / 'database.before.dump').open('rb') as source:
    subprocess.run(command('exec', '-i', PREFIX + 'postgres', 'pg_restore', '--list'),
                   stdin=source, stdout=subprocess.DEVNULL, check=True)
with (ROOT / 'adapter-state.before.tar').open('xb') as output:
    subprocess.run(command('exec', PREFIX + 'zloop-adapter', 'tar', '-C', '/var/lib/zloop', '-cf', '-', '.'),
                   stdout=output, check=True)
with tarfile.open(ROOT / 'adapter-state.before.tar') as archive:
    assert archive.getmembers()

for role in ROLES:
    package, target = {
        'app': ('backend.tar.gz', '/app/'), 'frontend': ('frontend.tar.gz', '/usr/share/nginx/html/'),
        'zloop-adapter': ('adapter.tar.gz', '/opt/zloop-adapter/'),
    }[role]
    context = ROOT / ('context-' + role)
    context.mkdir(mode=0o700)
    os.link(ROOT / package, context / package)
    base = f'weknora-skill-management/base-{role}:0190'
    run('tag', EXPECTED[role], base)
    cleanup = 'RUN rm -rf /usr/share/nginx/html/*\n' if role == 'frontend' else ''
    text = f'FROM {base}\nLABEL org.opencontainers.image.revision="{revision}"\n'
    if role == 'zloop-adapter':
        text += f'USER root\nADD --chown=10001:10001 {package} {target}\nUSER 10001:10001\n'
    else:
        text += cleanup + f'ADD {package} {target}\n'
    (context / 'Dockerfile').write_text(text)
    logged('build', '--network', 'none', '-t', images[role], str(context))
newids = {role: inspect(images[role])['Id'] for role in ROLES}
note('images.json', {'revision': revision, 'before': EXPECTED, 'after': newids})
containers = {c['Name']: [c['Id'], c['Image'], c['State']['StartedAt']]
              for c in json.loads(run('inspect', *run('ps', '-q').decode().split()))}
runtime_config = get('/config.js')[1]
switched = False
try:
    switched = True
    logged(*compose(ROOT / 'compose.updated.json', 'up', '-d', '--no-deps', *ROLES))
    healthy()
    for role in ROLES:
        actual = inspect(PREFIX + role)
        assert actual['Image'] == newids[role] and actual['RestartCount'] == 0
        # Compose may reorder the environment array without changing its values.
        old_env = dict(value.split('=', 1) for value in before[role]['Config']['Env'] if '=' in value)
        new_env = dict(value.split('=', 1) for value in actual['Config']['Env'] if '=' in value)
        assert new_env == old_env, '容器环境变量键值发生变化：' + role
        old_mounts = sorted(before[role]['Mounts'], key=lambda item: item['Destination'])
        new_mounts = sorted(actual['Mounts'], key=lambda item: item['Destination'])
        assert new_mounts == old_mounts, '容器挂载配置发生变化：' + role
        assert inspect(newids[role])['Config']['Labels']['org.opencontainers.image.revision'] == revision
    assert run('exec', PREFIX + 'app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['backend_sha256']
    for role, directory, key in (('frontend', '/usr/share/nginx/html', 'frontend'),
                                 ('zloop-adapter', '/opt/zloop-adapter', 'adapter')):
        checks = ''.join(digest + '  ' + name + '\n' for name, digest in manifest[key].items())
        run('exec', '-i', PREFIX + role, 'sh', '-c', 'cd ' + directory + ' && sha256sum -c -', input=checks.encode())
    assert get('/')[0] == 200 and get('/platform/agents')[0] == 200
    assert get('/config.js')[1] == runtime_config
    entry = re.search(rb'<script[^>]+src="([^"]+\.js)"', get('/')[1]).group(1).decode()
    assert get(entry)[0] == 200
    for route in ('/api/v1/agents/tools', '/api/v1/skills/catalog'):
        assert get(route)[0] == 401
    after = protected()
    assert after == business, '受保护业务配置或身份发生变化'
    for name, snapshot in containers.items():
        if name in ('/' + PREFIX + role for role in ROLES):
            continue
        c = inspect(name)
        assert [c['Id'], c['Image'], c['State']['StartedAt']] == snapshot
    helper("import shutil;shutil.copyfile('/release/compose.updated.json','/deployment/compose.json')")
    note('verified.json', {'revision': revision, 'images': newids, 'protected_unchanged': True,
                          'other_containers_unchanged': True, 'schema': after['schema'],
                          'frontend_files': len(manifest['frontend']), 'adapter_files': len(manifest['adapter']),
                          'backup_bytes': (ROOT / 'database.before.dump').stat().st_size,
                          'backup_sha256': sha(ROOT / 'database.before.dump'),
                          'free_bytes': shutil.disk_usage(ROOT).free,
                          'real_model_conversation': 'pending'})
    print(json.dumps({'deployed': True, 'revision': revision, 'images': newids}))
except Exception:
    if switched:
        logged(*compose(ROOT / 'compose.before.json', 'up', '-d', '--no-deps', *ROLES))
        healthy()
    raise
