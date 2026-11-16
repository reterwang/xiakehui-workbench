"""第0089批：发布内置智能体身份称谓，仅更新8081后端及四份提示词模板。"""
import ctypes
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile
import time
import urllib.error
import urllib.request


root = Path('/home/work/apps/weknora-assistant-identity-0089')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
app_image = 'weknora-mcp-images/app:assistant-identity-0089'
os.umask(0o077)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def environment(container):
    return dict(item.split('=', 1) for item in container['Config'].get('Env', []))


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"', input=query.encode())


def protected_fingerprints():
    queries = [
        "SELECT 'users',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
        "(SELECT md5(jsonb_build_array(id,tenant_id,is_active,is_system_admin,"
        "can_access_all_tenants,deleted_at)::text) h FROM users) q;",
    ]
    for table in ('tenant_members', 'organization_tenant_members', 'company_identities', 'feishu_identities',
                  'models', 'system_settings', 'platform_model_defaults', 'model_catalog_configs',
                  'mcp_services', 'tenant_skill_catalog', 'tenant_skills', 'tool_shares', 'custom_agents'):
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


def wait_healthy():
    for attempt in range(90):
        try:
            assert fetch('/health', backend=True)[0] == 200
            assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
            return
        except Exception:
            if attempt == 89:
                raise
            time.sleep(1)


def config_files():
    output = run('docker', 'exec', 'weknora-images-app', 'sh', '-c',
                 'find /app/config -type f -exec sha256sum {} +').decode()
    return {line.split(None, 1)[1].strip(): line.split()[0] for line in output.splitlines()}


assert root.is_dir() and not (root / 'compose.before.json').exists(), '已有发布记录，须先核对，禁止重复覆盖'
assert shutil.disk_usage(root).free > 1200 * 1024**2, '可用空间不足，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == 'af2286bcb36baa4ea64ae8af265da43be2071c82'
assert manifest['database_schema'] == 145
assert sum(manifest['test_counts'].values()) == 809
assert 0 < manifest['target_size'] < 512 * 1024**2
patch = (root / 'binary.patch.zst').read_bytes()
assert digest(patch) == manifest['patch_sha256']
payload = root / 'templates.tar.gz'
assert digest(payload.read_bytes()) == manifest['template_archive_sha256']
assert set(manifest['templates']) == {'agent_system_prompt.yaml', 'system_prompt.yaml', 'intent_prompts.yaml', 'fallback.yaml'}
with tarfile.open(payload) as archive:
    assert {member.name for member in archive.getmembers()} == {'templates/' + name for name in manifest['templates']}
    for member in archive.getmembers():
        assert member.isfile() and not member.issym() and not member.islnk()
        assert (root / member.name).resolve().is_relative_to(root)
    # 成员已经逐项限制为四个普通文件，兼容服务器 Python 3.11。
    archive.extractall(root)
os.chmod(root / 'templates', 0o755)
for name, expected in manifest['templates'].items():
    path = root / 'templates' / name
    assert digest(path.read_bytes()) == expected
    os.chmod(path, 0o644)

