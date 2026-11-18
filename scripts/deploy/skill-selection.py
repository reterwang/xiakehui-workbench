"""第0122批：发布智能体指定技能保存与回显修复。"""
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
root = Path('/home/work/apps/weknora-skill-selection-0122')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
image = 'weknora-mcp-images/frontend:skill-selection-0122'
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, timeout=kwargs.pop('timeout', 60), **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def fetch(path, backend=False, method='GET', headers=None):
    origin = 'http://127.0.0.1:18081' if backend else 'http://192.168.24.143:8081'
    try:
        with urllib.request.urlopen(urllib.request.Request(origin + path, method=method, headers=headers or {}), timeout=10) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=('BEGIN READ ONLY;\n' + query + '\nCOMMIT;').encode())


def protected():
    tables = ('users', 'tenant_members', 'organization_tenant_members', 'organizations', 'models',
              'system_settings', 'platform_model_defaults', 'model_catalog_configs', 'mcp_services',
              'mcp_endpoints', 'tenant_skill_catalog', 'tenant_skill_revisions', 'tenant_skills',
              'tool_shares', 'platform_tool_sources', 'tenant_sandbox_configs', 'platform_infrastructures',
              'custom_agents', 'knowledge_bases', 'knowledges', 'workspace_root_copies')
    queries = []
    for table in tables:
        where = " WHERE id <> '" + manifest['verification_agent_id'] + "'" if table == 'custom_agents' else ''
        queries.append("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                       "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t%s) q;" % (table, table, where))
    return sql('\n'.join(queries))


def nginx_hashes():
    return sorted(run('docker', 'exec', 'weknora-images-frontend', 'sh', '-c',
                      'find /etc/nginx -type f -exec sha256sum {} +').decode().splitlines())


assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录已有记录，停止覆盖'
assert shutil.disk_usage(root).free > 256 * 1024**2, '磁盘空间不足，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert len(manifest['commit']) == 40 and manifest['test_count'] == 62
assert manifest['mcp_base_url'] == 'http://192.168.24.143:8081'
assert manifest['type_check_passed'] and manifest['production_build_passed']
assert manifest['database_schema'] == 151
assert manifest['commit'] == 'cc57ccf7a52a94704d7bbd849a6a0c5e780a4e88'
assert len(manifest['verification_agent_id']) == 36 and all(c in '0123456789abcdef-' for c in manifest['verification_agent_id'])
assert len(manifest['files']) > 100 and manifest['mcp_bundle'] in manifest['files']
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
    assert local.is_relative_to(root / 'dist') and sha(local.read_bytes()) == expected, path
assert manifest['mcp_base_url'] in (root / 'dist' / manifest['mcp_bundle']).read_text()

