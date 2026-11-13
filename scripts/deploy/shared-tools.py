"""第0087批：发布共享空间 Skill/MCP；只更新现有 app/frontend 和迁移145。"""
import ctypes
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request


root = Path('/home/work/apps/weknora-shared-tools-0087')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
app_image = 'weknora-mcp-images/app:shared-tools-0087'
front_image = 'weknora-mcp-images/frontend:shared-tools-0087'
os.umask(0o077)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))
assert sys.argv[1:] in ([], ['--retry-after-rollback']), '不支持的发布参数'
retry = bool(sys.argv[1:])


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"', input=query.encode())


def protected_fingerprints():
    # 登录会修改偏好和时间戳；只比较账号授权字段，其他配置仅保存摘要。
    queries = [
        "SELECT 'users',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
        "(SELECT md5(jsonb_build_array(id,tenant_id,is_active,is_system_admin,"
        "can_access_all_tenants,deleted_at)::text) h FROM users) q;",
    ]
    for table in ('tenant_members', 'organization_tenant_members', 'company_identities',
                  'feishu_identities', 'models', 'system_settings', 'platform_model_defaults',
                  'model_catalog_configs', 'mcp_services', 'tenant_skill_catalog', 'tenant_skills'):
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


def environment(container):
    return dict(item.split('=', 1) for item in container['Config'].get('Env', []))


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


def wait_frontend():
    for attempt in range(90):
        try:
            status, content = fetch('/')
            assert status == 200 and content == (root / 'dist/index.html').read_bytes()
            return
        except Exception:
            if attempt == 89:
                raise
            time.sleep(1)


assert root.is_dir() and not (root / 'verified.json').exists(), '本批已完成或目录不存在'
if retry:
    rollback = json.loads((root / 'rollback.json').read_text())
    assert rollback['images_restored'] and rollback['backend_healthy'] and not rollback['database_restored']
else:
    assert not (root / 'compose.before.json').exists(), '已有发布记录，须核对状态后再决定恢复'
assert shutil.disk_usage(root).free > (512 if retry else 1200) * 1024**2, '可用空间不足，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == 'cde426010efe55a6a88a79954e1a22c80925f280'
assert 0 < manifest['target_size'] < 512 * 1024**2
assert manifest['migration_test']['postgres_up_down_up']
payload = root / 'dist.tar.gz'
assert digest(payload.read_bytes()) == manifest['payload_sha256']
assert digest((root / 'binary.patch.zst').read_bytes()) == manifest['patch_sha256']
assert set(manifest['migration_files']) == {'000145_tool_shares.up.sql', '000145_tool_shares.down.sql'}
for name, expected in manifest['migration_files'].items():
    assert digest((root / name).read_bytes()) == expected, name
with tarfile.open(payload) as archive:
    for member in archive.getmembers():
        assert member.name == 'dist' or member.name.startswith('dist/')
        assert (root / member.name).resolve().is_relative_to(root)
        assert not member.issym() and not member.islnk()
        assert member.isfile() or member.isdir()
    archive.extractall(root, filter='data')
for current, dirs, files in os.walk(root / 'dist'):
    os.chmod(current, 0o755)
    for name in files:
        os.chmod(Path(current) / name, 0o644)
assert 'index.html' in manifest['files'] and 'config.js' not in manifest['files']
for path, expected in manifest['files'].items():
    local = (root / 'dist' / path).resolve()
    assert local.is_relative_to(root / 'dist') and digest(local.read_bytes()) == expected

