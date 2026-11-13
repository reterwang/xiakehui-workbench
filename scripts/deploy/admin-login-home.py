"""第0084批：发布系统管理员重新登录回个人默认空间，仅更新8081后端。"""
import ctypes
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.request


root = Path('/home/work/apps/weknora-admin-login-home-0084-r2')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
app_image = 'weknora-mcp-images/app:admin-login-home-0084'
os.umask(0o077)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "$POSTGRES_DB"', input=query.encode())


def authorization_fingerprints():
    # Login intentionally clears only recent-workspace preferences. Compare
    # account grants and membership roles independently of mutable UI prefs.
    queries = [
        "SELECT 'users',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
        "(SELECT md5(jsonb_build_array(id,tenant_id,is_active,is_system_admin,"
        "can_access_all_tenants,deleted_at)::text) h FROM users) q;",
    ]
    for table in ('tenant_members', 'company_identities', 'feishu_identities'):
        queries.append("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                       "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t) q;" % (table, table))
    return sql('\n'.join(queries))


def fetch(path, backend=False, method='GET', headers=None):
    origin = 'http://127.0.0.1:18081' if backend else 'http://192.168.24.143:8081'
    request = urllib.request.Request(origin + path, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


assert not (root / 'verified.json').exists(), '本批已完成，禁止重复发布'
assert shutil.disk_usage(root).free > 1200 * 1024**2, '可用空间不足，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == '453a6908f5ac4a71e4a802ea63aa33b8c29b664d'
assert 0 < manifest['target_size'] < 512 * 1024**2
patch = (root / 'binary.patch.zst').read_bytes()
assert digest(patch) == manifest['patch_sha256']

before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app, front = before['weknora-images-app'], before['weknora-images-frontend']
assert app['Config']['Image'] == 'weknora-mcp-images/app:platform-builtins-0078'
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:readonly-render-0082'
assert app['State']['Health']['Status'] == 'healthy'
assert app['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == app['Config']['Image']
assert compose['services']['frontend']['image'] == front['Config']['Image']
config_hash = digest((base / 'config.yaml').read_bytes())
app_env = dict(item.split('=', 1) for item in app['Config'].get('Env', []) if '=' in item)
rbac = app_env.get('WEKNORA_TENANT_ENABLE_RBAC', '').strip().lower()
if rbac:
    assert rbac == 'true', '空间角色鉴权未启用，停止发布'
else:
    assert not re.search(r'(?mi)^\s*enable_rbac:\s*(?:false|0)\s*(?:#.*)?$',
                         (base / 'config.yaml').read_text()), '空间角色鉴权未启用，停止发布'
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'144|f'
front_checks = {}
for path in ('/', '/config.js'):
    status, content = fetch(path)
    assert status == 200
    front_checks[path] = digest(content)

(root / 'compose.before.json').write_bytes(original)
(root / 'containers.before.json').write_text(json.dumps({
    name: {'id': value['Id'], 'start': value['State']['StartedAt'], 'image': value['Config']['Image']}
    for name, value in before.items()
}))
with (root / 'database.before.dump').open('wb') as backup:
    subprocess.run(['docker', 'exec', 'weknora-images-postgres', 'sh', '-c',
                    'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'], stdout=backup, check=True)
assert (root / 'database.before.dump').stat().st_size > 0
run('docker', 'exec', '-i', 'weknora-images-postgres', 'pg_restore', '--list',
    input=(root / 'database.before.dump').read_bytes())
grants_before = authorization_fingerprints()
(root / 'authorization.before.txt').write_bytes(grants_before)

with tempfile.TemporaryDirectory(prefix='weknora-admin-login-home-0084-', dir='/dev/shm') as tmp:
    context = Path(tmp)
    binary = context / 'WeKnora'
    run('docker', 'cp', 'weknora-images-app:/app/WeKnora', str(binary))
    old = binary.read_bytes()
    assert digest(old) == manifest['base_sha256']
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
    assert size == len(out) and digest(out.raw) == manifest['target_sha256']
    binary.write_bytes(out.raw)
    os.chmod(binary, 0o755)
    del old, out, patch
    (context / 'Dockerfile').write_text('FROM ' + app['Config']['Image'] + '\nCOPY --chmod=755 WeKnora /app/WeKnora\n')
    subprocess.run(['docker', 'build', '--network', 'none', '-t', app_image, str(context)], check=True)

compose['services']['app']['image'] = app_image
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original, '配置在备份后改变，停止发布'
assert inspect('weknora-images-app')['Id'] == app['Id']
try:
    compose_file.write_text(json.dumps(compose, indent=2))
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True)
    for attempt in range(60):
        try:
            assert fetch('/health', backend=True)[0] == 200
            assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
            break
        except Exception:
            if attempt == 59:
                raise
            time.sleep(1)
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'144|f'
    assert digest((base / 'config.yaml').read_bytes()) == config_hash
    current_app = inspect('weknora-images-app')
    assert current_app['State']['Running'] and current_app['RestartCount'] == 0
    assert current_app['Config']['Image'] == app_image
    # Compose may reorder Env when recreating a container; compare every
    # variable name and value, without treating ordering as configuration.
    current_env = dict(item.split('=', 1) for item in current_app['Config'].get('Env', []))
    assert current_env == app_env, '环境变量名或值改变'
    for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
        assert current_app['Config'].get(key) == app['Config'].get(key), key
    for name, value in before.items():
        if name != 'weknora-images-app':
            current = inspect(name)
            assert (current['Id'], current['State']['StartedAt']) == (value['Id'], value['State']['StartedAt']), name
    for path, expected in front_checks.items():
        status, content = fetch(path)
        assert status == 200 and digest(content) == expected, path
    assert fetch('/embed.html')[0] == 404
    assert fetch('/api/v1/auth/company-sso/config', backend=True)[0] == 200
    assert fetch('/api/v1/auth/company-sso/exchange', backend=True, method='POST')[0] == 403
    assert fetch('/api/v1/auth/company-sso/exchange', backend=True, method='POST',
                 headers={'Origin': 'https://xkhub.zhuanspirit.com', 'X-WeKnora-SSO': '1'})[0] == 401
    for path in ('/api/v1/knowledge-bases', '/api/v1/auth/me',
                 '/api/v1/system/admin/platform/tenants', '/api/v1/system/admin/platform/builtin-agents'):
        assert fetch(path, backend=True)[0] == 401
    grants_after = authorization_fingerprints()
    (root / 'authorization.after.txt').write_bytes(grants_after)
    assert grants_after == grants_before, '账号权限或成员身份摘要发生变化'
    result = {
        'commit': manifest['commit'], 'backend_image': app_image, 'frontend_image': front['Config']['Image'],
        'binary_sha256': manifest['target_sha256'], 'health': 200, 'backend_health': 'healthy',
        'schema_version': 144, 'schema_dirty': False, 'config_unchanged': True,
        'account_grants_and_memberships_unchanged': True, 'other_containers_unchanged': True,
        'frontend_unchanged': True, 'unauthenticated_access_denied': True, 'sso_guards_checked': True,
        'space_role_enforcement_checked': True, 'real_login_performed': False,
        'database_backup_bytes': (root / 'database.before.dump').stat().st_size,
    }
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-app'], capture_output=True)
    (root / 'app.failure.log').write_bytes(logs.stdout + logs.stderr)
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True)
    # Preserve the live database and any user writes made during publication.
    raise