names = run('docker', 'ps', '--format', '{{.Names}}').decode().split()
before = {name: inspect(name) for name in names}
app, front = before['weknora-images-app'], before['weknora-images-frontend']
assert app['Config']['Image'] == 'weknora-mcp-images/app:shared-tools-0087'
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:shared-tools-0087'
assert app['State']['Health']['Status'] == 'healthy'
assert app['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
assert app['Config']['WorkingDir'] == '/app'
assert not any(m['Destination'] == '/app' or m['Destination'] == '/app/config' or
               m['Destination'].startswith('/app/config/prompt_templates') for m in app['Mounts']), '提示词目录被挂载覆盖'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == app['Config']['Image']
assert compose['services']['frontend']['image'] == front['Config']['Image']
config_hash = digest((base / 'config.yaml').read_bytes())
app_env = environment(app)
rbac = app_env.get('WEKNORA_TENANT_ENABLE_RBAC', '').strip().lower()
if rbac:
    assert rbac == 'true', '空间角色鉴权未启用'
else:
    assert not re.search(r'(?mi)^\s*enable_rbac:\s*(?:false|0)\s*(?:#.*)?$', (base / 'config.yaml').read_text())
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
config_before = config_files()
for name, expected in manifest['base_templates'].items():
    assert config_before['/app/config/prompt_templates/' + name] == expected, name
front_checks = {}
for path in ('/', '/config.js'):
    status, content = fetch(path)
    assert status == 200
    front_checks[path] = digest(content)

(root / 'compose.before.json').write_bytes(original)
(root / 'config.before.yaml').write_bytes((base / 'config.yaml').read_bytes())
(root / 'config-files.before.json').write_text(json.dumps(config_before, indent=2))
(root / 'containers.before.json').write_text(json.dumps({
    name: {'id': row['Id'], 'start': row['State']['StartedAt'], 'image': row['Config']['Image']}
    for name, row in before.items()
}, indent=2))
print('线上版本及提示词来源已核对，开始备份数据库', flush=True)
with (root / 'database.before.dump').open('wb') as backup:
    subprocess.run(['docker', 'exec', 'weknora-images-postgres', 'sh', '-c',
                    'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'], stdout=backup, check=True)
assert (root / 'database.before.dump').stat().st_size > 0
with (root / 'database.before.dump').open('rb') as backup:
    run('docker', 'exec', '-i', 'weknora-images-postgres', 'pg_restore', '--list', stdin=backup)
assert shutil.disk_usage(root).free > 900 * 1024**2, '备份后空间不足，停止发布'
protected_before = protected_fingerprints()
(root / 'protected.before.txt').write_bytes(protected_before)
print('数据库备份可读取，开始校验还原后端并构建镜像', flush=True)

with tempfile.TemporaryDirectory(prefix='weknora-identity-0089-', dir='/dev/shm') as tmp:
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
    shutil.copytree(root / 'templates', context / 'templates')
    (context / 'Dockerfile').write_text('FROM ' + app['Config']['Image'] + '\n'
        'COPY --chmod=755 WeKnora /app/WeKnora\n'
        'COPY --chmod=644 templates/ /app/config/prompt_templates/\n')
    subprocess.run(['docker', 'build', '--network', 'none', '-t', app_image, str(context)], check=True)

compose['services']['app']['image'] = app_image
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original, '备份后部署配置改变'
assert inspect('weknora-images-app')['Id'] == app['Id']
print('发布镜像已构建，仅重新创建后端', flush=True)
try:
    compose_file.write_text(json.dumps(compose, indent=2))
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True)
    wait_healthy()
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    expected_config = dict(config_before)
    for name, expected in manifest['templates'].items():
        expected_config['/app/config/prompt_templates/' + name] = expected
    assert config_files() == expected_config, '配置文件变化超出四份提示词'
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
    assert digest((base / 'config.yaml').read_bytes()) == config_hash
    current_app = inspect('weknora-images-app')
    assert current_app['State']['Running'] and current_app['RestartCount'] == 0
    assert current_app['Config']['Image'] == app_image
    assert environment(current_app) == app_env, '环境变量改变'
    for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
        assert current_app['Config'].get(key) == app['Config'].get(key), key
    assert sorted(current_app['HostConfig'].get('Binds') or []) == sorted(app['HostConfig'].get('Binds') or [])
    for key in ('PortBindings', 'RestartPolicy'):
        assert current_app['HostConfig'].get(key) == app['HostConfig'].get(key), key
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
    for path in ('/api/v1/auth/me', '/api/v1/knowledge-bases', '/api/v1/system/admin/platform/builtin-agents',
                 '/api/v1/organizations/00000000-0000-0000-0000-000000000000/tool-shares'):
        assert fetch(path, backend=True)[0] == 401, path
    protected_after = protected_fingerprints()
    (root / 'protected.after.txt').write_bytes(protected_after)
    assert protected_after == protected_before, '账号授权、成员关系、模型、工具或智能体配置摘要改变'
    result = {
        'commit': manifest['commit'], 'backend_image': app_image, 'frontend_image': front['Config']['Image'],
        'binary_sha256': manifest['target_sha256'], 'backend_health': 'healthy', 'health_http': 200,
        'schema_version': 145, 'schema_dirty': False, 'template_file_count': 4, 'prompt_identity_count': 14,
        'all_other_config_files_unchanged': True, 'protected_data_unchanged': True,
        'other_containers_unchanged': True, 'container_environment_and_startup_unchanged': True,
        'frontend_unchanged': True, 'sso_guards_checked': True, 'unauthenticated_access_denied': True,
        'database_backup_bytes': (root / 'database.before.dump').stat().st_size,
        'disk_free_bytes': shutil.disk_usage(root).free, 'test_counts': manifest['test_counts'],
        'real_account_model_acceptance': False,
    }
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-app'], capture_output=True)
    (root / 'app.failure.log').write_bytes(logs.stdout + logs.stderr)
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True)
    wait_healthy()
    assert inspect('weknora-images-app')['Config']['Image'] == app['Config']['Image']
    (root / 'rollback.json').write_text(json.dumps({'image_restored': True, 'backend_healthy': True, 'database_restored': False}))
    raise
