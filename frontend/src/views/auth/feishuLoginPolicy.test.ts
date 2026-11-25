import test from 'node:test'
import assert from 'node:assert/strict'
import { feishuQRCodeURLs, feishuScanTarget } from './feishuLoginPolicy'

const origin = 'https://passport.feishu.cn'
const authorizationURL = `${origin}/suite/passport/oauth/authorize?client_id=app&state=bound&response_type=code`
const qrURL = `${origin}/suite/passport/sso/qr?goto=${encodeURIComponent(authorizationURL)}&sdk_version=1.0.3`

test('official QR target preserves the browser-bound authorization URL', () => {
  assert.deepEqual(feishuQRCodeURLs(authorizationURL, qrURL), { authorizationURL, qrURL })
  for (const invalid of [
    qrURL.replace('passport.feishu.cn/', 'passport.feishu.cn.evil.example/'),
    `${origin}/other?goto=${encodeURIComponent(authorizationURL)}`,
    `${origin}/suite/passport/sso/qr?goto=${encodeURIComponent(authorizationURL.replace('bound', 'other'))}`,
    qrURL.replace('https://passport', 'https://attacker@passport'),
  ]) assert.equal(feishuQRCodeURLs(authorizationURL, invalid), null)
  assert.equal(feishuQRCodeURLs(authorizationURL.replace('bound', ''), qrURL), null)
  assert.equal(feishuQRCodeURLs('javascript:alert(1)', qrURL), null)
})

test('only the exact Feishu origin and QR message may complete a scan', () => {
  const message = { source: 'qrcode', tmp_code: 'temporary&code=value' }
  for (const invalidOrigin of ['https://passport.feishu.cn.evil.example', 'https://evil.feishu.cn', 'http://passport.feishu.cn', 'https://accounts.feishu.cn', 'null']) {
    assert.equal(feishuScanTarget(invalidOrigin, message, authorizationURL), null)
  }
  for (const data of [{ tmp_code: 'x' }, { source: 'qrcode', tmp_code: '' }, { source: 'qrcode', tmp_code: 1 }, null]) {
    assert.equal(feishuScanTarget(origin, data, authorizationURL), null)
  }
  assert.equal(feishuScanTarget(origin, message, 'https://evil.example/authorize'), null)
  assert.equal(feishuScanTarget(origin, message, `${origin}/other`), null)
  const target = new URL(feishuScanTarget(origin, message, authorizationURL)!)
  assert.equal(target.searchParams.get('state'), 'bound')
  assert.equal(target.searchParams.get('tmp_code'), message.tmp_code)
})
