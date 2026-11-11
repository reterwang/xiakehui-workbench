// 使用真实 HTTP 流验证代理边界：非 HTML 字节、Cookie、压缩 HTML 和错误恢复。
const {test}=require('node:test');
const assert=require('node:assert/strict');
const http=require('node:http');
const zlib=require('node:zlib');
const {spawn}=require('node:child_process');
const path=require('node:path');

test('代理保留 API 字节及认证头，仅修改 HTML',async()=>{
 const binary=Buffer.from([0,255,42,13,10,128]);let received;
 const origin=http.createServer((req,res)=>{
  received={host:req.headers.host,auth:req.headers.authorization,cookie:req.headers.cookie};
  if(req.url==='/api/traces'){
   res.writeHead(200,{'Content-Type':'application/x-protobuf','Set-Cookie':'session=example; HttpOnly; SameSite=Lax'});res.end(binary);
  }else{
   res.writeHead(200,{'Content-Type':'text/html','Content-Encoding':'gzip',
    'Content-Security-Policy':"script-src 'nonce-testnonce'",'ETag':'old'});
   res.end(zlib.gzipSync('<html><body><p>Sign in</p></body></html>'));
  }
 });
 await new Promise(resolve=>origin.listen(0,'127.0.0.1',resolve));
 const port=origin.address().port;
 const reserve=http.createServer();await new Promise(resolve=>reserve.listen(0,'127.0.0.1',resolve));
 const proxyPort=reserve.address().port;await new Promise(resolve=>reserve.close(resolve));
 const child=spawn(process.execPath,[path.join(__dirname,'server.cjs')],{env:{...process.env,
  UPSTREAM_HOST:'127.0.0.1',UPSTREAM_PORT:String(port),PORT:String(proxyPort)},stdio:['ignore','pipe','pipe']});
 try{
  await new Promise((resolve,reject)=>{child.stdout.once('data',resolve);child.once('error',reject);child.once('exit',()=>reject(new Error('代理提前退出')));});
  const r=await fetch(`http://127.0.0.1:${proxyPort}/api/traces`,{headers:{Authorization:'Basic synthetic-test',Cookie:'session=synthetic'}});
  assert.deepEqual(Buffer.from(await r.arrayBuffer()),binary);
  assert.equal(r.headers.get('set-cookie'),'session=example; HttpOnly; SameSite=Lax');
  assert.equal(received.auth,'Basic synthetic-test');assert.equal(received.cookie,'session=synthetic');
  assert.equal(received.host,`127.0.0.1:${proxyPort}`);
  const html=await fetch(`http://127.0.0.1:${proxyPort}/auth/sign-in`);
  assert.match(await html.text(),/<script src="\/__langfuse_ui\/ui.js" defer nonce="testnonce"><\/script>/);
  assert.equal(html.headers.get('content-encoding'),null);assert.equal(html.headers.get('etag'),null);
  assert.equal(html.headers.get('content-security-policy'),"script-src 'nonce-testnonce'");
  assert.equal((await fetch(`http://127.0.0.1:${proxyPort}/__langfuse_ui/dictionary.json`)).status,200);
  await new Promise(resolve=>origin.close(resolve));
  assert.equal((await fetch(`http://127.0.0.1:${proxyPort}/unavailable`)).status,502);
 }finally{
  child.kill();origin.close();
 }
});
