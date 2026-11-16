"""第0100批：仅发布内部网络地址策略；保留认证、权限及业务数据。"""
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
root = Path('/home/work/apps/weknora-network-unrestricted-0100')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
previous_app = 'weknora-mcp-images/app:default-shared-tools-0096'
previous_reader = 'weknora-mcp-images/docreader:203a2a7-20261109'
app_image = 'weknora-mcp-images/app:network-unrestricted-0100'
reader_image = 'weknora-mcp-images/docreader:network-unrestricted-0100'
flag = 'WEKNORA_NETWORK_UNRESTRICTED'
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, timeout=kwargs.pop('timeout', 60), **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def env(container):
    return dict(item.split('=', 1) for item in container['Config']['Env'])


def sha(data):
    return hashlib.sha256(data).hexdigest()


def sql(query):
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=('BEGIN READ ONLY;\n' + query + '\nCOMMIT;').encode())


def protected():
    tables = ('users', 'tenant_members', 'organization_tenant_members', 'models', 'system_settings',
              'platform_model_defaults', 'model_catalog_configs', 'mcp_services', 'mcp_endpoints',
              'tenant_skill_catalog', 'tenant_skills', 'tool_shares', 'platform_tool_sources',
              'tenant_sandbox_configs', 'platform_infrastructures', 'custom_agents')
    return sql('\n'.join("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                         "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t) q;" % (table, table)
                         for table in tables))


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
            assert all(inspect(name)['State']['Health']['Status'] == 'healthy'
                       for name in ('weknora-images-app', 'weknora-images-docreader'))
            assert fetch('/health', True)[0] == 200
            return
        except Exception:
            if attempt == 59:
                raise
            time.sleep(1)


assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录已有记录，停止覆盖'
assert shutil.disk_usage(root).free > 650 * 1024**2, '磁盘空间不足，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert len(manifest['commit']) == 40 and manifest['database_schema'] == 146
assert manifest['tests_passed'] and manifest['production_build_passed'] and manifest['baseline_failures_matched']
before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app, reader = before['weknora-images-app'], before['weknora-images-docreader']
assert app['Config']['Image'] == previous_app and reader['Config']['Image'] == previous_reader
assert app['State']['Health']['Status'] == reader['State']['Health']['Status'] == 'healthy'
assert before['weknora-images-frontend']['Config']['Image'] == 'weknora-mcp-images/frontend:mcp-direct-url-0098'
assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'146|f'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == previous_app
assert compose['services']['docreader']['image'] == previous_reader
config_sha = sha((base / 'config.yaml').read_bytes())
frontend_before = {path: fetch(path) for path in ('/', '/config.js')}
assert all(status == 200 for status, _ in frontend_before.values())
fingerprints = protected()
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'protected.before.txt').write_bytes(fingerprints)
(root / 'containers.before.json').write_text(json.dumps({name: {'id': c['Id'],
    'start': c['State']['StartedAt'], 'image': c['Config']['Image']} for name, c in before.items()}, indent=2))

patch = (root / 'binary.patch.zst').read_bytes()
assert sha(patch) == manifest['patch_sha256']
with tempfile.TemporaryDirectory(prefix='weknora-network-0100-', dir='/dev/shm') as tmp:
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
    (context / 'Dockerfile').write_text('FROM ' + previous_app + '\nCOPY --chmod=755 WeKnora /app/WeKnora\n')
    subprocess.run(['docker', 'build', '--network', 'none', '-t', app_image, str(context)], check=True, timeout=180)

for name, expected in manifest['docreader_files'].items():
    assert sha((root / name).read_bytes()) == expected['target_sha256']
    current = run('docker', 'exec', 'weknora-images-docreader', 'sha256sum', '/app/docreader/utils/' + name).decode().split()[0]
    assert current == expected['base_sha256'], name
(root / 'Dockerfile.docreader').write_text('FROM ' + previous_reader + '\nCOPY --chmod=644 ssrf.py ssrf_proxy.py /app/docreader/utils/\n')
(root / '.dockerignore').write_text('*\n!ssrf.py\n!ssrf_proxy.py\n!Dockerfile.docreader\n')
subprocess.run(['docker', 'build', '--network', 'none', '-f', str(root / 'Dockerfile.docreader'),
                '-t', reader_image, str(root)], check=True, timeout=120)
