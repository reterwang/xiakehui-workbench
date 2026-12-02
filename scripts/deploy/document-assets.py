"""24.143发布文档资源关联：核验产物、158迁移、备份与受控恢复。"""
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tarfile
import time
import urllib.error
import urllib.request

os.umask(0o077)
assert socket.gethostname() == 'tjtx168-24-143.zhuanos.com', '只允许24.143测试目标'
ROOT = Path('/home/work/apps/weknora-document-assets-0195')
DEPLOY = Path('/home/work/apps/weknora-mcp-images-20261109')
PREFIX = 'weknora-images-'
ROLES = ('app', 'frontend')
EXPECTED = {
    'app': 'sha256:58d1402bb04accdfad70b71791eb9134e61a9e0073f5a9bcb2cad82558e8feba',
    'frontend': 'sha256:555c7eaa100428826cb525c906769d940f8f2b07171dee5451016b528c3bf8d2',
    'zloop-adapter': 'sha256:33cf88aa165b2fbda56522b823aab8bf34409827043d6b952f8ddfb145de3393',
}


def run(*args, **kwargs):
    return subprocess.check_output(['docker', *args], **kwargs)


def inspect(name):
    return json.loads(run('inspect', name))[0]


def sha(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def note(name, value):
    (ROOT / name).write_text(json.dumps(value, ensure_ascii=False, indent=2))


def logged(*args):
    with (ROOT / 'operations.log').open('ab') as output:
        subprocess.run(['docker', *args], stdout=output, stderr=output, check=True)


def helper(code):
    return run('run', '--rm', '--network', 'none', '--read-only', '--user', '0', '--mount',
               f'type=bind,src={DEPLOY},dst=/deployment', '--mount',
               f'type=bind,src={ROOT},dst=/release', '--entrypoint', 'python3', EXPECTED['app'], '-c', code)


def compose(file, *args):
    command = ['compose', '-p', 'weknora-mcp-images', '--project-directory', str(DEPLOY)]
    if (ROOT / 'deployment.before.env').exists():
        command += ['--env-file', str(ROOT / 'deployment.before.env')]
    return (*command, '-f', str(file), *args)


def env(container):
    return dict(value.split('=', 1) for value in container['Config']['Env'] if '=' in value)


def sql(query):
    return run('exec', '-i', PREFIX + 'postgres', 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1',
               '-U', app_env.get('DB_USER', 'postgres'), '-d', app_env['DB_NAME'],
               input=('BEGIN READ ONLY;' + query + ';COMMIT;').encode()).decode().strip()


def protected():
    result = {}
    for table in ('models', 'mcp_endpoints', 'tenant_members', 'tenant_sandbox_configs', 'system_settings',
                  'storage_backends', 'custom_agents', 'tenant_skills', 'tenant_skill_catalog',
                  'tenant_skill_revisions', 'tool_shares', 'feishu_wiki_oauth_grants'):
        result[table] = sql("SELECT count(*),coalesce(md5(string_agg(h,'' ORDER BY h)),'') FROM "
                            "(SELECT md5((to_jsonb(t)-'updated_at'-'last_used_at'-'next_sync_at'-'last_sync_at'-'zloop_origin'-'document_result_format')::text) h FROM " + table + ' t) q')
    result['schema'] = sql('SELECT version,dirty FROM schema_migrations')
    result['data_sources'] = sql("SELECT count(*),coalesce(md5(string_agg(id||tenant_id::text||knowledge_base_id||config::text||coalesce(feishu_user_id,''),'' ORDER BY id)),'') FROM data_sources WHERE deleted_at IS NULL")
    result['user_roles'] = sql("SELECT md5(string_agg(id||':'||is_active::text||':'||is_system_admin::text,'' ORDER BY id)) FROM users")
    return result


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def get(path):
    try:
        with opener.open('http://192.168.24.143:8081' + path, timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def healthy():
    for _ in range(60):
        if inspect(PREFIX + 'app')['State'].get('Health', {}).get('Status') == 'healthy':
            try:
                status = run('exec', PREFIX + 'app', 'python3', '-c',
                             'import urllib.request;print(urllib.request.urlopen("http://zloop-adapter:8766/healthz",timeout=5).status)',
                             stderr=subprocess.DEVNULL).strip()
                if status == b'200':
                    return
            except subprocess.CalledProcessError:
                pass
        time.sleep(1)
    raise RuntimeError('测试应用或适配器未恢复健康')


assert ROOT.is_dir() and not ROOT.is_symlink()
assert (ROOT / 'migration-rehearsal.json').is_file(), '须先完成隔离迁移演练'
manifest = json.loads((ROOT / 'manifest.json').read_text())
revision = manifest['revision']
assert re.fullmatch('[0-9a-f]{40}', revision) and manifest['github_head'] == revision
images = {role: f'weknora-document-assets-0195/{role}:{revision[:12]}' for role in ROLES}
app_env = env(inspect(PREFIX + 'app'))

if '--restore' in sys.argv:
    for role in ROLES:
        assert inspect(PREFIX + role)['Image'] == inspect(images[role])['Id'], '已有后续镜像，停止恢复'
    current = helper("from pathlib import Path;import hashlib;print(hashlib.sha256(Path('/deployment/compose.json').read_bytes()).hexdigest())").decode().strip()
    assert current == sha(ROOT / 'compose.updated.json'), '已有后续配置，停止恢复'
    logged(*compose(ROOT / 'compose.before.json', 'up', '-d', '--no-deps', *ROLES))
    helper("import shutil;shutil.copyfile('/release/compose.before.json','/deployment/compose.json')")
    healthy()
    note('restored.json', {'images': EXPECTED, 'previous_revision': '0868d54'})
    print('Official previous images restored; database and personal bindings retained')
    sys.exit(0)

assert not (ROOT / 'compose.before.json').exists(), '本发布已准备过，停止覆盖备份'
assert shutil.disk_usage(ROOT).free > 4 * 1024**3
before = {role: inspect(PREFIX + role) for role in ROLES}
for role in ROLES:
    assert before[role]['Image'] == EXPECTED[role], '测试基线发生变化，停止覆盖'
for name, digest in manifest['packages'].items():
    assert sha(ROOT / name) == digest, name

assert run('exec', PREFIX + 'app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['base_backend_sha256']
if not (ROOT / 'backend.tar.gz').exists():
    logged('cp', PREFIX + 'app' + ':/app/WeKnora', str(ROOT / 'base.WeKnora'))
    assert sha(ROOT / 'base.WeKnora') == manifest['base_backend_sha256']
    with (ROOT / 'delta.log').open('ab') as output:
        subprocess.run(['zstd', '-d', '--long=31', '--patch-from=' + str(ROOT / 'base.WeKnora'),
                        str(ROOT / 'binary.patch.zst'), '-o', str(ROOT / 'WeKnora')],
                       stdout=output, stderr=output, check=True)
    assert sha(ROOT / 'WeKnora') == manifest['backend_sha256']
    with tarfile.open(ROOT / 'backend.tar.gz', 'w:gz', compresslevel=1) as archive:
        info = archive.gettarinfo(str(ROOT / 'WeKnora'), arcname='WeKnora')
        info.mode = 0o755
        with (ROOT / 'WeKnora').open('rb') as stream:
            archive.addfile(info, stream)

helper("from pathlib import Path\nimport shutil,os\nr=Path('/release');d=Path('/deployment')\n"
       "shutil.copyfile(d/'compose.json',r/'compose.before.json')\n"
       "if (d/'deployment.env').exists():shutil.copyfile(d/'deployment.env',r/'deployment.before.env')\n"
       "for p in (r/'compose.before.json',r/'deployment.before.env'):\n"
       " if p.exists():p.chmod(0o600);os.chown(p," + str(os.getuid()) + ',' + str(os.getgid()) + ")\n")
original = json.loads((ROOT / 'compose.before.json').read_text())
candidate = copy.deepcopy(original)
for role in ROLES:
    assert inspect(original['services'][role]['image'])['Id'] == EXPECTED[role]
    candidate['services'][role]['image'] = images[role]
note('compose.updated.json', candidate)
logged(*compose(ROOT / 'compose.updated.json', 'config', '--quiet'))
business = protected()
assert business['schema'] == '157|f', '测试数据库基线已变化'
expected_business = dict(business, schema='158|f')
note('protected.before.json', business)
with (ROOT / 'database.before.dump').open('xb') as output:
    subprocess.run(['docker', 'exec', PREFIX + 'postgres', 'pg_dump', '-Fc', '-Z6',
                    '-U', app_env.get('DB_USER', 'postgres'), '-d', app_env['DB_NAME']], stdout=output, check=True)
with (ROOT / 'database.before.dump').open('rb') as source:
    subprocess.run(['docker', 'exec', '-i', PREFIX + 'postgres', 'pg_restore', '--list'],
                   stdin=source, stdout=subprocess.DEVNULL, check=True)
with (ROOT / 'adapter-state.before.tar').open('xb') as output:
    subprocess.run(['docker', 'exec', PREFIX + 'zloop-adapter', 'tar', '-C', '/var/lib/zloop', '-cf', '-', '.'],
                   stdout=output, check=True)
with tarfile.open(ROOT / 'adapter-state.before.tar') as archive:
    assert archive.getmembers()

# Dependency layers are pinned to the running images; all application-owned
# files below are replaced from the exact main source, not inherited as new code.
for role in ROLES:
    context = ROOT / ('context-' + role)
    context.mkdir(mode=0o700)
    base = f'weknora-document-assets-0195/base-{role}:baseline'
    run('tag', EXPECTED[role], base)
    text = f'FROM {base}\nLABEL org.opencontainers.image.revision="{revision}"\n'
    packages = {
        'app': [('backend.tar.gz', '/app/'), ('app-resources.tar.gz', '/app/')],
        'frontend': [('frontend.tar.gz', '/usr/share/nginx/html/')],
        'zloop-adapter': [('adapter.tar.gz', '/opt/zloop-adapter/')],
    }[role]
    if role == 'app':
        text += 'USER root\nRUN rm -rf /app && mkdir /app\n'
    elif role == 'frontend':
        text += 'RUN rm -rf /usr/share/nginx/html/*\n'
    else:
        text += 'USER root\nRUN rm -rf /opt/zloop-adapter && mkdir /opt/zloop-adapter\n'
    for package, target in packages:
        os.link(ROOT / package, context / package)
        owner = '--chown=10001:10001 ' if role == 'zloop-adapter' else ''
        text += f'ADD {owner}{package} {target}\n'
    if role == 'zloop-adapter':
        text += 'USER 10001:10001\n'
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
        expected_env = env(before[role])
        assert env(actual) == expected_env, '测试配置发生非预期变化：' + role
        old_mounts = sorted(before[role]['Mounts'], key=lambda m: m['Destination'])
        new_mounts = sorted(actual['Mounts'],
                            key=lambda m: m['Destination'])
        assert new_mounts == old_mounts
        assert inspect(newids[role])['Config']['Labels']['org.opencontainers.image.revision'] == revision
    assert run('exec', PREFIX + 'app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['backend_sha256']
    for role, directory, key in (('app', '/app', 'app_resources'), ('frontend', '/usr/share/nginx/html', 'frontend')):
        checks = ''.join(digest + '  ' + name + '\n' for name, digest in manifest[key].items() if not (role == 'app' and name == 'config/config.yaml'))
        run('exec', '-i', PREFIX + role, 'sh', '-c', 'cd ' + directory + ' && sha256sum -c -', input=checks.encode())
    assert get('/adminlogin')[0] == 200 and get('/platform/agents')[0] == 200
    assert get('/config.js')[1] == runtime_config
    entry = re.search(rb'<script[^>]+src="([^"]+\.js)"', get('/adminlogin')[1]).group(1).decode()
    assert get(entry)[0] == 200
    for route in ('/api/v1/agents/tools', '/api/v1/skills/catalog'):
        assert get(route)[0] == 401
    assert protected() == expected_business, '受保护业务配置或身份发生变化'
    for name, snapshot in containers.items():
        if name in ('/' + PREFIX + role for role in ROLES):
            continue
        c = inspect(name)
        assert [c['Id'], c['Image'], c['State']['StartedAt']] == snapshot
    helper("import shutil;shutil.copyfile('/release/compose.updated.json','/deployment/compose.json')")
    note('verified.json', {'revision': revision, 'github_head': manifest['github_head'], 'images': newids,
                          'backend_sha256': manifest['backend_sha256'], 'schema': expected_business['schema'],
                          'app_resources': len(manifest['app_resources']), 'frontend_files': len(manifest['frontend']),
                          'adapter_files': len(manifest['adapter']), 'protected_unchanged': True,
                          'other_containers_unchanged': True, 'backup_bytes': (ROOT / 'database.before.dump').stat().st_size,
                          'backup_sha256': sha(ROOT / 'database.before.dump'), 'free_bytes': shutil.disk_usage(ROOT).free})
    print(json.dumps({'deployed': True, 'revision': revision, 'images': newids}))
except Exception:
    if switched:
        logged(*compose(ROOT / 'compose.before.json', 'up', '-d', '--no-deps', *ROLES))
        healthy()
        note('restored-after-failure.json', {'images': EXPECTED})
    raise