before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app, front = before['weknora-images-app'], before['weknora-images-frontend']
for value in (app, front):
    assert value['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
    assert value['State']['Running']
assert app['Config']['Image'] == 'weknora-mcp-images/app:admin-login-home-0084'
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:readonly-render-0082'
assert app['State']['Health']['Status'] == 'healthy'
assert app['Config']['WorkingDir'] == '/app'
assert not any('/app/migrations' == m['Destination'] or '/app/migrations'.startswith(m['Destination'].rstrip('/') + '/')
               for m in app['Mounts']), '迁移目录被挂载覆盖'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == app['Config']['Image']
assert compose['services']['frontend']['image'] == front['Config']['Image']
config_hash = digest((base / 'config.yaml').read_bytes())
rbac = environment(app).get('WEKNORA_TENANT_ENABLE_RBAC', '').strip().lower()
if rbac:
    assert rbac == 'true', '空间角色鉴权未启用'
else:
    assert not re.search(r'(?mi)^\s*enable_rbac:\s*(?:false|0)\s*(?:#.*)?$', (base / 'config.yaml').read_text())
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == (b'145|f' if retry else b'144|f')
if retry:
    assert sql('SELECT count(*) FROM tool_shares;').strip() == b'0', '回退后共享表已使用，须重新评估'
    assert (root / 'compose.before.json').read_bytes() == original
    assert digest((root / 'config.before.yaml').read_bytes()) == config_hash
else:
    assert sql("SELECT to_regclass('public.tool_shares') IS NULL;").strip() == b't'
status, runtime_config = fetch('/config.js')
assert status == 200
runtime_config_hash = digest(runtime_config)
if not retry:
    (root / 'compose.before.json').write_bytes(original)
    (root / 'config.before.yaml').write_bytes((base / 'config.yaml').read_bytes())
(root / ('containers.retry-before.json' if retry else 'containers.before.json')).write_text(json.dumps({
    name: {'id': value['Id'], 'start': value['State']['StartedAt'], 'image': value['Config']['Image']}
    for name, value in before.items()
}))
print('已核对产物与线上版本，验证原备份' if retry else '已核对产物与线上版本，开始备份数据库', flush=True)
if not retry:
    with (root / 'database.before.dump').open('wb') as backup:
        subprocess.run(['docker', 'exec', 'weknora-images-postgres', 'sh', '-c',
                        'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'], stdout=backup, check=True)
assert (root / 'database.before.dump').stat().st_size > 0
with (root / 'database.before.dump').open('rb') as backup:
    run('docker', 'exec', '-i', 'weknora-images-postgres', 'pg_restore', '--list', stdin=backup)
protected_before = protected_fingerprints()
if retry:
    assert (root / 'protected.before.txt').read_bytes() == protected_before, '回退后受保护配置改变'
else:
    (root / 'protected.before.txt').write_bytes(protected_before)
print('数据库备份可读取，开始构建发布镜像', flush=True)

# 通过线上旧二进制字典重建；严格比对旧、新及补丁的 SHA256。
patch = (root / 'binary.patch.zst').read_bytes()
with tempfile.TemporaryDirectory(prefix='weknora-shared-tools-0087-', dir='/dev/shm') as tmp:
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
    for name in manifest['migration_files']:
        shutil.copyfile(root / name, context / name)
        os.chmod(context / name, 0o644)
    (context / 'Dockerfile').write_text('FROM ' + app['Config']['Image'] + '\nCOPY --chmod=755 WeKnora /app/WeKnora\n'
        'COPY --chmod=644 000145_tool_shares.up.sql 000145_tool_shares.down.sql /app/migrations/versioned/\n')
    subprocess.run(['docker', 'build', '--network', 'none', '-t', app_image, str(context)], check=True)

(root / 'Dockerfile').write_text('FROM ' + front['Config']['Image'] + '\nCOPY dist/ /usr/share/nginx/html/\n')
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile\n')
subprocess.run(['docker', 'build', '--network', 'none', '-t', front_image, str(root)], check=True)
assert shutil.disk_usage(root).free > 256 * 1024**2, '镜像构建后可用磁盘不足'
compose['services']['app']['image'] = app_image
compose['services']['frontend']['image'] = front_image
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original, '配置在备份后改变'
assert digest((base / 'config.yaml').read_bytes()) == config_hash
assert protected_fingerprints() == protected_before, '受保护配置在发布前改变'
for name, value in before.items():
    current = inspect(name)
    assert (current['Id'], current['State']['StartedAt']) == (value['Id'], value['State']['StartedAt']), name
print('开始更新现有 app/frontend，启动时执行迁移145', flush=True)
try:
    compose_file.write_text(json.dumps(compose, indent=2))
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    wait_healthy()
    wait_frontend()
    for path, expected in manifest['files'].items():
        if path == 'embed.html':
            content = run('docker', 'exec', 'weknora-images-frontend', 'cat', '/usr/share/nginx/html/embed.html')
            code = 200
        else:
            code, content = fetch('/' + path)
        assert code == 200 and digest(content) == expected, path
    assert fetch('/embed.html')[0] == 404
    status, current_runtime = fetch('/config.js')
    assert status == 200 and digest(current_runtime) == runtime_config_hash
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    for name, expected in manifest['migration_files'].items():
        assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/migrations/versioned/' + name).decode().split()[0] == expected
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
    assert sql("SELECT to_regclass('public.tool_shares') IS NOT NULL;").strip() == b't'
    constraints = sql("SELECT contype,count(*) FROM pg_constraint WHERE conrelid='tool_shares'::regclass GROUP BY contype ORDER BY contype;").decode().strip()
    assert constraints.splitlines() == ['c|1', 'f|3', 'p|1', 'u|1'], constraints
    share_count = int(sql('SELECT count(*) FROM tool_shares;').strip())
    assert digest((base / 'config.yaml').read_bytes()) == config_hash
    for name, value in before.items():
        current = inspect(name)
        if name in ('weknora-images-app', 'weknora-images-frontend'):
            assert current['State']['Running'] and current['RestartCount'] == 0
            assert current['Config']['Image'] == (app_image if name == 'weknora-images-app' else front_image)
            assert environment(current) == environment(value), '环境变量改变：' + name
            for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
                assert current['Config'].get(key) == value['Config'].get(key), name + ':' + key
            # Compose 可能调整挂载列表顺序；路径和选项逐项一致即可。
            assert sorted(current['HostConfig'].get('Binds') or []) == sorted(value['HostConfig'].get('Binds') or []), name + ':Binds'
            for key in ('PortBindings', 'RestartPolicy'):
                assert current['HostConfig'].get(key) == value['HostConfig'].get(key), name + ':' + key
        else:
            assert (current['Id'], current['State']['StartedAt']) == (value['Id'], value['State']['StartedAt']), name
    assert fetch('/api/v1/auth/company-sso/config', backend=True)[0] == 200
    assert fetch('/api/v1/auth/company-sso/exchange', backend=True, method='POST')[0] == 403
    assert fetch('/api/v1/auth/company-sso/exchange', backend=True, method='POST',
                 headers={'Origin': 'https://xkhub.zhuanspirit.com', 'X-WeKnora-SSO': '1'})[0] == 401
    for path in ('/api/v1/knowledge-bases', '/api/v1/auth/me',
                 '/api/v1/system/admin/platform/tenants', '/api/v1/system/admin/platform/builtin-agents',
                 '/api/v1/organizations/00000000-0000-0000-0000-000000000000/tool-shares'):
        assert fetch(path, backend=True)[0] == 401, path
    for method, suffix in (('POST', ''), ('DELETE', '/00000000-0000-0000-0000-000000000000')):
        path = '/api/v1/organizations/00000000-0000-0000-0000-000000000000/tool-shares' + suffix
        assert fetch(path, backend=True, method=method)[0] == 401
    protected_after = protected_fingerprints()
    (root / 'protected.after.txt').write_bytes(protected_after)
    assert protected_after == protected_before, '账号授权、成员关系、模型或工具配置摘要改变'
    result = {
        'commit': manifest['commit'], 'backend_image': app_image, 'frontend_image': front_image,
        'binary_sha256': manifest['target_sha256'], 'health': 200, 'backend_health': 'healthy',
        'schema_version': 145, 'schema_dirty': False, 'tool_share_constraints_checked': True,
        'tool_share_count': share_count, 'config_and_runtime_config_unchanged': True,
        'protected_data_unchanged': True, 'other_containers_unchanged': True,
        'container_environment_and_startup_unchanged': True, 'sso_guards_checked': True,
        'bind_mount_paths_and_options_unchanged': True,
        'shared_tool_api_unauthenticated_status': 401, 'embed_internal_status': 404,
        'space_role_enforcement_checked': True, 'real_account_ui_acceptance': False,
        'verified_file_count': len(manifest['files']), 'test_counts': manifest['test_counts'],
        'database_backup_bytes': (root / 'database.before.dump').stat().st_size,
        'retry_after_readiness_rollback': retry,
    }
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    for name in ('app', 'frontend'):
        logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-' + name], capture_output=True)
        (root / (name + '.failure.log')).write_bytes(logs.stdout + logs.stderr)
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    wait_healthy()
    # 迁移145只新增表，旧版兼容。保留表及在线写入，不自动down或全库还原。
    (root / 'rollback.json').write_text(json.dumps({'images_restored': True, 'backend_healthy': True, 'database_restored': False}))
    raise
