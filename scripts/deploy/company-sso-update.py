"""仅更新已存在的8081实例；发布目录内需有经校验的payload.tar.gz。"""
import hashlib,json,os,pathlib,shutil,subprocess,sys,time,tarfile

def run(args,**kwargs):return subprocess.check_output(args,**kwargs)
root=pathlib.Path(sys.argv[1]).resolve()
assert root.parent==pathlib.Path('/home/work/apps') and root.name.startswith('weknora-company-sso-')
os.umask(0o077)
base=pathlib.Path('/home/work/apps/weknora-mcp-images-20261109')
assert not (root/'deployed.json').exists()
expected=(root/'payload.sha256').read_text().split()[0]
assert hashlib.sha256((root/'payload.tar.gz').read_bytes()).hexdigest()==expected
with tarfile.open(root/'payload.tar.gz') as tar:
 for member in tar.getmembers():
  target=(root/member.name).resolve()
  assert target.is_relative_to(root) and not member.issym() and not member.islnk()
 tar.extractall(root,filter='data')
# The safe tar filter clears directory modes; umask 077 would make payload
# directories root-only inside COPY layers. Only normalize public image assets.
for directory in [root/'migrations',root/'dist']:
 for current,dirs,files in os.walk(directory):
  os.chmod(current,0o755)
  for filename in files:os.chmod(pathlib.Path(current)/filename,0o644)
os.chmod(root/'WeKnora',0o755)
def inspect(name):return json.loads(run(['docker','inspect',name]))[0]
before={d['Name'].lstrip('/'):{'id':d['Id'],'start':d['State']['StartedAt'],'image':d['Image']} for d in json.loads(run(['docker','inspect',*run(['docker','ps','-q'],text=True).split()]))}
(root/'containers.before.json').write_text(json.dumps(before))
app=inspect('weknora-images-app');front=inspect('weknora-images-frontend')
assert app['Config']['Labels']['com.docker.compose.project']=='weknora-mcp-images'
compose=json.loads((base/'compose.json').read_text())
for f in ['compose.json','config.yaml']:shutil.copy2(base/f,root/(f+'.before'))
with (root/'database.before.dump').open('wb') as out:
 subprocess.run(['docker','exec','weknora-images-postgres','sh','-c','exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc'],stdout=out,check=True)
assert (root/'database.before.dump').stat().st_size>0
run(['docker','exec','-i','weknora-images-postgres','pg_restore','--list'],input=(root/'database.before.dump').read_bytes())
tables=['wiki_pages','knowledges','chunks','chunk_images','production_documents','production_runs']
def fingerprints():
 sql='\n'.join("SELECT '%s',count(*),md5(string_agg(h,'' ORDER BY h)) FROM (SELECT md5(row_to_json(t)::text) h FROM %s t) q;"%(t,t) for t in tables)
 return run(['docker','exec','-i','weknora-images-postgres','sh','-c','exec psql -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],input=sql.encode())
data=fingerprints();(root/'data.before.txt').write_bytes(data)
tag='company-sso-20261111'
for name,old,lines in [
 ('app',app['Config']['Image'],['COPY WeKnora /app/WeKnora','COPY migrations/ /app/migrations/']),
 ('frontend',front['Config']['Image'],['COPY dist/ /usr/share/nginx/html/'])]:
 (root/('Dockerfile.'+name)).write_text('FROM '+old+'\n'+'\n'.join(lines)+'\n')
 subprocess.run(['docker','build','--progress=plain','--network','none','-f',str(root/('Dockerfile.'+name)),'-t','weknora-mcp-images/'+name+':'+tag,str(root)],check=True)
# Preserve running proxy configuration (including route probe) across frontend recreation.
subprocess.run(['docker','cp','weknora-images-frontend:/etc/nginx/conf.d',str(root/'nginx-conf')],check=True)
config=(base/'config.yaml').read_text()
assert '\ncompany_sso:' not in config
config+='\ncompany_sso:\n  enable: true\n  app_code: weknora\n  public_origin: https://xkhub.zhuanspirit.com\n  bindings: {}\n'
compose['services']['app']['image']='weknora-mcp-images/app:'+tag
compose['services']['frontend']['image']='weknora-mcp-images/frontend:'+tag
for key in ['app','frontend']:
 compose['services'][key].pop('build',None)
compose['services']['frontend'].setdefault('volumes',[]).append({'type':'bind','source':str(root/'nginx-conf'),'target':'/etc/nginx/conf.d','read_only':True})
env=compose['services']['app'].setdefault('environment',{})
assert isinstance(env,dict)
env.update({'COMPANY_SSO_ENABLE':'true','COMPANY_SSO_APP_CODE':'weknora','COMPANY_SSO_PUBLIC_ORIGIN':'https://xkhub.zhuanspirit.com','FEISHU_AUTH_ENABLE':'false','OIDC_AUTH_ENABLE':'false'})
try:
 (base/'config.yaml').write_text(config)
 (base/'compose.json').write_text(json.dumps(compose,indent=2))
 cmd=['docker','compose','-p','weknora-mcp-images','-f',str(base/'compose.json')]
 subprocess.run(cmd+['config','--quiet'],check=True)
 subprocess.run(cmd+['up','-d','--no-deps','--no-build','--pull','never','app','frontend'],check=True)
 for attempt in range(90):
  health=subprocess.run(['curl','--noproxy','*','-fsS','--max-time','3','http://127.0.0.1:18081/health'],capture_output=True)
  if health.returncode==0:break
  time.sleep(2)
 else:raise RuntimeError('新后端未就绪，保留备份供检查')
 migration=run(['docker','exec','-i','weknora-images-postgres','sh','-c','exec psql -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],input=b'SELECT version,dirty FROM schema_migrations; SELECT count(*) FROM company_identities;').decode().splitlines()
 version,dirty=migration[0].split('|')
 assert int(version)>=141 and dirty=='f','公司身份迁移未完成'
 # Exercise the public login routes through the real global middleware.
 def http_status(path,headers=None):
  args=['curl','--noproxy','*','-sS','--max-time','15','-o','/dev/null','-w','%{http_code}']
  if headers is not None:
   args+=['-X','POST']
   for header in headers:args+=['-H',header]
  return run(args+['http://127.0.0.1:18081'+path],text=True)
 assert http_status('/api/v1/auth/company-sso/config')=='200'
 assert http_status('/api/v1/auth/company-sso/exchange',[])=='403'
 assert http_status('/api/v1/auth/company-sso/exchange',['Origin: https://xkhub.zhuanspirit.com','X-WeKnora-SSO: 1'])=='401'
 assert fingerprints()==data,'业务数据指纹变化，请核查并保留所有数据'
 for name,v in before.items():
  if name in ['weknora-images-app','weknora-images-frontend']:continue
  now=inspect(name)
  assert now['Id']==v['id'] and now['State']['StartedAt']==v['start'],name
 for name in ['weknora-images-app','weknora-images-frontend']:
  now=inspect(name);assert now['State']['Running'] and now['RestartCount']==0
 result={'status':'deployed','business_fingerprints_equal':True,'other_containers_unchanged':True,'time':time.time()}
 (root/'deployed.json').write_text(json.dumps(result))
 print(json.dumps(result))
except Exception:
 # Keep additive schema changes and all data; restore only the application release.
 shutil.copy2(root/'compose.json.before',base/'compose.json')
 shutil.copy2(root/'config.yaml.before',base/'config.yaml')
 subprocess.run(['docker','compose','-p','weknora-mcp-images','-f',str(base/'compose.json'),'up','-d','--no-deps','--no-build','--pull','never','app','frontend'],check=True)
 raise
