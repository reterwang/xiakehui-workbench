"""第0120批：发布技能原位更新、历史文件和回滚。"""
import ctypes
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import time
import urllib.error
import urllib.request

os.umask(0o077)
root = Path('/home/work/apps/weknora-skill-versions-0120')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
previous_app = 'weknora-mcp-images/app:workspace-handover-0114'
previous_front = 'weknora-mcp-images/frontend:skill-card-style-0118'
app_image = 'weknora-mcp-images/app:skill-versions-0120'
front_image = 'weknora-mcp-images/frontend:skill-versions-0120'
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, timeout=kwargs.pop('timeout', 60), **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=('BEGIN READ ONLY;\n' + query + '\nCOMMIT;').encode())


def protected():
    tables = ('users', 'tenant_members', 'organization_tenant_members', 'organizations',
              'models', 'system_settings', 'platform_model_defaults', 'model_catalog_configs',
              'mcp_services', 'mcp_endpoints', 'tenant_skill_catalog', 'tenant_skills',
              'tool_shares', 'platform_tool_sources', 'tenant_sandbox_configs',
              'platform_infrastructures', 'custom_agents', 'knowledge_bases', 'knowledges')
    queries = []
    for table in tables:
        exclude = "-'updated_at'"
        if table == 'tenant_skill_catalog':
            exclude += "-'revision'"
        queries.append("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                       "(SELECT md5((to_jsonb(t)%s)::text) h FROM %s t) q;" % (table, exclude, table))
    return sql('\n'.join(queries))


def fetch(path, backend=False, method='GET', headers=None):
    origin = 'http://127.0.0.1:18081' if backend else 'http://192.168.24.143:8081'
    try:
        with urllib.request.urlopen(urllib.request.Request(origin + path, method=method,
                                    headers=headers or {}), timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def nginx_hashes():
    return sorted(run('docker', 'exec', 'weknora-images-frontend', 'sh', '-c',
                      'find /etc/nginx -type f -exec sha256sum {} +').decode().splitlines())


def wait_healthy():
    for attempt in range(60):
        try:
            assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
            assert fetch('/health', True)[0] == 200 and fetch('/')[0] == 200
            return
        except Exception:
            if attempt == 59:
                raise
            time.sleep(1)


assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录已有备份，停止覆盖'
assert shutil.disk_usage(root).free > 2 * 1024**3, '磁盘空间不足'
manifest = json.loads((root / 'manifest.json').read_text())
assert len(manifest['commit']) == 40 and manifest['database_schema'] == 151 and manifest['commit'] == '0cb13b788b01fb602df72a7e595d60d38655f3dc'
assert all(manifest[key] for key in ('tests_passed', 'production_build_passed', 'type_check_passed', 'baseline_failures_matched'))
assert manifest['mcp_base_url'] == 'http://192.168.24.143:8081'
assert set(manifest['migration_files']) == {'000151_skill_revisions.up.sql', '000151_skill_revisions.down.sql'}
for name, expected in manifest['migration_files'].items():
    assert sha((root / name).read_bytes()) == expected, name
assert sha((root / 'dist.tar.gz').read_bytes()) == manifest['payload_sha256']
with tarfile.open(root / 'dist.tar.gz') as archive:
    for member in archive.getmembers():
        assert member.name == 'dist' or member.name.startswith('dist/')
        assert (root / member.name).resolve().is_relative_to(root)
        assert member.isfile() or member.isdir()
    archive.extractall(root)
for directory, _, files in os.walk(root / 'dist'):
    os.chmod(directory, 0o755)
    for name in files:
        os.chmod(Path(directory) / name, 0o644)
for path, expected in manifest['files'].items():
    local = (root / 'dist' / path).resolve()
    assert local.is_relative_to(root / 'dist') and sha(local.read_bytes()) == expected, path
assert 'config.js' not in manifest['files']
before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app, front = before['weknora-images-app'], before['weknora-images-frontend']
assert app['Config']['Image'] == previous_app and front['Config']['Image'] == previous_front
assert app['State']['Health']['Status'] == 'healthy'
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'150|f'
assert not any(m['Destination'] in ('/app', '/app/WeKnora', '/app/migrations', '/app/migrations/versioned') for m in app['Mounts'])
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == previous_app
assert compose['services']['frontend']['image'] == previous_front
config_sha = sha((base / 'config.yaml').read_bytes())
runtime_before = fetch('/config.js')
nginx_before = nginx_hashes()
fingerprints = protected()
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'protected.before.txt').write_bytes(fingerprints)
(root / 'containers.before.json').write_text(json.dumps({name: {'id': c['Id'],
    'start': c['State']['StartedAt'], 'image': c['Config']['Image']} for name, c in before.items()}, indent=2))
with (root / 'database.before.dump').open('wb') as backup:
    subprocess.run(['docker', 'exec', 'weknora-images-postgres', 'sh', '-c',
                    'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'], stdout=backup, check=True, timeout=180)
assert (root / 'database.before.dump').stat().st_size > 0
subprocess.run(['docker', 'exec', '-i', 'weknora-images-postgres', 'pg_restore', '--list'],
               stdin=(root / 'database.before.dump').open('rb'), stdout=subprocess.DEVNULL, check=True, timeout=60)
print('BACKUP_COMPLETED', flush=True)
patch = (root / 'binary.patch.zst').read_bytes()
assert sha(patch) == manifest['patch_sha256']
with tempfile.TemporaryDirectory(prefix='weknora-skill-versions-0120-') as tmp:
    context = Path(tmp)
    binary = context / 'WeKnora'
    run('docker', 'cp', 'weknora-images-app:/app/WeKnora', str(binary))
    old = binary.read_bytes()
    assert sha(old) == manifest['base_sha256']
    z = ctypes.CDLL(ctypes.util.find_library('zstd'))
    z.ZSTD_createDCtx.restype = ctypes.c_void_p
    z.ZSTD_decompress_usingDict.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_size_t,
                                          ctypes.c_void_p, ctypes.c_size_t, ctypes.c_void_p, ctypes.c_size_t]
    z.ZSTD_decompress_usingDict.restype = ctypes.c_size_t
    z.ZSTD_freeDCtx.argtypes = [ctypes.c_void_p]
    out = ctypes.create_string_buffer(manifest['target_size'])
    ctx = z.ZSTD_createDCtx()
    try:
        size = z.ZSTD_decompress_usingDict(ctx, out, len(out), patch, len(patch), old, len(old))
    finally:
        z.ZSTD_freeDCtx(ctx)
    assert size == len(out) and sha(out.raw) == manifest['target_sha256']
    binary.write_bytes(out.raw)
    os.chmod(binary, 0o755)
    del old, out, patch
    for name in manifest['migration_files']:
        shutil.copyfile(root / name, context / name)
    (context / 'Dockerfile').write_text('FROM ' + previous_app + '\nLABEL org.opencontainers.image.revision="' + manifest['commit'] +
        '"\nCOPY --chmod=755 WeKnora /app/WeKnora\nCOPY --chmod=644 000151_skill_revisions.*.sql /app/migrations/versioned/\n')
    subprocess.run(['docker', 'build', '--network', 'none', '-t', app_image, str(context)], check=True, timeout=180)
