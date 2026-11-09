#!/usr/bin/env bash
# 将已校验的完整镜像和本机快照恢复至独立实例，不操作既有部署。
set -euo pipefail
umask 077
cd "${1:?请指定本次独立部署目录}"
test "$(hostname -s)" = tjtx168-24-143
test -f SHA256SUMS
sha256sum -c SHA256SUMS
test ! -f deployment-complete.txt
if docker ps -a --format '{{.Names}}' | grep -q '^weknora-images-'; then
  echo '独立实例容器已存在，请人工检查本次部署进度。' >&2
  exit 1
fi
if ss -lnt | awk '{print $4}' | grep -Eq ':(8081|18081)$'; then
  echo '新实例端口已被占用。' >&2
  exit 1
fi
test "$(df --output=avail -B1 . | tail -1)" -gt 12000000000
docker inspect $(docker ps -q) --format '{{.Id}} {{.Name}} {{.State.StartedAt}}' > original-runtime.before.txt
docker image ls --no-trunc --format '{{.Repository}}:{{.Tag}} {{.ID}}' | sort > original-images.before.txt
tar -tzf data.tar.gz > data-archive.list
if grep -Eq '(^/|(^|/)\.\.(/|$))' data-archive.list; then
  echo '数据包包含越界路径。' >&2
  exit 1
fi
tar -xzf data.tar.gz
chmod 600 compose.json config.yaml database.dump files.tar.gz
python3 - <<'PY'
import json
d=json.load(open('compose.json'))
assert d['name']=='weknora-mcp-images'
assert set(d['services'])=={'app','frontend','postgres','redis','docreader'}
assert set(d['networks'])=={'isolated'}
for name,s in d['services'].items():
    assert s['container_name']=='weknora-images-'+name
    assert s['image'].startswith('weknora-mcp-images/')
    assert not s.get('privileged')
    assert not s.get('network_mode')
    assert set(s['networks'])=={'isolated'}
    for v in s.get('volumes',[]):
        assert v['type']=='volume' or (v['source']=='./config.yaml' and v['read_only'])
for v in d['volumes'].values():
    assert not v.get('external') and not v.get('name')
print('独立容器、镜像、网络及存储隔离检查通过。')
PY
docker load -i images.tar.gz > image-load.log
compose=(docker compose -p weknora-mcp-images -f compose.json)
"${compose[@]}" config --quiet
"${compose[@]}" up -d --no-build --pull never postgres redis docreader
for attempt in $(seq 1 60); do
  if [ "$(docker inspect weknora-images-postgres --format '{{.State.Health.Status}}')" = healthy ]; then break; fi
  sleep 2
done
test "$(docker inspect weknora-images-postgres --format '{{.State.Health.Status}}')" = healthy
# 镜像的 template1 已预装 paradedb 等扩展；快照包含其结构，须从 template0 恢复。
# 此处只允许处理本脚本新建的独立数据库，存在业务表时立即停止。
test "$(docker inspect weknora-images-postgres --format '{{index .Config.Labels "com.docker.compose.project"}}')" = weknora-mcp-images
docker exec weknora-images-postgres sh -ec '
 count=$(psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "SELECT count(*) FROM pg_tables WHERE tablename IN (\$q\$knowledges\$q\$,\$q\$wiki_pages\$q\$)")
 test "$count" = 0
 dropdb -U "$POSTGRES_USER" "$POSTGRES_DB"
 createdb -U "$POSTGRES_USER" -T template0 "$POSTGRES_DB"
'
docker exec -i weknora-images-postgres sh -c 'exec pg_restore --exit-on-error --no-owner --no-privileges -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < database.dump > restore.log 2>&1
"${compose[@]}" create --no-build app frontend
app_image=$(python3 -c 'import json; print(json.load(open("compose.json"))["services"]["app"]["image"])')
docker run --rm --network none --memory 128m --cpus 0.25 --entrypoint tar -i -v weknora-mcp-images_data-files:/restore "$app_image" -xzf - -C /restore < files.tar.gz
sed -n "/^SELECT /p" core-data-check.sh | docker exec -i weknora-images-postgres sh -c 'exec psql -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "$POSTGRES_DB"' > data-fingerprints.restored.txt
diff -u data-fingerprints.txt data-fingerprints.restored.txt
"${compose[@]}" up -d --no-build --pull never app frontend
for attempt in $(seq 1 90); do
  if curl -fsS http://127.0.0.1:18081/health > new-health.json 2>/dev/null; then break; fi
  sleep 2
done
curl -fsS http://127.0.0.1:18081/health
for attempt in $(seq 1 30); do
  if curl -fsS -o /dev/null http://192.168.24.143:8081/; then break; fi
  sleep 2
done
curl -fsS -o /dev/null http://192.168.24.143:8081/
while read -r container_id name started; do
  test "$(docker inspect "$container_id" --format '{{.State.StartedAt}}')" = "$started"
  test "$(docker inspect "$container_id" --format '{{.State.Running}}')" = true
done < original-runtime.before.txt
docker image ls --no-trunc --format '{{.Repository}}:{{.Tag}} {{.ID}}' | sort > all-images.after.txt
while IFS= read -r image; do grep -Fxq "$image" all-images.after.txt; done < original-images.before.txt
curl -fsS http://127.0.0.1:8080/health > original-health.after.json
curl -fsS -o /dev/null http://127.0.0.1/
"${compose[@]}" ps
date -Iseconds > deployment-complete.txt
echo '新实例完整部署成功，原有容器启动时间、镜像标签和健康状态核对通过。'