for service, image in (('app', app_image), ('docreader', reader_image)):
    compose['services'][service]['image'] = image
    environment = compose['services'][service].get('environment', {})
    if isinstance(environment, list):
        environment = dict(item.split('=', 1) for item in environment)
    environment[flag] = 'true'
    compose['services'][service]['environment'] = environment
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert protected() == fingerprints and compose_file.read_bytes() == original
for name, container in before.items():
    assert inspect(name)['Id'] == container['Id'], name
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True, timeout=30)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'docreader', 'app'], check=True, timeout=120)
    wait_healthy()
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == manifest['target_sha256']
    for name, previous, image in (('weknora-images-app', app, app_image), ('weknora-images-docreader', reader, reader_image)):
        now = inspect(name)
        assert now['Config']['Image'] == image and now['RestartCount'] == 0
        expected_env = env(previous)
        expected_env[flag] = 'true'
        assert env(now) == expected_env
        for key in ('Cmd', 'Entrypoint', 'User', 'WorkingDir'):
            assert now['Config'].get(key) == previous['Config'].get(key), key
        for key in ('PortBindings', 'RestartPolicy'):
            assert now['HostConfig'].get(key) == previous['HostConfig'].get(key), key
        assert sorted(now['HostConfig'].get('Binds') or []) == sorted(previous['HostConfig'].get('Binds') or [])
    for name, previous in before.items():
        if name not in ('weknora-images-app', 'weknora-images-docreader'):
            now = inspect(name)
            assert (now['Id'], now['State']['StartedAt']) == (previous['Id'], previous['State']['StartedAt']), name
    assert protected() == fingerprints and sha((base / 'config.yaml').read_bytes()) == config_sha
    assert all(fetch(path) == value for path, value in frontend_before.items())
    assert sql('SELECT version,dirty FROM schema_migrations;').strip() == b'146|f'
    for path in ('/api/v1/auth/me', '/api/v1/mcp-services', '/api/v1/sandbox-configs'):
        assert fetch(path, True)[0] == 401, path
    for method in ('GET', 'POST', 'DELETE'):
        assert fetch('/mcp/network-probe-0100', method=method)[0] == 401
        assert fetch('/mcp/network-probe-0100', method=method, headers={'Authorization': 'Bearer invalid_probe'})[0] == 401
    assert fetch('/mcp/network-probe-0100', method='OPTIONS', headers={'Origin': 'http://client.internal:3453',
        'Access-Control-Request-Method': 'POST', 'Access-Control-Request-Headers': 'authorization,mcp-method,mcp-name'})[0] == 204
    probe = """import urllib.request,urllib.error
from docreader.utils.ssrf import is_ssrf_safe_url
assert is_ssrf_safe_url('http://192.168.95.47:3453/mcp')[0]
assert is_ssrf_safe_url('http://service.internal:6379')[0]
assert not is_ssrf_safe_url('file:///etc/passwd')[0]
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
try:
 opener.open('http://192.168.95.47:3453/mcp',timeout=10)
except urllib.error.HTTPError as e:
 assert e.code==401
print('DOCREADER_NETWORK_POLICY_PASSED')
"""
    print(run('docker', 'exec', 'weknora-images-docreader', 'python3', '-c', probe).decode().strip())
    result = {'commit': manifest['commit'], 'backend_image': app_image, 'docreader_image': reader_image,
              'network_unrestricted': True, 'schema': 146, 'protected_config_unchanged': True,
              'frontend_and_other_containers_unchanged': True, 'auth_rejections_passed': True,
              'cors_preflight_passed': True, 'free_bytes': shutil.disk_usage(root).free}
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    assert compose_file.read_bytes() == updated, 'Compose已被其他操作更新，停止自动恢复'
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'docreader', 'app'], check=True, timeout=120)
    wait_healthy()
    (root / 'rollback.json').write_text(json.dumps({'app_image': previous_app, 'docreader_image': previous_reader, 'database_restored': False}))
    raise
