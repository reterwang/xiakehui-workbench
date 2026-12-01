"""第0178批：仅向24.143测试实例发布知识库处理任务前后端。"""
import copy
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
assert socket.gethostname() == 'tjtx168-24-143.zhuanos.com', '测试目标不匹配'
ROOT = Path('/home/work/apps/weknora-kb-processing-0178')
DEPLOY = Path('/home/work/apps/weknora-mcp-images-20261109')
PREFIX = 'weknora-images-'
EXPECTED = {
    'app': 'sha256:2237561c3fd146c8f5f3bdeffd9aa502772ce23b962b0ffa35abd2edd57a3cf0',
    'frontend': 'sha256:ea4e664ef593684d49e7d519dadd31b0e2afbc2471290832e9988129b222cfed',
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
    with Path(path).open('rb') as source:
        return hashlib.file_digest(source, 'sha256').hexdigest()


def note(name, value):
    (ROOT / name).write_text(json.dumps(value, ensure_ascii=False, indent=2))


def logged(*args):
    with (ROOT / 'operations.log').open('ab') as log:
        subprocess.run(command(*args), stdout=log, stderr=log, check=True)


def helper(code):
    return run('run', '--rm', '--network', 'none', '--read-only', '--mount',
               f'type=bind,src={DEPLOY},dst=/deployment', '--mount',
               f'type=bind,src={ROOT},dst=/release', '--entrypoint', 'python3', EXPECTED['app'], '-c', code)


def compose(path, *args):
    argv = ['compose', '-p', 'weknora-mcp-images', '--project-directory', str(DEPLOY)]
    if (ROOT / 'deployment.before.env').exists():
        argv += ['--env-file', str(ROOT / 'deployment.before.env')]
    return (*argv, '-f', str(path), *args)


def sql(query):
    return run('exec', '-i', PREFIX + 'postgres', 'sh', '-c',
               'exec psql -XqAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=('BEGIN READ ONLY;' + query + ';COMMIT;').encode()).decode().strip()


def protected():
    result = {}
    for table in ('models', 'mcp_endpoints', 'tenant_members', 'tenant_sandbox_configs',
                  'system_settings', 'storage_backends', 'custom_agents', 'tenant_skills', 'tool_shares'):
        result[table] = sql("SELECT count(*),coalesce(md5(string_agg(h,'' ORDER BY h)),'') FROM "
                            "(SELECT md5((to_jsonb(t)-'updated_at'-'last_used_at')::text) h FROM " + table + ' t) q')
    result['user_roles'] = sql("SELECT md5(string_agg(id||':'||is_active::text||':'||is_system_admin::text,'' ORDER BY id)) FROM users")
    result['schema'] = sql('SELECT version,dirty FROM schema_migrations')
    return result


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def get(path):
    try:
        with opener.open('http://192.168.24.143:8081' + path, timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def wait_healthy():
    for _ in range(90):
        if inspect(PREFIX + 'app')['State'].get('Health', {}).get('Status') == 'healthy':
            return
        time.sleep(1)
    raise RuntimeError('后端未恢复健康')


assert ROOT.is_dir() and not ROOT.is_symlink()
manifest = json.loads((ROOT / 'manifest.json').read_text())
revision = manifest['revision']
assert re.fullmatch('[0-9a-f]{40}', revision)
if '--restore' in sys.argv:
    assert (ROOT / 'compose.before.json').exists() and (ROOT / 'compose.updated.json').exists()
    for role in EXPECTED:
        expected_new = inspect(f'weknora-kb-processing/{role}:{revision[:12]}')['Id']
        assert inspect(PREFIX + role)['Image'] == expected_new, '存在后续版本，停止恢复'
    current = helper("import hashlib;print(hashlib.sha256(open('/deployment/compose.json','rb').read()).hexdigest())").decode().strip()
    assert current == sha(ROOT / 'compose.updated.json'), '配置已变化，停止恢复'
    logged(*compose(ROOT / 'compose.before.json', 'up', '-d', '--no-deps', 'app', 'frontend'))
    wait_healthy()
    helper("import shutil;shutil.copyfile('/release/compose.before.json','/deployment/compose.json')")
    note('restored.json', {'previous_images': EXPECTED, 'database_restored': False})
    print(json.dumps({'restored': True, 'database_restored': False}))
    raise SystemExit(0)
assert not (ROOT / 'verified.json').exists(), '本批已经完成，不重复发布'
for name in ('backend.tar.gz', 'frontend.tar.gz'):
    assert sha(ROOT / name) == manifest['packages'][name], name
for role, expected in EXPECTED.items():
    assert inspect(PREFIX + role)['Image'] == expected, '实例已有后续版本，停止覆盖'
assert shutil.disk_usage(ROOT).free > (400 if (ROOT/'database.before.dump').exists() else 900) * 1024**2, '备份及构建空间不足'

before = {c['Name']: {'id': c['Id'], 'image': c['Image'], 'started': c['State']['StartedAt']}
          for c in json.loads(run('inspect', *run('ps', '-aq').decode().split()))}
helper("from pathlib import Path\nimport shutil,os\nr=Path('/release');d=Path('/deployment')\n"
       "shutil.copyfile(d/'compose.json',r/'compose.before.json')\n"
       "if (d/'deployment.env').exists():shutil.copyfile(d/'deployment.env',r/'deployment.before.env')\n"
       "for p in r.iterdir():\n"
       f" if p.name in ('compose.before.json','deployment.before.env'):p.chmod(0o600);os.chown(p,{os.getuid()},{os.getgid()})\n")
original = json.loads((ROOT / 'compose.before.json').read_text())
candidate = copy.deepcopy(original)
images = {role: f'weknora-kb-processing/{role}:{revision[:12]}' for role in EXPECTED}
for role in EXPECTED:
    assert inspect(original['services'][role]['image'])['Id'] == EXPECTED[role]
    candidate['services'][role]['image'] = images[role]
note('compose.updated.json', candidate)
logged(*compose(ROOT / 'compose.updated.json', 'config', '--quiet'))
business = protected()
assert business['schema'] == '156|f', '数据库基线不符，本批不执行迁移'
note('protected.before.json', business)
note('containers.before.json', before)

if not (ROOT / 'database.before.dump').exists():
    with (ROOT / 'database.before.dump').open('xb') as output:
        subprocess.run(command('exec', PREFIX + 'postgres', 'sh', '-c',
                               'exec pg_dump -Fc -Z6 -U "$POSTGRES_USER" -d "$POSTGRES_DB"'),
                       stdout=output, check=True)
with (ROOT / 'database.before.dump').open('rb') as source:
    subprocess.run(command('exec', '-i', PREFIX + 'postgres', 'pg_restore', '--list'),
                   stdin=source, stdout=subprocess.DEVNULL, check=True)
assert shutil.disk_usage(ROOT).free > 400 * 1024**2, '备份后构建空间不足，尚未切换服务'

for role in EXPECTED:
    archive = 'backend.tar.gz' if role == 'app' else 'frontend.tar.gz'
    target = '/app/' if role == 'app' else '/usr/share/nginx/html/'
    dockerfile = ROOT / f'Dockerfile.{role}'
    base_tag = f'weknora-kb-processing/base-{role}:0178'
    run('tag', EXPECTED[role], base_tag)
    assert inspect(base_tag)['Id'] == EXPECTED[role]
    cleanup = 'RUN rm -rf /usr/share/nginx/html/*\n' if role == 'frontend' else ''
    dockerfile.write_text(f'FROM {base_tag}\nLABEL org.opencontainers.image.revision="{revision}"\n{cleanup}ADD {archive} {target}\n')
    # A dedicated context excludes credentials and backups. Hard links avoid duplicate archives.
    context = ROOT / f'context-{role}'
    context.mkdir(mode=0o700, exist_ok=True)
    shutil.copyfile(dockerfile, context / 'Dockerfile')
    if not (context / archive).exists():
        os.link(ROOT / archive, context / archive)
    with (ROOT / f'build-{role}.log').open('wb') as log:
        subprocess.run(command('build', '--network', 'none', '-t', images[role], str(context)),
                       stdout=log, stderr=subprocess.STDOUT, check=True)

switched = False
try:
    switched = True
    logged(*compose(ROOT / 'compose.updated.json', 'up', '-d', '--no-deps', 'app', 'frontend'))
    wait_healthy()
    current = {}
    for role in EXPECTED:
        container = inspect(PREFIX + role)
        assert container['Image'] == inspect(images[role])['Id']
        assert container['Config']['Labels']['org.opencontainers.image.revision'] == revision
        assert container['RestartCount'] == 0
        current[role] = container['Image']
    binary = run('exec', PREFIX + 'app', 'sha256sum', '/app/WeKnora').decode().split()[0]
    assert binary == manifest['backend_sha256']
    payload = run('exec', PREFIX + 'frontend', 'sha256sum',
                  *['/usr/share/nginx/html/' + path for path in manifest['frontend']]).decode()
    files = {line.split('  ', 1)[1].removeprefix('/usr/share/nginx/html/'): line.split('  ', 1)[0]
             for line in payload.splitlines()}
    for path, checksum in manifest['frontend'].items():
        assert files.get(path) == checksum, path
    status, body = get('/')
    assert status == 200
    entry = re.search(rb'<script[^>]+src="([^"]+\.js)"', body).group(1).decode()
    assert get(entry)[0] == 200
    assert get('/platform/knowledge-bases/2acdbe6d-3646-4940-b434-f60211f3dd59/processing-tasks')[0] == 200
    for path in ('/api/v1/knowledge-bases/2acdbe6d-3646-4940-b434-f60211f3dd59/processing-tasks',
                 '/api/v1/knowledge-bases/2acdbe6d-3646-4940-b434-f60211f3dd59/processing-syncs'):
        assert get(path)[0] == 401
    after = protected()
    assert after == business, '受保护配置或身份发生变化'
    for name, snapshot in before.items():
        if name in ('/' + PREFIX + 'app', '/' + PREFIX + 'frontend'):
            continue
        c = inspect(name)
        assert c['Id'] == snapshot['id'] and c['Image'] == snapshot['image'] and c['State']['StartedAt'] == snapshot['started']
    # Commit the new Compose reference only after health and artifact checks.
    helper("from pathlib import Path\nimport shutil,os\nr=Path('/release');d=Path('/deployment')\n"
           "shutil.copyfile(r/'compose.updated.json',d/'compose.json')\n")
    note('verified.json', {'revision': revision, 'images': current, 'backend_sha256': binary,
                          'frontend_files': len(manifest['frontend']), 'schema': after['schema'],
                          'protected_unchanged': True, 'other_containers_unchanged': True,
                          'backup_bytes': (ROOT / 'database.before.dump').stat().st_size,
                          'backup_sha256': sha(ROOT / 'database.before.dump'),
                          'authenticated_business_verification': 'pending', 'free_bytes': shutil.disk_usage(ROOT).free})
    print(json.dumps({'deployed': True, 'revision': revision, 'free_bytes': shutil.disk_usage(ROOT).free}))
except Exception:
    if switched:
        logged(*compose(ROOT / 'compose.before.json', 'up', '-d', '--no-deps', 'app', 'frontend'))
        wait_healthy()
        note('restored-after-failure.json', {'expected': EXPECTED})
    raise
