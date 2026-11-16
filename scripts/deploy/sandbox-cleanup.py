import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess

os.umask(0o077)
base = Path('/home/work/apps')
root = base / 'weknora-docker-sandbox-0092'
root.mkdir(exist_ok=False)
mapping = {
 'weknora-company-sso-20261111-r2/WeKnora':'weknora-mcp-images/app:company-sso-20261111',
 'weknora-permission-0057/WeKnora.before':'weknora-mcp-images/app:company-sso-20261111',
 'weknora-permission-0057/WeKnora':'weknora-mcp-images/app:baseline-permissions-0057',
 'weknora-permission-0058/WeKnora.before':'weknora-mcp-images/app:baseline-permissions-0057',
 'weknora-permission-0058/WeKnora':'weknora-mcp-images/app:login-baseline-0058',
}
def sha(file):
    with file.open('rb') as handle:
        return hashlib.file_digest(handle,'sha256').hexdigest()

containers = json.loads(subprocess.check_output(['docker','inspect',*subprocess.check_output(['docker','ps','-aq']).decode().split()]))
mounts = [Path(m['Source']).resolve() for c in containers for m in c.get('Mounts',[])]
def safe(file):
    resolved = file.resolve()
    assert resolved.is_relative_to(base) and not file.is_symlink() and file.is_file()
    assert not any(resolved == mount or resolved.is_relative_to(mount) for mount in mounts)
    assert file.name not in ('database.before.dump','database.dump','files.tar.gz','data.tar.gz')

records = []
image_hashes = {}
for path,image in mapping.items():
    file = base / path
    safe(file)
    image_id = subprocess.check_output(['docker','image','inspect',image,'--format','{{.Id}}']).decode().strip()
    if image not in image_hashes:
        output = subprocess.check_output(['docker','run','--rm','--network','none','--read-only','--cap-drop','ALL',
            '--security-opt','no-new-privileges','--entrypoint','sha256sum',image,'/app/WeKnora'],timeout=30)
        image_hashes[image] = output.decode().split()[0]
    assert sha(file) == image_hashes[image], path
    records.append({'path':str(file),'size':file.stat().st_size,'sha256':image_hashes[image],
        'recovery_image':image,'image_id':image_id})

for directory in base.glob('weknora-*'):
    if directory.name in ('weknora-mcp-images-20261109','weknora-assistant-identity-0089','weknora-skill-upload-0091',root.name):
        continue
    manifest_file = directory / 'manifest.json'
    if not manifest_file.is_file():
        continue
    manifest = json.loads(manifest_file.read_text())
    for name,keys in [('binary.patch.zst',('patch_sha256',)),('dist.tar.gz',('frontend_sha256','payload_sha256'))]:
        file = directory / name
        if not file.exists():
            continue
        expected = next((manifest[k] for k in keys if k in manifest),None)
        if not expected:
            continue
        safe(file)
        assert sha(file) == expected, str(file)
        records.append({'path':str(file),'size':file.stat().st_size,'sha256':expected,
                        'recovery':'保留源码提交、发布清单和原有镜像，必要时重新构建'})

assert len(records) >= 5
free_before = shutil.disk_usage(base).free
(root/'cleanup-plan.json').write_text(json.dumps({'files':records,'free_before':free_before},ensure_ascii=False,indent=2))
removed = []
for record in records:
    file = Path(record['path'])
    safe(file)
    assert sha(file) == record['sha256']
    file.unlink()
    removed.append(record)
    (root/'cleanup-removed.json').write_text(json.dumps(removed,ensure_ascii=False,indent=2))
result = {'removed_file_count':len(removed),'removed_bytes':sum(r['size'] for r in removed),
          'free_before':free_before,'free_after':shutil.disk_usage(base).free,
          'database_backups_preserved':True,'data_archives_preserved':True,
          'images_preserved':True,'active_mounts_preserved':True}
(root/'cleanup-verified.json').write_text(json.dumps(result,indent=2))
print(json.dumps(result))
