import test from 'node:test'
import assert from 'node:assert/strict'
import { feishuScanTarget } from './feishuLoginPolicy'

const authorizationURL = 'https://passport.feishu.cn/suite/passport/oauth/authorize?client_id=app&state=bound'
test('only the exact Feishu origin and QR message may complete a scan', () => {
  const message = { source: 'qrcode', tmp_code: 'temporary&code=value' }
  for (const origin of ['https://passport.feishu.cn.evil.example', 'https://evil.feishu.cn', 'http://passport.feishu.cn', 'null']) {
    assert.equal(feishuScanTarget(origin, message, authorizationURL), null)
  }
  assert.equal(feishuScanTarget('https://passport.feishu.cn', { tmp_code: 'x' }, authorizationURL), null)
  assert.equal(feishuScanTarget('https://passport.feishu.cn', message, 'https://evil.example/authorize'), null)
  const target = new URL(feishuScanTarget('https://passport.feishu.cn', message, authorizationURL)!)
  assert.equal(target.searchParams.get('state'), 'bound')
  assert.equal(target.searchParams.get('tmp_code'), message.tmp_code)
})
