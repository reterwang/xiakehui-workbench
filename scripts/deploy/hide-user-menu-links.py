"""第0060批：仅发布隐藏用户菜单外部链接的前端。"""
import hashlib,json,os,pathlib,subprocess,tarfile,time,urllib.request,shutil

root=pathlib.Path('/home/work/apps/weknora-hide-menu-0060')
base=pathlib.Path('/home/work/apps/weknora-mcp-images-20261109/compose.json')
os.umask(0o077)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))
def run(*args):return subprocess.check_output(args)
def inspect(name):return json.loads(run('docker','inspect',name))[0]
assert not (root/'verified.json').exists()
assert shutil.disk_usage(root).free > 256*1024**2, '可用空间不足256MiB，停止发布'
payload=root/'dist.tar.gz'
assert hashlib.sha256(payload.read_bytes()).hexdigest()==(root/'sha256.txt').read_text().strip()
with tarfile.open(payload) as tar:
 for m in tar.getmembers():
  assert (root/m.name).resolve().is_relative_to(root) and not m.issym() and not m.islnk()
 tar.extractall(root,filter='data')
for current,dirs,files in os.walk(root/'dist'):
 os.chmod(current,0o755)
 for f in files:os.chmod(pathlib.Path(current)/f,0o644)
before={n:inspect(n) for n in run('docker','ps','--format','{{.Names}}').decode().split()}
front=before['weknora-images-frontend']
assert front['Config']['Labels']['com.docker.compose.project']=='weknora-mcp-images'
(root/'before.json').write_text(json.dumps({n:{'id':v['Id'],'start':v['State']['StartedAt'],'image':v['Image']} for n,v in before.items()}))
original=base.read_bytes()
(root/'compose.before.json').write_bytes(original)
image='weknora-mcp-images/frontend:hide-menu-0060'
(root/'Dockerfile').write_text('FROM '+front['Config']['Image']+'\nCOPY dist/ /usr/share/nginx/html/\n')
subprocess.run(['docker','build','--network','none','-t',image,str(root)],check=True)
compose=json.loads(original)
assert compose['services']['frontend']['image']==front['Config']['Image']
compose['services']['frontend']['image']=image
cmd=['docker','compose','-p','weknora-mcp-images','-f',str(base)]
try:
 base.write_text(json.dumps(compose,indent=2))
 subprocess.run(cmd+['config','--quiet'],check=True)
 subprocess.run(cmd+['up','-d','--no-deps','--no-build','--pull','never','frontend'],check=True)
 for attempt in range(30):
  try:
   with urllib.request.urlopen('http://192.168.24.143:8081/',timeout=3) as r:
    assert r.status==200
    html=r.read()
   break
  except Exception:
   if attempt==29:raise
   time.sleep(1)
 assert html==(root/'dist/index.html').read_bytes()
 for n,v in before.items():
  if n=='weknora-images-frontend':continue
  now=inspect(n)
  assert (now['Id'],now['State']['StartedAt'])==(v['Id'],v['State']['StartedAt'])
 with urllib.request.urlopen('http://127.0.0.1:18081/health',timeout=5) as r:assert r.status==200
 result={'frontend_image':image,'http_status':200,'other_containers_unchanged':True,'payload_sha256':hashlib.sha256(payload.read_bytes()).hexdigest()}
 (root/'verified.json').write_text(json.dumps(result))
 print(json.dumps(result))
except Exception:
 base.write_bytes(original)
 subprocess.run(cmd+['up','-d','--no-deps','--no-build','--pull','never','frontend'],check=True)
 raise
