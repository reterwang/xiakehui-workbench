// 中文代理思路参考 vendor/NOTICE.md；实现仅注入界面脚本，API 原样流式转发。
const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');
const zlib = require('node:zlib');
const ROOT = __dirname;
const upstreamHost = process.env.UPSTREAM_HOST || 'weknora-observe-web';
const upstreamPort = Number(process.env.UPSTREAM_PORT || 3000);
const limit = 16 * 1024 * 1024;
const assets = new Map([
  ['/__langfuse_ui/ui.js', ['ui.js', 'text/javascript; charset=utf-8']],
  ['/__langfuse_ui/dictionary.json', ['vendor/dictionary.json', 'application/json; charset=utf-8']],
]);

function inject(body, csp) {
  const nonce = (csp.match(/'nonce-([^']+)'/) || body.match(/<script[^>]+nonce="([^"]+)"/i) || [])[1];
  // 若站点明确限制脚本且没有可复用 nonce，不削弱 CSP，保留原页面。
  if (csp.includes('script-src') && !nonce && !/'self'/.test(csp)) return body;
  const tag = `<script src="/__langfuse_ui/ui.js" defer${nonce ? ` nonce="${nonce.replace(/["<>]/g, '')}"` : ''}></script>`;
  return body.replace(/<\/body>/i, tag + '</body>');
}

const server = http.createServer((req, res) => {
  const pathname = new URL(req.url, 'http://localhost').pathname;
  if (assets.has(pathname)) {
    if (req.method !== 'GET' && req.method !== 'HEAD') { res.writeHead(405); res.end(); return; }
    const [file, type] = assets.get(pathname);
    res.writeHead(200, {'Content-Type': type, 'Cache-Control': 'no-cache', 'X-Content-Type-Options': 'nosniff'});
    res.end(req.method === 'HEAD' ? undefined : fs.readFileSync(path.join(ROOT, file)));
    return;
  }
  if (pathname === '/__langfuse_ui/health') {
    res.writeHead(200, {'Content-Type': 'application/json'}); res.end('{"status":"ok"}'); return;
  }
  const headers = {...req.headers, 'accept-encoding': 'identity'};
  // 固定部署在 HTTP 内网入口，保留外部 host，避免登录回调和 Cookie 路径变化。
  headers['x-forwarded-host'] = req.headers.host;
  headers['x-forwarded-proto'] = 'http';
  headers['x-forwarded-for'] = req.socket.remoteAddress;
  const upstream = http.request({hostname: upstreamHost, port: upstreamPort, path: req.url,
    method: req.method, headers}, response => {
    const responseHeaders = {...response.headers};
    const html = req.method !== 'HEAD' && response.statusCode === 200 &&
      String(responseHeaders['content-type']).includes('text/html') &&
      !pathname.startsWith('/api/') && !pathname.startsWith('/_next/');
    if (!html) { res.writeHead(response.statusCode, responseHeaders); response.pipe(res); return; }
    const chunks = []; let size = 0;
    response.on('data', chunk => {
      size += chunk.length;
      if (size > limit) { upstream.destroy(new Error('HTML exceeds proxy limit')); return; }
      chunks.push(chunk);
    });
    response.on('end', () => {
      try {
        let body = Buffer.concat(chunks);
        const encoding = responseHeaders['content-encoding'];
        if (encoding === 'gzip') body = zlib.gunzipSync(body, {maxOutputLength: limit});
        else if (encoding === 'br') body = zlib.brotliDecompressSync(body, {maxOutputLength: limit});
        else if (encoding === 'deflate') body = zlib.inflateSync(body, {maxOutputLength: limit});
        else if (encoding && encoding !== 'identity') throw new Error('Unsupported content encoding');
        body = Buffer.from(inject(body.toString('utf8'), String(responseHeaders['content-security-policy'] || '')));
        for (const key of ['content-encoding', 'content-length', 'transfer-encoding', 'etag', 'content-md5']) delete responseHeaders[key];
        responseHeaders['content-length'] = body.length;
        responseHeaders['cache-control'] = 'private, no-store';
        res.writeHead(response.statusCode, responseHeaders); res.end(body);
      } catch { if (!res.headersSent) res.writeHead(502); res.end('Unable to render Langfuse UI'); }
    });
    response.on('error', () => res.destroy());
  });
  upstream.setTimeout(300000, () => upstream.destroy(new Error('Upstream timeout')));
  upstream.on('error', () => {
    if (!res.headersSent) res.writeHead(502, {'Content-Type': 'text/plain; charset=utf-8'});
    res.end('Langfuse 暂时不可用，请稍后重试。');
  });
  req.on('aborted', () => upstream.destroy());
  res.on('close', () => { if (!res.writableEnded) upstream.destroy(); });
  req.pipe(upstream);
});
server.requestTimeout = 300000;
server.listen(Number(process.env.PORT || 3000), '0.0.0.0', () => console.log('Langfuse language proxy ready'));