(root / 'Dockerfile.frontend').write_text('FROM ' + previous_front + '\nLABEL org.opencontainers.image.revision="' + manifest['commit'] +
    '"\nCOPY dist/ /usr/share/nginx/html/\n')
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile.frontend\n')
subprocess.run(['docker', 'build', '--network', 'none', '-f', str(root / 'Dockerfile.frontend'),
                '-t', front_image, str(root)], check=True, timeout=180)
compose['services']['app']['image'] = app_image
compose['services']['frontend']['image'] = front_image
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert protected() == fingerprints and compose_file.read_bytes() == original
for name, container in before.items():
    assert inspect(name)['Id'] == container['Id'], name
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True, timeout=30)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True, timeout=120)
    wait_healthy()
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'151|f'
    assert sql("SELECT (SELECT count(*) FROM tenant_skill_revisions WHERE revision=1) = (SELECT count(*) FROM tenant_skill_catalog WHERE deleted_at IS NULL);").strip() == b't'
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    for name, previous, image in (('weknora-images-app', app, app_image), ('weknora-images-frontend', front, front_image)):
        now = inspect(name)
        assert now['Config']['Image'] == image and now['RestartCount'] == 0
        environment = lambda c: dict(item.split('=', 1) for item in c['Config']['Env'])
        assert environment(now) == environment(previous)
        for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
            assert now['Config'].get(key) == previous['Config'].get(key), key
        for key in ('PortBindings', 'RestartPolicy'):
            assert now['HostConfig'].get(key) == previous['HostConfig'].get(key), key
        assert sorted(now['HostConfig'].get('Binds') or []) == sorted(previous['HostConfig'].get('Binds') or [])
    for name, previous in before.items():
        if name not in ('weknora-images-app', 'weknora-images-frontend'):
            now = inspect(name)
            assert (now['Id'], now['State']['StartedAt']) == (previous['Id'], previous['State']['StartedAt']), name
    assert protected() == fingerprints and sha((base / 'config.yaml').read_bytes()) == config_sha
    assert fetch('/config.js') == runtime_before and nginx_hashes() == nginx_before
    assert fetch('/') == (200, (root / 'dist/index.html').read_bytes())
    deployed = run('docker', 'exec', 'weknora-images-frontend', 'sh', '-c',
                   'cd /usr/share/nginx/html && find . -type f -exec sha256sum {} +').decode()
    checksums = {line.split()[1].removeprefix('./'): line.split()[0] for line in deployed.splitlines()}
    assert all(checksums.get(path) == expected for path, expected in manifest['files'].items())
    for path in ('/api/v1/auth/me', '/api/v1/mcp-services', '/api/v1/skills/catalog', '/api/v1/sandbox-configs',
                 '/api/v1/skills/catalog/probe/versions'):
        assert fetch(path, True)[0] == 401, path
    for method in ('GET', 'POST', 'DELETE'):
        assert fetch('/mcp/skill-version-probe-0120', method=method)[0] == 401
        assert fetch('/mcp/skill-version-probe-0120', method=method, headers={'Authorization': 'Bearer invalid_probe'})[0] == 401
    result = {'commit': manifest['commit'], 'backend_image': app_image, 'frontend_image': front_image,
              'schema': 151, 'protected_config_unchanged': True, 'other_containers_unchanged': True,
              'frontend_file_count': len(manifest['files']), 'auth_rejections_passed': True,
              'network_unrestricted_preserved': True, 'free_bytes': shutil.disk_usage(root).free}
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    assert compose_file.read_bytes() == updated, 'Compose已被其他操作更新，停止自动恢复'
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True, timeout=120)
    wait_healthy()
    (root / 'rollback.json').write_text(json.dumps({'app_image': previous_app, 'frontend_image': previous_front,
        'database_restored': False, 'note': '保留兼容的技能版本表及线上业务写入'}))
    raise