before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
front, app = before['weknora-images-frontend'], before['weknora-images-app']
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:skill-versions-0120'
assert app['Config']['Image'] == 'weknora-mcp-images/app:skill-versions-0120'
assert front['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
assert app['State']['Health']['Status'] == 'healthy' and fetch('/health', True)[0] == 200
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'151|f'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['frontend']['image'] == front['Config']['Image']
assert compose['services']['app']['image'] == app['Config']['Image']
config_hash = sha((base / 'config.yaml').read_bytes())
runtime = fetch('/config.js')
assert runtime[0] == 200
backend_hash = run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0]
assert backend_hash == '30b91e044b4ef2f649705a09647c651d03fede2460361d6e9a91f0cd3ec71769'
fingerprints = protected()
nginx_before = nginx_hashes()
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'protected.before.txt').write_bytes(fingerprints)
(root / 'nginx.before.json').write_text(json.dumps(nginx_before, indent=2))
(root / 'containers.before.json').write_text(json.dumps({name: {'id': c['Id'], 'start': c['State']['StartedAt'], 'image': c['Config']['Image']} for name, c in before.items()}, indent=2))
(root / 'Dockerfile').write_text('FROM ' + front['Config']['Image'] + '\nLABEL org.opencontainers.image.revision="' + manifest['commit'] + '"\nCOPY dist/ /usr/share/nginx/html/\n')
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile\n')
subprocess.run(['docker', 'build', '--network', 'none', '-t', image, str(root)], check=True, timeout=180)
compose['services']['frontend']['image'] = image
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original and protected() == fingerprints
assert sha((base / 'config.yaml').read_bytes()) == config_hash
for name, c in before.items():
    now = inspect(name)
    assert (now['Id'], now['State']['StartedAt']) == (c['Id'], c['State']['StartedAt']), name
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True, timeout=30)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True, timeout=90)
    for attempt in range(40):
        try:
            assert fetch('/') == (200, (root / 'dist/index.html').read_bytes())
            break
        except Exception:
            if attempt == 39:
                raise
            time.sleep(1)
    for path, expected in manifest['files'].items():
        if path == 'embed.html':
            content = run('docker', 'exec', 'weknora-images-frontend', 'cat', '/usr/share/nginx/html/embed.html')
        else:
            status, content = fetch('/' + path)
            assert status == 200, path
        assert sha(content) == expected, path
    assert fetch('/config.js') == runtime and nginx_hashes() == nginx_before
    assert fetch('/embed.html')[0] == 404
    for method in ('GET', 'POST', 'DELETE'):
        status, body = fetch('/mcp/connectivity-probe-0122', method=method)
        assert status == 401 and json.loads(body)['error'] == 'unauthorized: missing bearer token'
        status, body = fetch('/mcp/connectivity-probe-0122', method=method, headers={'Authorization': 'Bearer mcp_invalid_probe_0122'})
        assert status == 401 and json.loads(body)['error'] == 'unauthorized: invalid token'
    assert fetch('/mcp/connectivity-probe-0122', method='OPTIONS', headers={'Origin': 'https://client.example', 'Access-Control-Request-Method': 'POST', 'Access-Control-Request-Headers': 'authorization,content-type,mcp-protocol-version,mcp-method,mcp-name'})[0] == 204
    assert fetch('/api/v1/auth/me', True)[0] == 401 and fetch('/health', True)[0] == 200
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'151|f'
    assert protected() == fingerprints and sha((base / 'config.yaml').read_bytes()) == config_hash
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == backend_hash
    now_front = inspect('weknora-images-frontend')
    assert now_front['Config']['Image'] == image and now_front['State']['Running'] and now_front['RestartCount'] == 0
    assert dict(item.split('=', 1) for item in now_front['Config']['Env']) == dict(item.split('=', 1) for item in front['Config']['Env'])
    for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
        assert now_front['Config'].get(key) == front['Config'].get(key), key
    assert sorted(now_front['HostConfig'].get('Binds') or []) == sorted(front['HostConfig'].get('Binds') or [])
    for key in ('PortBindings', 'RestartPolicy'):
        assert now_front['HostConfig'].get(key) == front['HostConfig'].get(key), key
    for name, c in before.items():
        if name != 'weknora-images-frontend':
            now = inspect(name)
            assert (now['Id'], now['State']['StartedAt']) == (c['Id'], c['State']['StartedAt']), name
    assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
    result = {'commit': manifest['commit'], 'frontend_image': image, 'mcp_base_url': manifest['mcp_base_url'], 'file_count': len(manifest['files']), 'database_schema': 151, 'backend_unchanged': True, 'other_containers_unchanged': True, 'protected_config_unchanged': True, 'nginx_unchanged': True, 'runtime_config_unchanged': True, 'mcp_auth_rejections_passed': True, 'cors_preflight_passed': True, 'free_bytes': shutil.disk_usage(root).free}
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    assert compose_file.read_bytes() == updated, 'Compose被其他操作更新，停止自动恢复'
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True, timeout=90)
    (root / 'rollback.json').write_text(json.dumps({'frontend_image': front['Config']['Image'], 'database_restored': False}))
    raise
