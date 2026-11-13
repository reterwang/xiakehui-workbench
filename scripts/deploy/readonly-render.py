"""第0082批：发布只读会话消息正文渲染，仅更新原8081服务前端。"""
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

root = Path('/home/work/apps/weknora-readonly-render-0082-r2')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
image = 'weknora-mcp-images/frontend:readonly-render-0082'
os.umask(0o077)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args):
    return subprocess.check_output(args)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def fetch(path):
    with urllib.request.urlopen('http://192.168.24.143:8081' + path, timeout=5) as response:
        assert response.status == 200
        return response.read()


assert not (root / 'verified.json').exists(), '本批次已完成，禁止重复发布'
assert shutil.disk_usage(root).free > 256 * 1024**2, '可用空间不足256MiB，停止发布'
manifest = json.loads((root / 'manifest.json').read_text())
assert manifest['commit'] == '70af42d1aa79eee0c4784dfe5747c7965a200462'
assert manifest['readonly_bundle'] in manifest['files']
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
    assert path and not path.startswith('/')
    local = (root / 'dist' / path).resolve()
    assert local.is_relative_to(root / 'dist') and digest(local.read_bytes()) == expected

before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
front = before['weknora-images-frontend']
assert front['Config']['Labels']['com.docker.compose.project'] == 'weknora-mcp-images'
assert front['Config']['Image'] == 'weknora-mcp-images/frontend:builtin-editor-0080'
assert before['weknora-images-app']['Config']['Image'] == 'weknora-mcp-images/app:platform-builtins-0078'
assert before['weknora-images-app']['State']['Health']['Status'] == 'healthy'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['frontend']['image'] == front['Config']['Image']
config_hash = digest((base / 'config.yaml').read_bytes())
runtime_config_hash = digest(fetch('/config.js'))
(root / 'compose.before.json').write_bytes(original)
(root / 'containers.before.json').write_text(json.dumps({
    name: {'id': value['Id'], 'start': value['State']['StartedAt'], 'image': value['Image']}
    for name, value in before.items()
}))
(root / 'Dockerfile').write_text('FROM ' + front['Config']['Image'] + '\nCOPY dist/ /usr/share/nginx/html/\n')
(root / '.dockerignore').write_text('*\n!dist/\n!Dockerfile\n')
subprocess.run(['docker', 'build', '--network', 'none', '-t', image, str(root)], check=True)
compose['services']['frontend']['image'] = image
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
# 检测备份后是否出现其他发布，避免覆盖并发修改；检查失败时不触发恢复。
assert compose_file.read_bytes() == original
assert inspect('weknora-images-frontend')['Id'] == front['Id']
try:
    compose_file.write_text(json.dumps(compose, indent=2))
    subprocess.run(cmd + ['config', '--quiet'], check=True)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True)
    for attempt in range(30):
        try:
            assert fetch('/') == (root / 'dist/index.html').read_bytes()
            break
        except Exception:
            if attempt == 29:
                raise
            time.sleep(1)
    for path, expected in manifest['files'].items():
        # embed.html 是 Nginx internal 目标，直连必须保持404；不改变渠道访问策略。
        content = run('docker', 'exec', 'weknora-images-frontend',
                      'cat', '/usr/share/nginx/html/embed.html') if path == 'embed.html' else fetch('/' + path)
        assert digest(content) == expected, path
    try:
        fetch('/embed.html')
        raise AssertionError('嵌入内部页面不应允许直接访问')
    except urllib.error.HTTPError as error:
        assert error.code == 404
    now = inspect('weknora-images-frontend')
    assert now['Config']['Image'] == image and now['State']['Running']
    assert now['RestartCount'] == 0
    for name, value in before.items():
        if name == 'weknora-images-frontend':
            continue
        current = inspect(name)
        assert (current['Id'], current['State']['StartedAt']) == (value['Id'], value['State']['StartedAt'])
    assert digest((base / 'config.yaml').read_bytes()) == config_hash
    assert digest(fetch('/config.js')) == runtime_config_hash
    with urllib.request.urlopen('http://127.0.0.1:18081/health', timeout=5) as response:
        assert response.status == 200
    assert inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy'
    for path in ('/api/v1/system/admin/users', '/api/v1/system/admin/platform/tenants', '/api/v1/system/admin/platform/builtin-agents', '/api/v1/system/admin/platform/sessions'):
        try:
            urllib.request.urlopen('http://127.0.0.1:18081' + path, timeout=5)
            raise AssertionError('管理接口不应允许未登录访问')
        except urllib.error.HTTPError as error:
            assert error.code == 401
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == '6497818401113f6cbe84e72d79e3797bcca427d724934fb13baed7da38c3f9a5'
    result = {
        'commit': manifest['commit'], 'frontend_image': image,
        'http_status': 200, 'backend_health': 'healthy',
        'other_containers_unchanged': True, 'config_unchanged': True,
        'runtime_config_unchanged': True,
        'formula_font_count': manifest['formula_font_count'],
        'embed_internal_status': 404,
        'unauthenticated_admin_access_denied': True,
        'real_session_content_modified': False,
        'readonly_bundle': manifest['readonly_bundle'],
        'payload_sha256': manifest['payload_sha256'],
        'verified_files': manifest['files'],
    }
    (root / 'verified.json').write_text(json.dumps(result, indent=2))
    print(json.dumps(result), flush=True)
except Exception:
    logs = subprocess.run(['docker', 'logs', '--tail', '100', 'weknora-images-frontend'], capture_output=True)
    (root / 'frontend.failure.log').write_bytes(logs.stdout + logs.stderr)
    compose_file.write_bytes(original)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'frontend'], check=True)
    raise
