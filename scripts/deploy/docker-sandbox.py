"""第0092批：为现有云端配置按会话分配的 Docker 沙箱，不改变账号权限。"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

os.umask(0o077)
root = Path(sys.argv[1] if len(sys.argv) > 1 else '/home/work/apps/weknora-docker-sandbox-0092').resolve()
assert root.parent == Path('/home/work/apps') and root.name.startswith('weknora-docker-sandbox-0092')
base = Path('/home/work/apps/weknora-mcp-images-20261109')
compose_file = base / 'compose.json'
image = ('mirror.ccs.tencentyun.com/wechatopenai/weknora-sandbox'
         '@sha256:fd0f71887cde3d48ca3d8c502a12ca21b8aa87d23df9b9720f76252003dc17c4')
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))


def run(*args, **kwargs):
    return subprocess.check_output(args, timeout=kwargs.pop('timeout', 45), **kwargs)


def inspect(name):
    return json.loads(run('docker', 'inspect', name))[0]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def sql(query, write=False):
    prefix = 'BEGIN;' if write else 'BEGIN READ ONLY;'
    return run('docker', 'exec', '-i', 'weknora-images-postgres', 'sh', '-c',
               'exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"',
               input=(prefix + '\n' + query + '\nCOMMIT;').encode()).decode().strip()


def quoted(value):
    return "'" + value.replace("'", "''") + "'"


def fetch(path, frontend=False, headers=None):
    origin = 'http://192.168.24.143:8081' if frontend else 'http://127.0.0.1:18081'
    try:
        with urllib.request.urlopen(urllib.request.Request(origin + path, headers=headers or {}), timeout=5) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def protected():
    queries = ["SELECT 'users',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
               "(SELECT md5(jsonb_build_array(id,tenant_id,is_active,is_system_admin,"
               "can_access_all_tenants,deleted_at)::text) h FROM users) q;"]
    for table in ('tenant_members', 'organization_tenant_members', 'models', 'system_settings',
                  'platform_model_defaults', 'model_catalog_configs', 'mcp_services',
                  'tenant_skill_catalog', 'tenant_skills', 'tool_shares'):
        queries.append("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM "
                       "(SELECT md5((to_jsonb(t)-'updated_at')::text) h FROM %s t) q;" % (table, table))
    return sql('\n'.join(queries))


def wait_app():
    for attempt in range(60):
        try:
            if fetch('/health')[0] == 200 and inspect('weknora-images-app')['State']['Health']['Status'] == 'healthy':
                return
        except Exception:
            pass
        time.sleep(1)
    raise RuntimeError('后端未就绪')


assert root.is_dir() and not (root / 'compose.before.json').exists(), '发布目录已有配置记录，停止覆盖'
assert (root / 'cleanup-verified.json').is_file()
assert shutil.disk_usage(root).free > 1024**3
image_info = json.loads(run('docker', 'image', 'inspect', image))[0]
assert image_info['Id'] == 'sha256:518ea7f00ac2099f1a0c74cf926e1a500eef06839ac681ec14d1bdcd77c990c3'
assert image_info['Architecture'] == 'amd64'
assert (root / 'sandbox-probe').is_file()
dictionary = '/go/pkg/mod/github.com/yanyiwu/gojieba@v1.4.7/deps/cppjieba/dict'
run('docker', 'exec', 'weknora-images-app', 'test', '-f', dictionary + '/jieba.dict.utf8')
socket_before = Path('/var/run/docker.sock').stat()
assert stat.S_ISSOCK(socket_before.st_mode) and stat.S_IMODE(socket_before.st_mode) == 0o660
before = {name: inspect(name) for name in run('docker', 'ps', '--format', '{{.Names}}').decode().split()}
app = before['weknora-images-app']
assert app['Config']['Image'] == 'weknora-mcp-images/app:assistant-identity-0089'
assert before['weknora-images-frontend']['Config']['Image'] == 'weknora-mcp-images/frontend:skill-upload-0091'
assert app['State']['Health']['Status'] == 'healthy'
assert sql('SELECT version,dirty FROM schema_migrations;') == '145|f'
assert sql("SELECT count(*) FROM system_settings WHERE key='sandbox.docker_enabled';") == '0'
assert sql('SELECT count(*) FROM tenant_sandbox_configs WHERE deleted_at IS NULL;') == '0'
source_tenant = int(sql('SELECT tenant_id FROM platform_infrastructures WHERE id=1;'))
assert source_tenant == 10000
assert sql('SELECT count(*) FROM tenants WHERE id=10000 AND deleted_at IS NULL;') == '1'
original = compose_file.read_bytes()
compose = json.loads(original)
assert compose['services']['app']['image'] == app['Config']['Image']
config_hash = sha((base / 'config.yaml').read_bytes())
backend_hash = run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0]
assert backend_hash == 'dd124dcdf4031283739354cb377171e0fc4693647cda00815241490f488e29ec'
frontend_before = fetch('/', frontend=True)
runtime_before = fetch('/config.js', frontend=True)
protected_before = protected()
(root / 'compose.before.json').write_bytes(original)
shutil.copyfile(base / 'config.yaml', root / 'config.before.yaml')
(root / 'protected.before.txt').write_text(protected_before)
(root / 'sandbox-configs.before.json').write_text(sql(
    "SELECT coalesce(json_agg(to_jsonb(t)),'[]') FROM tenant_sandbox_configs t;"))
(root / 'containers.before.json').write_text(json.dumps({name: {'id': c['Id'],
    'start': c['State']['StartedAt'], 'image': c['Config']['Image']} for name, c in before.items()}, indent=2))

config_id = str(uuid.uuid4())
config = {
    'sandbox_type': 'docker', 'allocation_mode': 'session', 'skill_rollout': 'next_turn',
    'default_timeout_sec': 120, 'terminal_idle_disconnect_sec': 900,
    'docker': {'image': image, 'host': 'unix:///var/run/docker.sock',
               'cpu_limit': 1, 'memory_limit_mb': 512, 'pids_limit': 256,
               'network_mode': 'bridge', 'idle_ttl_seconds': 900, 'http_timeout_sec': 30},
}
name = '服务器 Docker 沙箱'
description = '每会话独立容器；1核、512MiB、256进程，空闲15分钟回收。标准Python与Node环境。'
(root / 'sandbox-config.json').write_text(json.dumps(config, ensure_ascii=False, indent=2))
(root / 'sandbox-identity.json').write_text(json.dumps({'id': config_id, 'tenant_id': source_tenant,
    'name': name, 'description': description}, ensure_ascii=False, indent=2))
service = compose['services']['app']
assert isinstance(service.get('environment'), dict)
service['environment']['WEKNORA_SANDBOX_DOCKER_ENABLED'] = 'true'
volumes = service.setdefault('volumes', [])
assert not any('/var/run/docker.sock' in json.dumps(mount) for mount in volumes)
volumes.append({'type': 'bind', 'source': '/var/run/docker.sock',
                'target': '/var/run/docker.sock', 'read_only': True})
updated = json.dumps(compose, indent=2).encode()
cmd = ['docker', 'compose', '-p', 'weknora-mcp-images', '-f', str(compose_file)]
assert compose_file.read_bytes() == original and protected() == protected_before
inserted = False
try:
    compose_file.write_bytes(updated)
    subprocess.run(cmd + ['config', '--quiet'], check=True, timeout=30)
    subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True, timeout=90)
    wait_app()
    work = '/tmp/weknora-sandbox-probe-0092'
    run('docker', 'exec', 'weknora-images-app', 'mkdir', '-p', work)
    for src, dst in [('sandbox-probe', 'probe'), ('sandbox-config.json', 'config.json')]:
        run('docker', 'cp', str(root / src), 'weknora-images-app:' + work + '/' + dst)
    run('docker', 'exec', 'weknora-images-app', 'chmod', '755', work + '/probe')
    run('docker', 'exec', 'weknora-images-app', 'chmod', '644', work + '/config.json')
    probe = subprocess.run(['docker', 'exec', '-e', 'JIEBA_DICT_DIR=' + dictionary,
                            'weknora-images-app', 'gosu', 'appuser',
                            work + '/probe', work + '/config.json'], capture_output=True, timeout=180)
    (root / 'probe.log').write_bytes(probe.stdout + probe.stderr)
    assert probe.returncode == 0, '实际应用账号的沙箱探针失败，请检查probe.log'
    lines = [line for line in probe.stdout.decode().splitlines() if line.startswith('{')]
    probe_result = json.loads(lines[-1])
    assert probe_result['config_valid'] and probe_result['pypi_egress']
    assert probe_result['state_persisted'] and probe_result['timeout_enforced']
    assert not run('docker', 'ps', '-aq', '--filter', 'id=' + probe_result['sandbox_id']).strip(), '探针容器未清理'
    (root / 'probe-verified.json').write_text(json.dumps(probe_result, ensure_ascii=False, indent=2))
    current = inspect('weknora-images-app')
    assert current['Config']['Image'] == app['Config']['Image'] and current['RestartCount'] == 0
    assert run('docker', 'exec', 'weknora-images-app', 'sha256sum', '/app/WeKnora').decode().split()[0] == backend_hash
    assert protected() == protected_before and sha((base / 'config.yaml').read_bytes()) == config_hash
    assert fetch('/', frontend=True) == frontend_before and fetch('/config.js', frontend=True) == runtime_before
    assert fetch('/embed.html', frontend=True)[0] == 404
    assert fetch('/api/v1/skills/catalog', frontend=True, headers={'Host': 'xkhub.zhuanspirit.com'})[0] == 403
    assert fetch('/api/v1/sandbox-configs')[0] == 401
    assert sql('SELECT version,dirty FROM schema_migrations;') == '145|f'
    for other_name, container in before.items():
        if other_name != 'weknora-images-app':
            now = inspect(other_name)
            assert (now['Id'], now['State']['StartedAt']) == (container['Id'], container['State']['StartedAt']), other_name
    socket_after = Path('/var/run/docker.sock').stat()
    assert (socket_after.st_uid, socket_after.st_gid, socket_after.st_mode) == (
        socket_before.st_uid, socket_before.st_gid, socket_before.st_mode)
    config_json = json.dumps(config, ensure_ascii=False)
    # 本次从服务器写入不含凭据的新增配置；公共来源沿用平台固定空间，保留用户权限。
    # 配置已通过项目原生解析器、Engine适配器和应用进程账号验证，未伪造管理员会话。
    query = """DO $$ BEGIN
