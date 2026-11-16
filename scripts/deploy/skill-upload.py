"""第0091批：发布技能上传预检与错误提示，仅更新现有8081前端。"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import time
import urllib.error
import urllib.request


root = Path('/home/work/apps/weknora-skill-upload-0091')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
image = 'weknora-mcp-images/frontend:skill-upload-0091'
source_commit = '187723e5b501987219b9b07176cf30029af1c775'
os.umask(0o077)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def fetch(path, backend=False, method='GET', headers=None):
    origin = 'http://127.0.0.1:18081' if backend else 'http://192.168.24.143:8081'
    request = urllib.request.Request(origin + path, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def environment(container):
    return dict(item.split('=', 1) for item in container['Config'].get('Env', []))


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=('BEGIN READ ONLY;\n' + query + '\nCOMMIT;').encode())


def protected_fingerprints():
    queries = [
        "SELECT 'users',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
        "(SELECT md5(jsonb_build_array(id,tenant_id,is_active,is_system_admin,"
        "can_access_all_tenants,deleted_at)::text) h FROM users) q;",
    ]
    for table in ('tenant_members', 'organization_tenant_members', 'models', 'system_settings',
                  'platform_model_defaults', 'model_catalog_configs', 'mcp_services',
                  'tenant_skill_catalog', 'tenant_skills', 'tool_shares'):
        queries.append("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                       "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t) q;" % (table, table))
    return sql('\n'.join(queries))


def nginx_hashes():
    output = run('docker', 'exec', 'weknora-images-frontend', 'sh', '-c',
                 'find /etc/nginx -type f -exec sha256sum {} +').decode()
    return {line.split(None, 1)[1].strip(): line.split()[0] for line in output.splitlines()}


def wait_frontend(expected):
    for attempt in range(45):
        try:
            assert fetch('/') == (200, expected)
            return
        except Exception:
            if attempt == 44:
                raise
            time.sleep(1)


assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录不存在或已有记录，禁止覆盖'
assert shutil.disk_usage(root).free > 384 * 1024**2, '可用空间不足384MiB，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == source_commit and manifest['test_count'] == 45
assert manifest['type_check_passed'] and manifest['production_build_passed']
assert manifest['skill_bundle'] in manifest['files'] and len(manifest['files']) > 100
payload = root / 'dist.tar.gz'
assert digest(payload.read_bytes()) == manifest['payload_sha256']
with tarfile.open(payload) as archive:
    for member in archive.getmembers():
        assert member.name == 'dist' or member.name.startswith('dist/')
        assert (root / member.name).resolve().is_relative_to(root)
        assert not member.issym() and not member.islnk()
        assert member.isfile() or member.isdir()
    # 所有成员均已限制在本批目录内，兼容服务器Python 3.11。
    archive.extractall(root)
for current, dirs, files in os.walk(root / 'dist'):
    os.chmod(current, 0o755)
    for name in files:
        os.chmod(Path(current) / name, 0o644)
for path, expected in manifest['files'].items():
    local = (root / 'dist' / path).resolve()
    assert path and not path.startswith('/') and local.is_relative_to(root / 'dist')
    assert digest(local.read_bytes()) == expected, path

before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
front, app = before['weknora-images-frontend'], before['weknora-images-app']
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:shared-tools-0087'
assert app['Config']['Image'] == 'weknora-mcp-images/app:assistant-identity-0089'
assert front['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
assert app['State']['Health']['Status'] == 'healthy'
assert fetch('/health', backend=True)[0] == 200
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['frontend']['image'] == front['Config']['Image']
assert compose['services']['app']['image'] == app['Config']['Image']
config_hash = digest((base / 'config.yaml').read_bytes())
runtime_status, runtime_config = fetch('/config.js')
assert runtime_status == 200
runtime_config_hash = digest(runtime_config)
backend_hash = run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0]
assert backend_hash == 'dd124dcdf4031283739354cb377171e0fc4693647cda00815241490f488e29ec'
protected_before = protected_fingerprints()
nginx_before = nginx_hashes()
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'protected.before.txt').write_bytes(protected_before)
(root / 'nginx.before.json').write_text(json.dumps(nginx_before, indent=2))
(root / 'containers.before.json').write_text(json.dumps({
    name: {'id': c['Id'], 'start': c['State']['StartedAt'], 'image': c['Config']['Image']}
    for name, c in before.items()
}, indent=2))
(root / 'Dockerfile').write_text('FROM ' + front['Config']['Image'] + '\n'
    'LABEL org.opencontainers.image.revision="' + source_commit + '"\n'
    'COPY dist/ /usr/share/nginx/html/\n')
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile\n')
subprocess.run(['docker', 'build', '--network', 'none', '-t', image, str(root)], check=True)
assert shutil.disk_usage(root).free > 256 * 1024**2, '构建后可用磁盘不足'
compose['services']['frontend']['image'] = image
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original, '备份后Compose已变化'
assert digest((base / 'config.yaml').read_bytes()) == config_hash
assert protected_fingerprints() == protected_before, '备份后受保护配置已变化'
for name, c in before.items():
    now = inspect(name)
    assert (now['Id'], now['State']['StartedAt']) == (c['Id'], c['State']['StartedAt']), name
print('仅更新现有frontend，保留后端和数据库', flush=True)
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True)
    wait_frontend((root / 'dist/index.html').read_bytes())
    for path, expected in manifest['files'].items():
        if path == 'embed.html':
            content = run('docker', 'exec', 'weknora-images-frontend', 'cat', '/usr/share/nginx/html/embed.html')
        else:
            status, content = fetch('/' + path)
            assert status == 200, path
        assert digest(content) == expected, path
    assert fetch('/embed.html')[0] == 404
    assert fetch('/config.js') == (200, runtime_config)
    assert nginx_hashes() == nginx_before, 'Nginx配置变化'
    assert fetch('/api/v1/skills/catalog', method='POST', headers={'Host': 'xkhub.zhuanspirit.com'})[0] == 403
    for method, path in (('GET', '/api/v1/skills/catalog'), ('POST', '/api/v1/skills/catalog'),
                         ('GET', '/api/v1/auth/me'), ('GET', '/api/v1/system/admin/platform/tenants')):
        assert fetch(path, backend=True, method=method)[0] == 401, path
    assert fetch('/health', backend=True)[0] == 200
    assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == backend_hash
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'145|f'
    assert protected_fingerprints() == protected_before, '账号授权或工具配置变化'
    assert digest((base / 'config.yaml').read_bytes()) == config_hash
    current_front = inspect('weknora-images-frontend')
    assert current_front['Config']['Image'] == image and current_front['State']['Running']
    assert current_front['RestartCount'] == 0
    assert environment(current_front) == environment(front)
    for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
        assert current_front['Config'].get(key) == front['Config'].get(key), key
    assert sorted(current_front['HostConfig'].get('Binds') or []) == sorted(front['HostConfig'].get('Binds') or [])
    for key in ('PortBindings', 'RestartPolicy'):
        assert current_front['HostConfig'].get(key) == front['HostConfig'].get(key), key
    for name, c in before.items():
        if name != 'weknora-images-frontend':
            now = inspect(name)
            assert (now['Id'], now['State']['StartedAt']) == (c['Id'], c['State']['StartedAt']), name
    result = {'commit': source_commit, 'frontend_image': image, 'http_status': 200,
              'backend_health': 'healthy', 'backend_binary_unchanged': True, 'database_schema': 145,
              'other_containers_unchanged': True, 'config_unchanged': True, 'nginx_unchanged': True,
              'runtime_config_sha256': runtime_config_hash, 'protected_fingerprints_unchanged': True,
              'sso_protection_unchanged': True, 'unauthenticated_skill_access_denied': True,
              'payload_sha256': manifest['payload_sha256'], 'verified_file_count': len(manifest['files']),
              'skill_bundle': manifest['skill_bundle'], 'verified_files': manifest['files'],
              'free_bytes': shutil.disk_usage(root).free}
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps({k: v for k, v in result.items() if k != 'verified_files'}), flush=True)
except Exception:
    logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-frontend'], capture_output=True)
    (root / 'frontend.failure.log').write_bytes(logs.stdout + logs.stderr)
    # 不覆盖发布期间发生的其他部署；仅恢复本批前端和Compose。
    assert compose_file.read_bytes() == updated, 'Compose已被其他操作更新，停止自动恢复'
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True)
    (root / 'rollback.json').write_text(json.dumps({'frontend_image': front['Config']['Image'],
        'running': inspect('weknora-images-frontend')['State']['Running'], 'database_restored': False}))
    raise
