import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import ts from 'typescript'
import * as policy from './feishuLoginPolicy'

const { descriptor } = parse(readFileSync(new URL('./FeishuLogin.vue', import.meta.url), 'utf8'))
const script = compileScript(descriptor, { id: 'feishu-login-test' }).content
const authURL = 'https://passport.feishu.cn/suite/passport/oauth/authorize?client_id=app&state=browser-bound&response_type=code'
const response = { authorization_url: authURL, qr_url: `https://passport.feishu.cn/suite/passport/sso/qr?goto=${encodeURIComponent(authURL)}&sdk_version=1.0.3` }
const flush = () => new Promise(resolve => setImmediate(resolve))

async function fixture(getURL = async () => response) {
  let mounted!: () => void
  let unmounted!: () => void
  let timer: (() => void) | undefined
  let onMessage: ((event: unknown) => void) | undefined
  const redirects: string[] = []
  const exports: any = {}
  runInNewContext(ts.transpileModule(script, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText, {
    exports, URL,
    setTimeout: (callback: () => void) => { timer = callback; return 1 },
    clearTimeout: () => { timer = undefined },
    window: {
      location: { assign: (url: string) => redirects.push(url) },
      addEventListener: (_type: string, listener: (event: unknown) => void) => { onMessage = listener },
      removeEventListener: () => { onMessage = undefined },
    },
    require(name: string) {
      const dependencies: Record<string, unknown> = {
        vue: { ...vue, onMounted: (fn: () => void) => { mounted = fn }, onBeforeUnmount: (fn: () => void) => { unmounted = fn } },
        'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
        '@/utils/request': { get: getURL }, './feishuLoginPolicy': policy,
      }
      assert.ok(name in dependencies, `Unexpected dependency: ${name}`)
      return dependencies[name]
    },
  })
  const state = exports.default.setup({}, { expose() {} })
  const frame = vue.markRaw({})
  state.qrFrame.value = { contentWindow: frame }
  mounted()
  await flush()
  return { state, frame, redirects, expire: () => timer?.(), close: () => unmounted(),
    scan: (source = frame) => onMessage?.({ source, origin: 'https://passport.feishu.cn', data: { source: 'qrcode', tmp_code: 'scan-code' } }) }
}

test('QR component accepts only its own frame and ignores expired scans', async () => {
  const f = await fixture()
  try {
    assert.equal(f.state.qrURL.value, response.qr_url)
    f.scan({})
    assert.equal(f.redirects.length, 0)
    f.scan()
    assert.equal(new URL(f.redirects[0]!).searchParams.get('tmp_code'), 'scan-code')
    f.expire()
    assert.equal(f.state.expired.value, true)
    f.scan()
    assert.equal(f.redirects.length, 1)
    await f.state.loadQRCode()
    assert.equal(f.state.expired.value, false)
    assert.equal(f.state.qrURL.value, response.qr_url)
  } finally { f.close() }
})

test('QR load failure offers a retry and disposal ignores late responses', async () => {
  let fail = true
  const f = await fixture(async () => { if (fail) throw new Error('unavailable'); return response })
  assert.equal(f.state.error.value, 'auth.feishu.loadError')
  fail = false
  await f.state.loadQRCode()
  assert.equal(f.state.error.value, '')
  assert.equal(f.state.qrURL.value, response.qr_url)
  f.close()

  let finish!: (value: typeof response) => void
  const late = await fixture(() => new Promise(resolve => { finish = resolve }))
  late.close()
  finish(response)
  await flush()
  assert.equal(late.state.qrURL.value, '')
  late.scan()
  assert.equal(late.redirects.length, 0)
})