IF EXISTS(SELECT 1 FROM tenant_sandbox_configs WHERE deleted_at IS NULL)
THEN RAISE EXCEPTION '沙箱配置已变化'; END IF;
END $$;
INSERT INTO tenant_sandbox_configs(id,tenant_id,name,description,sandbox_type,config,created_at,updated_at)
VALUES(%s,%s,%s,%s,'docker',%s::jsonb,NOW(),NOW());
SELECT id FROM tenant_sandbox_configs WHERE id=%s;""" % (
        quoted(config_id), source_tenant, quoted(name), quoted(description), quoted(config_json), quoted(config_id))
    assert sql(query, write=True) == config_id
    inserted = True
    result = {'sandbox_config_id': config_id, 'name': name, 'source_tenant': source_tenant,
              'image': image, 'image_id': image_info['Id'], 'cpu_limit': 1,
              'memory_limit_mb': 512, 'pids_limit': 256, 'idle_ttl_seconds': 900,
              'allocation_mode': 'session', 'backend_health': 'healthy',
              'protected_data_unchanged': True, 'other_containers_unchanged': True,
              'socket_permissions_unchanged': True, 'probe_container_cleaned': True,
              'database_schema': 145, 'free_bytes': shutil.disk_usage(root).free}
    (root / 'verified.json').write_text(json.dumps(result, ensure_ascii=False, indent=2))
    print(json.dumps(result, ensure_ascii=False), flush=True)
except Exception:
    # 新配置可能已被用户选用，不自动删除已落库配置或回退数据库。
    if not inserted:
        assert compose_file.read_bytes() == updated, 'Compose已变化，停止自动恢复'
        compose_file.write_bytes(original)
        subprocess.run(cmd + ['up', '-d', '--no-deps', '--no-build', '--pull', 'never', 'app'], check=True, timeout=90)
        wait_app()
        (root / 'rollback.json').write_text(json.dumps({'compose_restored': True, 'database_restored': False}))
    raise
finally:
    run('docker', 'exec', 'weknora-images-app', 'rm', '-f',
        '/tmp/weknora-sandbox-probe-0092/probe', '/tmp/weknora-sandbox-probe-0092/config.json')
    subprocess.run(['docker', 'exec', 'weknora-images-app', 'rmdir', '/tmp/weknora-sandbox-probe-0092'],
                   capture_output=True, timeout=15)
