"""第0126批：仅发布用户卡片姓名展示前端，保留后端、数据与运行配置。"""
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

os.umask(0o077)
root = Path('/home/work/apps/weknora-user-card-name-0126-r3')
base = root.parent / 'weknora-mcp-images-20261109'
compose_file = base / 'compose.json'
image = 'weknora-mcp-images/frontend:user-card-name-0126'
previous = 'weknora-mcp-images/frontend:wiki-images-0124'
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
              'mcp_services', 'mcp_endpoints', 'tenant_skill_catalog', 'tenant_skill_revisions',
              'tenant_skills', 'tool_shares', 'platform_tool_sources', 'tenant_sandbox_configs',
              'platform_infrastructures', 'custom_agents', 'knowledge_bases', 'knowledges',
              'workspace_root_copies', 'resources', 'resource_bindings')
    return sql('\n'.join("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                         "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t) q;"
                         % (table, table) for table in tables))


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


def verify_files(manifest):
    deployed = run('docker', 'exec', 'weknora-images-frontend', 'sh', '-c',
                   'cd /usr/share/nginx/html && find . -type f -exec sha256sum {} +').decode()
    hashes = {line.split()[1].removeprefix('./'): line.split()[0] for line in deployed.splitlines()}
    assert all(hashes.get(path) == expected for path, expected in manifest['files'].items())
    assert fetch('/') == (200, (root / 'dist/index.html').read_bytes())


assert run('id', '-un').strip() == b'work'
assert b'192.168.24.143' in run('hostname', '-I').split()
assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录已使用'
assert shutil.disk_usage(root).free > 256 * 1024**2
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == '98522e8160c63e396a5c64442d7f4c5635438fa7'
assert manifest['type_check_passed'] and manifest['production_build_passed']
assert manifest['test_count'] == 25 and manifest['browser_case_count'] == 8
assert manifest['database_schema'] == 151 and len(manifest['files']) > 100
assert 'config.js' not in manifest['files']
payload = root / 'dist.tar.gz'
assert sha(payload.read_bytes()) == manifest['payload_sha256']
with tarfile.open(payload) as archive:
    for member in archive.getmembers():
        assert member.name == 'dist' or member.name.startswith('dist/')
        assert (root / member.name).resolve().is_relative_to(root)
        assert member.isfile() or member.isdir()
    archive.extractall(root)
for current, dirs, files in os.walk(root / 'dist'):
    os.chmod(current, 0o755)
    for name in files:
        os.chmod(Path(current) / name, 0o644)
for path, expected in manifest['files'].items():
    local = (root / 'dist' / path).resolve()
    assert local.is_relative_to(root / 'dist') and sha(local.read_bytes()) == expected
assert manifest['mcp_base_url'] == 'http://192.168.24.143:8081'
assert manifest['mcp_base_url'] in (root / 'dist' / manifest['mcp_bundle']).read_text()
before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
front, app = before['weknora-images-frontend'], before['weknora-images-app']
assert front['Config']['Image'] == previous
assert app['Config']['Image'] == 'weknora-mcp-images/app:wiki-images-0124'
assert app['State']['Health']['Status'] == 'healthy' and fetch('/health', True)[0] == 200
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'151|f'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['frontend']['image'] == previous
backend_hash = run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0]
assert backend_hash == '02dd7154de465676a9e3737403d44882e5d657db6d0299410fd5c2b078658ddd'
fingerprints, config_hash = protected(), sha((base / 'config.yaml').read_bytes())
runtime, nginx_before = fetch('/config.js'), nginx_hashes()
assert runtime[0] == 200
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'protected.before.txt').write_bytes(fingerprints)
(root / 'runtime.before.js').write_bytes(runtime[1])
(root / 'nginx.before.json').write_text(json.dumps(nginx_before))
(root / 'containers.before.json').write_text(json.dumps({name: {'id': c['Id'], 'start': c['State']['StartedAt'], 'image': c['Config']['Image']} for name, c in before.items()}))
(root / 'Dockerfile').write_text('FROM ' + previous + '\nLABEL org.opencontainers.image.revision="' + manifest['commit'] + '"\nCOPY dist/ /usr/share/nginx/html/\n')
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile\n')
subprocess.run(['docker', 'build', '--network', 'none', '-t', image, str(root)], check=True, timeout=180)
compose['services']['frontend']['image'] = image
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original and protected() == fingerprints
assert sha((base / 'config.yaml').read_bytes()) == config_hash
for name, old in before.items():
    now = inspect(name)
    assert (now['Id'], now['State']['StartedAt']) == (old['Id'], old['State']['StartedAt'])
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True, timeout=30)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True, timeout=90)
    for attempt in range(40):
        try:
            verify_files(manifest)
            break
        except Exception:
            if attempt == 39:
                raise
            time.sleep(1)
    assert fetch('/config.js') == runtime and nginx_hashes() == nginx_before
    assert protected() == fingerprints and sha((base / 'config.yaml').read_bytes()) == config_hash
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'151|f'
    assert fetch('/health', True)[0] == 200 and fetch('/api/v1/auth/me', True)[0] == 401
    assert fetch('/mcp/user-card-probe-0126', headers={'Authorization': 'Bearer invalid_probe'})[0] == 401
    assert fetch('/embed.html')[0] == 404
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == backend_hash
    now_front = inspect('weknora-images-frontend')
    assert now_front['Config']['Image'] == image and now_front['State']['Running'] and now_front['RestartCount'] == 0
    assert dict(item.split('=', 1) for item in now_front['Config']['Env']) == dict(item.split('=', 1) for item in front['Config']['Env'])
    for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
        assert now_front['Config'].get(key) == front['Config'].get(key), key
    assert sorted(now_front['HostConfig'].get('Binds') or []) == sorted(front['HostConfig'].get('Binds') or [])
    for key in ('PortBindings', 'RestartPolicy'):
        assert now_front['HostConfig'].get(key) == front['HostConfig'].get(key), key
    for name, old in before.items():
        if name != 'weknora-images-frontend':
            now = inspect(name)
            assert (now['Id'], now['State']['StartedAt']) == (old['Id'], old['State']['StartedAt']), name
    assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
    result = {'commit': manifest['commit'], 'frontend_image': image, 'file_count': len(manifest['files']),
              'schema': 151, 'backend_unchanged': True, 'protected_tables': 23,
              'protected_data_unchanged': True, 'config_unchanged': True,
              'other_containers_unchanged': True, 'healthy': True}
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    assert compose_file.read_bytes() == updated, 'Compose被其他操作更新，停止自动恢复'
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True, timeout=90)
    (root / 'rollback.json').write_text(json.dumps({'frontend_image': previous, 'database_restored': False}))
    raise
