"""第0068批：发布平台管理切换知识库，复用现有8081服务，无新增迁移。"""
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

root = Path('/home/work/apps/weknora-platform-switch-0068-r2')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
app_image = 'weknora-mcp-images/app:platform-switch-0068-r2'
front_image = 'weknora-mcp-images/frontend:platform-switch-0068-r2'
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


def fingerprints():
    # Compare identity and membership data, without printing private contents.
    tables = ('users', 'tenant_members', 'company_identities', 'feishu_identities')
    return sql('\n'.join("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                         "(SELECT md5(row_to_json(t)::text) h FROM %s t) q;" % (t, t) for t in tables))


def fetch(path, backend=False, method='GET', headers=None):
    origin = 'http://127.0.0.1:18081' if backend else 'http://192.168.24.143:8081'
    request = urllib.request.Request(origin + path, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


assert not (root / 'verified.json').exists(), '本批次已完成，禁止重复发布'
assert shutil.disk_usage(root).free > 1024**3, '可用空间不足1GiB，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == '852af27ec88697190b29ba09e6b7cd65e0cb793e'
assert manifest['target_size'] < 512 * 1024**2
payload = root / 'dist.tar.gz'
assert digest(payload.read_bytes()) == manifest['payload_sha256']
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
for path, expected in manifest['files'].items():
    local = (root / 'dist' / path).resolve()
    assert local.is_relative_to(root / 'dist') and digest(local.read_bytes()) == expected

before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app, front = before['weknora-images-app'], before['weknora-images-frontend']
for value in (app, front):
    assert value['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
assert app['Config']['Image'] == 'weknora-mcp-images/app:platform-infrastructure-0064'
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:platform-scroll-0066'
assert app['State']['Health']['Status'] == 'healthy'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == app['Config']['Image']
assert compose['services']['frontend']['image'] == front['Config']['Image']
config_hash = digest((base / 'config.yaml').read_bytes())
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'144|f'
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
data_before = fingerprints()
(root / 'data.before.txt').write_bytes(data_before)

# Restore the exact new binary from a small zstd dictionary patch. Both the
# running base and the reconstructed result must match the local manifest.
patch = (root / 'binary.patch.zst').read_bytes()
assert digest(patch) == manifest['patch_sha256']
with tempfile.TemporaryDirectory(prefix='weknora-switch-0068-', dir='/dev/shm') as tmp:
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

(root / 'Dockerfile').write_text('FROM ' + front['Config']['Image'] + '\nCOPY dist/ /usr/share/nginx/html/\n')
# Keep the database backup and private local metadata out of the build context.
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile\n')
subprocess.run(['docker', 'build', '--network', 'none', '-t', front_image, str(root)], check=True)
compose['services']['app']['image'] = app_image
compose['services']['frontend']['image'] = front_image
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original, '配置在备份后改变，停止发布'
assert inspect('weknora-images-app')['Id'] == app['Id']
assert inspect('weknora-images-frontend')['Id'] == front['Id']
try:
    compose_file.write_text(json.dumps(compose, indent=2))
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    for attempt in range(60):
        try:
            assert fetch('/health', backend=True)[0] == 200
            assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
            assert fetch('/')[1] == (root / 'dist/index.html').read_bytes()
            break
        except Exception:
            if attempt == 59:
                raise
            time.sleep(1)
    for path, expected in manifest['files'].items():
        code, content = fetch('/' + path)
        assert code == 200 and digest(content) == expected, path
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'144|f'
    assert digest((base / 'config.yaml').read_bytes()) == config_hash
    for name, value in before.items():
        current = inspect(name)
        if name in ('weknora-images-app', 'weknora-images-frontend'):
            assert current['State']['Running'] and current['RestartCount'] == 0
            assert current['Config']['Image'] == (app_image if name == 'weknora-images-app' else front_image)
        else:
            assert (current['Id'], current['State']['StartedAt']) == (value['Id'], value['State']['StartedAt']), name
    assert fetch('/api/v1/auth/company-sso/config', backend=True)[0] == 200
    assert fetch('/api/v1/auth/company-sso/exchange', backend=True, method='POST')[0] == 403
    assert fetch('/api/v1/auth/company-sso/exchange', backend=True, method='POST',
                 headers={'Origin': 'https://xkhub.zhuanspirit.com', 'X-WeKnora-SSO': '1'})[0] == 401
    for path in ('/api/v1/system/admin/platform/tenants', '/api/v1/knowledge-bases'):
        assert fetch(path, backend=True)[0] == 401
    data_after = fingerprints()
    (root / 'data.after.txt').write_bytes(data_after)
    result = {
        'commit': manifest['commit'], 'backend_image': app_image, 'frontend_image': front_image,
        'binary_sha256': manifest['target_sha256'], 'health': 200, 'backend_health': 'healthy',
        'schema_version': 144, 'schema_dirty': False, 'config_unchanged': True,
        'identity_membership_fingerprints_equal': data_before == data_after,
        'other_containers_unchanged': True, 'unauthenticated_access_denied': True,
        'verified_files': manifest['files'], 'database_backup_bytes': (root / 'database.before.dump').stat().st_size,
    }
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    for name in ('app', 'frontend'):
        logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-' + name], capture_output=True)
        (root / (name + '.failure.log')).write_bytes(logs.stdout + logs.stderr)
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    # Do not restore the live database over concurrent user writes.
    raise
