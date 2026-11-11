"""第0061批：校验增量二进制后，仅更新既有8081前后端，不修改数据或认证配置。"""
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
assert root.parent == Path('/home/work/apps') and root.name.startswith('weknora-admin-access-0061')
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
patch = (root / 'binary.patch.zst').read_bytes()
assert hashlib.sha256(patch).hexdigest() == manifest['patch_sha256']
with tempfile.TemporaryDirectory(prefix='weknora-base-0061-',dir='/dev/shm') as tmp:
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
data = fingerprints()
(root / 'data.before.txt').write_bytes(data)
protected_users = sql("SELECT md5(string_agg(h,'' ORDER BY h)) FROM (SELECT md5(((to_jsonb(u)-'is_system_admin'-'updated_at')::text)) h FROM users u) q;")
other_roles = sql("SELECT md5(string_agg(h,'' ORDER BY h)) FROM (SELECT md5(id::text||is_system_admin::text) h FROM users WHERE email<>'765686260@qq.com') q;")
migration = sql('SELECT version,dirty FROM schema_migrations;')
assert migration.strip() == b'141|f'
image = 'weknora-mcp-images/app:admin-access-0061'
# Keep the reconstructed 278MiB binary in a task-owned RAM context. The original
# current binary and application images already exist in the verified 0058 backup.
with tempfile.TemporaryDirectory(prefix='weknora-0061-', dir='/dev/shm') as tmp:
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
frontend_image = 'weknora-mcp-images/frontend:admin-access-0061'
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
    assert fingerprints() == data
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'142|f'
    assert hashlib.sha256((base / 'config.yaml').read_bytes()).hexdigest() == config_hash
    for n, v in before.items():
        if n in ('weknora-images-app', 'weknora-images-frontend'):
            continue
        now = inspect(n)
        assert (now['Id'], now['State']['StartedAt']) == (v['Id'], v['State']['StartedAt']), n
    assert inspect('weknora-images-app')['RestartCount'] == 0
    # Root is created once; any username/email collision aborts without overwrite.
    password_hash=(root/'bootstrap-hash').read_text().strip()
    assert password_hash.startswith('$2') and len(password_hash)==60 and "'" not in password_hash
    root_id=str(__import__('uuid').uuid4())
    bootstrap_sql="""BEGIN;
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM users WHERE username='root' OR email='root@weknora.invalid') THEN RAISE EXCEPTION 'root identity collision'; END IF;
 IF (SELECT count(*) FROM users WHERE email='765686260@qq.com' AND deleted_at IS NULL AND is_active)=1 THEN NULL; ELSE RAISE EXCEPTION 'target user missing or inactive'; END IF;
END $$;
INSERT INTO tenants(name,description,business) VALUES ('root Workspace','Initial administrator workspace','');
INSERT INTO users(id,username,email,password_hash,tenant_id,is_active,is_system_admin)
VALUES ('ROOT_ID','root','root@weknora.invalid','PASSWORD_HASH',currval('tenants_id_seq'),true,true);
INSERT INTO tenant_members(user_id,tenant_id,role,status) VALUES ('ROOT_ID',currval('tenants_id_seq'),'owner','active');
UPDATE users SET is_system_admin=true,updated_at=CURRENT_TIMESTAMP WHERE email='765686260@qq.com' AND deleted_at IS NULL;
COMMIT;""".replace('ROOT_ID',root_id).replace('PASSWORD_HASH',password_hash)
    sql(bootstrap_sql)
    (root/'bootstrap-hash').unlink()
    assert sql("SELECT count(*) FROM users WHERE username='root' AND is_system_admin AND is_active AND deleted_at IS NULL;").strip()==b'1'
    assert sql("SELECT count(*) FROM users WHERE email='765686260@qq.com' AND is_system_admin AND deleted_at IS NULL;").strip()==b'1'
    assert sql("SELECT md5(string_agg(h,'' ORDER BY h)) FROM (SELECT md5(((to_jsonb(u)-'is_system_admin'-'updated_at')::text)) h FROM users u WHERE id<>'"+root_id+"') q;")==protected_users
    assert sql("SELECT md5(string_agg(h,'' ORDER BY h)) FROM (SELECT md5(id::text||is_system_admin::text) h FROM users WHERE email<>'765686260@qq.com' AND id<>'"+root_id+"') q;")==other_roles
    after=fingerprints()
    assert after.splitlines()[2:]==data.splitlines()[2:]
    assert sql("SELECT 'tenant_members',count(*),md5(string_agg(h,'' ORDER BY h)) FROM (SELECT md5(row_to_json(t)::text) h FROM tenant_members t WHERE user_id<>'"+root_id+"') q;").strip()==data.splitlines()[1]
    (root/'data.after.txt').write_bytes(after)
    result = {'backend_image': image, 'frontend_image': frontend_image, 'binary_sha256': manifest['target_sha256'], 'health': 200,
              'pre_provisioning_fingerprints_equal': True, 'only_authorized_accounts_changed': True, 'other_containers_unchanged': True,
              'auth_config_unchanged': True, 'schema_version': 142}
    (root / 'verified.json').write_text(json.dumps(result))
    print(json.dumps(result))
except Exception:
    (base / 'compose.json').write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app', 'frontend'], check=True)
    raise
