"""第0064批：发布数据与扩展平台统一配置，保留历史资源及模型管理。"""
import ctypes
import ctypes.util
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time
import tempfile
import tarfile

root = Path(sys.argv[1]).resolve()
assert root.parent == Path('/home/work/apps') and root.name.startswith('weknora-platform-infrastructure-0064')
assert not (root / 'verified.json').exists()
if shutil.disk_usage(root).free < int(0.7 * 1024**3):
    raise RuntimeError('磁盘可用空间不足0.7GiB，请先处理存储空间，再执行备份和发布')
os.umask(0o077)
base = Path('/home/work/apps/weknora-mcp-images-20261109')


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "$POSTGRES_DB"', input=query.encode())


tables = ['users', 'tenant_members', 'organizations', 'organization_tenant_members',
          'kb_shares', 'agent_shares', 'company_identities', 'feishu_identities',
          'wiki_pages', 'knowledges', 'chunks', 'chunk_images', 'production_documents', 'production_runs']


def fingerprints():
    return sql('\n'.join("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                         "(SELECT md5(row_to_json(t)::text) h FROM %s t) q;" % (t, t) for t in tables))


def explicit_bindings():
    result = {}
    def walk(value, path, bindings):
        if isinstance(value, dict):
            for key, item in value.items():
                current = path + (key,)
                if isinstance(item, str) and item and (key == 'model_id' or key.endswith('_model_id')):
                    bindings[current] = item
                walk(item, current, bindings)
        elif isinstance(value, list):
            for index, item in enumerate(value):
                walk(item, path + (str(index),), bindings)
    for table in ('knowledge_bases', 'custom_agents'):
        records = json.loads(sql("SELECT COALESCE(json_agg(to_jsonb(t)), '[]') FROM " + table + " t WHERE deleted_at IS NULL;"))
        for record in records:
            bindings = {}
            walk(record, (), bindings)
            result[(table, record['tenant_id'], record['id'])] = bindings
    return result

before = {n: inspect(n) for n in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app = before['weknora-images-app']
assert app['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
original = (base / 'compose.json').read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == app['Config']['Image']
config_hash = hashlib.sha256((base / 'config.yaml').read_bytes()).hexdigest()
(root / 'compose.before.json').write_bytes(original)
(root / 'containers.before.json').write_text(json.dumps({n: {'id': v['Id'], 'start': v['State']['StartedAt']} for n, v in before.items()}))
manifest = json.loads((root / 'manifest.json').read_text())
migration_payload = root / 'migration.tar'
assert hashlib.sha256(migration_payload.read_bytes()).hexdigest() == manifest['migration_sha256']
with tarfile.open(migration_payload) as archive:
    for member in archive.getmembers():
        assert member.name.startswith('migrations/') and (root / member.name).resolve().is_relative_to(root)
        assert not member.issym() and not member.islnk()
    archive.extractall(root, filter='data')
# Implicit archive directories inherit umask 077. The application runs as a
# non-root user and must be able to traverse/read the migration directory.
for current, dirs, files in os.walk(root / 'migrations'):
    os.chmod(current, 0o755)
    for name in files:
        os.chmod(Path(current) / name, 0o644)
patch = (root / 'binary.patch.zst').read_bytes()
assert hashlib.sha256(patch).hexdigest() == manifest['patch_sha256']
with tempfile.TemporaryDirectory(prefix='weknora-base-0064-',dir='/dev/shm') as tmp:
    old_path=Path(tmp)/'WeKnora'
    run('docker','cp','weknora-images-app:/app/WeKnora',str(old_path))
    old=old_path.read_bytes()
assert hashlib.sha256(old).hexdigest()==manifest['base_sha256']
z = ctypes.CDLL(ctypes.util.find_library('zstd'))
z.ZSTD_createDCtx.restype = ctypes.c_void_p
z.ZSTD_decompress_usingDict.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_size_t, ctypes.c_void_p, ctypes.c_size_t, ctypes.c_void_p, ctypes.c_size_t]
z.ZSTD_decompress_usingDict.restype = ctypes.c_size_t
z.ZSTD_freeDCtx.argtypes = [ctypes.c_void_p]
out = ctypes.create_string_buffer(manifest['target_size'])
ctx = z.ZSTD_createDCtx()
size = z.ZSTD_decompress_usingDict(ctx, out, len(out), patch, len(patch), old, len(old))
z.ZSTD_freeDCtx(ctx)
assert size == len(out) and hashlib.sha256(out.raw).hexdigest() == manifest['target_sha256']
new_binary = out.raw
del old, out, patch
with (root / 'database.before.dump').open('wb') as backup:
    subprocess.run(['docker', 'exec', 'weknora-images-postgres', 'sh', '-c',
                    'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'], stdout=backup, check=True)
assert (root / 'database.before.dump').stat().st_size > 0
run('docker', 'exec', '-i', 'weknora-images-postgres', 'pg_restore', '--list', input=(root / 'database.before.dump').read_bytes())
migration_sql = (root / 'migrations/versioned/000144_platform_infrastructure.up.sql').read_text()
assert sql("SELECT version,dirty FROM schema_migrations;").strip() == b'143|f'
sql('BEGIN;\n' + migration_sql + "\nSELECT id FROM platform_infrastructures;\nROLLBACK;")
assert sql("SELECT to_regclass('public.platform_infrastructures') IS NULL;").strip() == b't'
print('Database backup and transactional DDL rehearsal passed', flush=True)
bindings_before = explicit_bindings()
data = fingerprints()
(root / 'data.before.txt').write_bytes(data)
migration = sql('SELECT version,dirty FROM schema_migrations;')
assert migration.strip() == b'143|f'
image = 'weknora-mcp-images/app:platform-infrastructure-0064'
# Keep the reconstructed 278MiB binary in a task-owned RAM context. The original
# current image remains tagged for application rollback; the DB dump is kept here.
with tempfile.TemporaryDirectory(prefix='weknora-0064-', dir='/dev/shm') as tmp:
    build_root = Path(tmp)
    (build_root / 'WeKnora').write_bytes(new_binary)
    os.chmod(build_root / 'WeKnora', 0o755)
    del new_binary
    shutil.copytree(root / 'migrations', build_root / 'migrations')
    (build_root / 'Dockerfile').write_text('FROM ' + app['Config']['Image'] + '\nCOPY WeKnora /app/WeKnora\nCOPY migrations/ /app/migrations/\n')
    subprocess.run(['docker', 'build', '--progress=plain', '--network', 'none', '-t', image, str(build_root)], check=True)

front = before['weknora-images-frontend']
assert front['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
assert compose['services']['frontend']['image'] == front['Config']['Image']
front_root = root / 'frontend'
front_root.mkdir(exist_ok=True)
payload = root / 'dist.tar.gz'
assert hashlib.sha256(payload.read_bytes()).hexdigest() == manifest['frontend_sha256']
with tarfile.open(payload) as archive:
    for member in archive.getmembers():
        assert member.name.startswith('dist/') or member.name == 'dist'
        assert (front_root / member.name).resolve().is_relative_to(front_root)
        assert not member.issym() and not member.islnk()
    archive.extractall(front_root, filter='data')
for directory, dirs, files in os.walk(front_root / 'dist'):
    os.chmod(directory, 0o755)
    for f in files:
        os.chmod(Path(directory) / f, 0o644)
(front_root / 'Dockerfile').write_text('FROM ' + front['Config']['Image'] + '\nCOPY dist/ /usr/share/nginx/html/\n')
frontend_image = 'weknora-mcp-images/frontend:platform-infrastructure-0064'
subprocess.run(['docker', 'build', '--network', 'none', '-t', frontend_image, str(front_root)], check=True)
compose['services']['app']['image'] = image
compose['services']['frontend']['image'] = frontend_image
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(base / 'compose.json')]


def status(path, headers=None):
    args = ['curl', '--noproxy', '*', '-sS', '--max-time', '15', '-o', '/dev/null', '-w', '%{http_code}']
    if headers is not None:
        args += ['-X', 'POST']
        for h in headers:
            args += ['-H', h]
    return run(*args, 'http://127.0.0.1:18081' + path).decode()


try:
    (base / 'compose.json').write_text(json.dumps(compose, indent=2))
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    for attempt in range(45):
        try:
            if status('/health') == '200':
                break
        except subprocess.CalledProcessError:
            pass
        time.sleep(1)
    else:
        raise RuntimeError('后端健康检查未通过')
    assert status('/api/v1/auth/company-sso/config') == '200'
    assert status('/api/v1/auth/company-sso/exchange', []) == '403'
    assert status('/api/v1/auth/company-sso/exchange', ['Origin: https://xkhub.zhuanspirit.com', 'X-WeKnora-SSO: 1']) == '401'
    assert status('/api/v1/auth/register', []) == '400'
    assert status('/api/v1/auth/admin-invitation') == '401'
    # Verify public registration reached validation without creating an account.
    html = run('curl', '--noproxy', '*', '-fsS', '--max-time', '15', 'http://192.168.24.143:8081/')
    assert html == (front_root / 'dist/index.html').read_bytes()
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    bindings_after = explicit_bindings()
    assert all(key in bindings_after and all(bindings_after[key].get(path) == value for path, value in bindings.items()) for key, bindings in bindings_before.items()), 'Existing explicit model references changed'
    after_data = fingerprints()
    (root / 'data.after.txt').write_bytes(after_data)
    protected_equal = after_data == data
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'144|f'
    assert hashlib.sha256((base / 'config.yaml').read_bytes()).hexdigest() == config_hash
    for n, v in before.items():
        if n in ('weknora-images-app', 'weknora-images-frontend'):
            continue
        now = inspect(n)
        assert (now['Id'], now['State']['StartedAt']) == (v['Id'], v['State']['StartedAt']), n
    assert inspect('weknora-images-app')['RestartCount'] == 0
    assert sql('SELECT count(*) FROM platform_model_defaults WHERE id=1 AND prepared;').strip() == b'1'
    assert sql('SELECT count(*) FROM platform_infrastructures p JOIN tenants t ON p.tenant_id=t.id WHERE p.id=1 AND t.deleted_at IS NULL;').strip() == b'1'
    assert status('/api/v1/system/admin/platform/sessions') == '401'
    assert status('/api/v1/system/admin/platform/tenants') == '401'
    # The public HTML and main payload must be exactly those in this release.
    import re
    asset = re.search(rb'src="([^"]+\.js)"', html).group(1).decode()
    received = run('curl', '--noproxy', '*', '-fsS', '--max-time', '30', 'http://192.168.24.143:8081' + asset)
    assert received == (front_root / 'dist' / asset.lstrip('/')).read_bytes()
    result = {'commit': manifest['commit'], 'backend_image': image, 'frontend_image': frontend_image,
              'binary_sha256': manifest['target_sha256'], 'health': 200, 'html_and_main_asset_match': True,
              'protected_table_fingerprints_equal': protected_equal, 'other_containers_unchanged': True,
              'auth_config_unchanged': True, 'schema_version': 144, 'model_bindings_prepared': True, 'existing_explicit_bindings_unchanged': True,
              'unauthenticated_platform_access_denied': True}
    (root / 'verified.json').write_text(json.dumps(result))
    print(json.dumps(result), flush=True)
except Exception:
    (root / 'app.failed.log').write_bytes(subprocess.check_output(['docker', 'logs', '--tail', '180', 'weknora-images-app'], stderr=subprocess.STDOUT))
    (base / 'compose.json').write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    # Additive schema and model pins are retained; never restore a live DB over
    # concurrent user writes automatically. The backup permits manual recovery.
    raise
