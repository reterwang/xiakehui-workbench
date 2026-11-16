"""第0094批：仅发布 Skill description 文本兼容修复，保留沙箱与其他配置。"""
import ctypes
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

os.umask(0o077)
root = Path('/home/work/apps/weknora-skill-description-0094')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
image = 'weknora-mcp-images/app:skill-description-0094'
previous = 'weknora-mcp-images/app:assistant-identity-0089'
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, timeout=kwargs.pop('timeout', 45), **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=('BEGIN READ ONLY;\n' + query + '\nCOMMIT;').encode())


def protected():
    queries = ["SELECT 'users',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
               "(SELECT md5(jsonb_build_array(id,tenant_id,is_active,is_system_admin,"
               "can_access_all_tenants,deleted_at)::text) h FROM users) q;"]
    for table in ('tenant_members', 'organization_tenant_members', 'models', 'system_settings',
                  'platform_model_defaults', 'model_catalog_configs', 'mcp_services',
                  'tenant_skill_catalog', 'tenant_skills', 'tool_shares', 'custom_agents',
                  'tenant_sandbox_configs', 'platform_infrastructures'):
        queries.append("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                       "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t) q;" % (table, table))
    return sql('\n'.join(queries))


def fetch(path, backend=False, method='GET', headers=None):
    origin = 'http://127.0.0.1:18081' if backend else 'http://192.168.24.143:8081'
    try:
        with urllib.request.urlopen(urllib.request.Request(origin + path, method=method,
                                    headers=headers or {}), timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def wait_healthy():
    for attempt in range(60):
        try:
            if fetch('/health', True)[0] == 200 and inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy':
                return
        except Exception:
            pass
        time.sleep(1)
    raise RuntimeError('后端未恢复健康')


def environment(container):
    return dict(item.split('=', 1) for item in container['Config'].get('Env', []))


def config_hashes():
    return sorted(run('docker', 'exec', 'weknora-images-app', 'sh', '-c',
                      'find /app/config -type f -exec sha256sum {} +').decode().splitlines())


assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录已有记录，停止覆盖'
assert shutil.disk_usage(root).free > 1200 * 1024**2
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['database_schema'] == 145 and len(manifest['commit']) == 40
assert manifest['test_counts'] and all(count > 0 for count in manifest['test_counts'].values())
assert 0 < manifest['target_size'] < 512 * 1024**2
patch = (root / 'binary.patch.zst').read_bytes()
assert sha(patch) == manifest['patch_sha256']
before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app, front = before['weknora-images-app'], before['weknora-images-frontend']
assert app['Config']['Image'] == previous and app['State']['Health']['Status'] == 'healthy'
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:skill-upload-0091'
app_env = environment(app)
assert app_env.get('WEKNORA_SANDBOX_DOCKER_ENABLED') == 'true'
assert any(m['Destination'] == '/var/run/docker.sock' for m in app['Mounts'])
assert not any(m['Destination'] in ('/app', '/app/WeKnora') for m in app['Mounts'])
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
assert sql("SELECT count(*) FROM tenant_sandbox_configs WHERE id='cddc242e-727a-4c96-9732-714d4abcd62a' AND deleted_at IS NULL;").strip() == b'1'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == previous
config_before = config_hashes()
config_sha = sha((base / 'config.yaml').read_bytes())
front_before = {path: fetch(path) for path in ('/', '/config.js')}
assert all(status == 200 for status, _ in front_before.values())
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'config-hashes.before.json').write_text(json.dumps(config_before))
(root / 'containers.before.json').write_text(json.dumps({name: {'id': c['Id'],
    'start': c['State']['StartedAt'], 'image': c['Config']['Image']} for name, c in before.items()}, indent=2))
with (root / 'database.before.dump').open('wb') as backup:
    subprocess.run(['docker', 'exec', 'weknora-images-postgres', 'sh', '-c',
                    'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'], stdout=backup, check=True, timeout=180)
with (root / 'database.before.dump').open('rb') as backup:
    run('docker', 'exec', '-i', 'weknora-images-postgres', 'pg_restore', '--list', stdin=backup)
assert shutil.disk_usage(root).free > 900 * 1024**2
protected_before = protected()
(root / 'protected.before.txt').write_bytes(protected_before)
with tempfile.TemporaryDirectory(prefix='weknora-skill-description-0094-', dir='/dev/shm') as tmp:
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
    (context / 'Dockerfile').write_text('FROM ' + previous + '\nCOPY --chmod=755 WeKnora /app/WeKnora\n')
    subprocess.run(['docker', 'build', '--network', 'none', '-t', image, str(context)], check=True, timeout=180)

compose['services']['app']['image'] = image
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original and inspect('weknora-images-app')['Id'] == app['Id']
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True, timeout=30)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True, timeout=90)
    wait_healthy()
    current = inspect('weknora-images-app')
    assert current['Config']['Image'] == image and current['RestartCount'] == 0
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    assert environment(current) == app_env
    for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
        assert current['Config'].get(key) == app['Config'].get(key), key
    assert sorted(current['HostConfig'].get('Binds') or []) == sorted(app['HostConfig'].get('Binds') or [])
    for key in ('PortBindings', 'RestartPolicy'):
        assert current['HostConfig'].get(key) == app['HostConfig'].get(key), key
    assert config_hashes() == config_before and sha((base / 'config.yaml').read_bytes()) == config_sha
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
    assert protected() == protected_before
    for name, previous_container in before.items():
        if name != 'weknora-images-app':
            now = inspect(name)
            assert (now['Id'], now['State']['StartedAt']) == (previous_container['Id'], previous_container['State']['StartedAt']), name
    assert all(fetch(path) == value for path, value in front_before.items())
    assert fetch('/embed.html')[0] == 404
    assert fetch('/api/v1/auth/company-sso/exchange', True, 'POST')[0] == 403
    for path in ('/api/v1/auth/me', '/api/v1/sandbox-configs', '/api/v1/skills/catalog',
                 '/api/v1/system/admin/platform/builtin-agents'):
        assert fetch(path, True)[0] == 401, path
    result = {'commit': manifest['commit'], 'backend_image': image,
        'binary_sha256': manifest['target_sha256'], 'health': 'healthy', 'restart_count': 0,
        'schema_version': 145, 'schema_dirty': False, 'frontend_unchanged': True,
        'sandbox_config_and_mount_preserved': True, 'protected_data_unchanged': True,
        'other_containers_unchanged': True, 'all_config_files_unchanged': True,
        'database_backup_bytes': (root / 'database.before.dump').stat().st_size,
        'free_bytes': shutil.disk_usage(root).free}
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-app'], capture_output=True, timeout=20)
    (root / 'app.failure.log').write_bytes(logs.stdout + logs.stderr)
    assert compose_file.read_bytes() == updated, 'Compose已变化，停止自动恢复'
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True, timeout=90)
    wait_healthy()
    (root / 'rollback.json').write_text(json.dumps({'compose_restored': True, 'database_restored': False}))
    raise
