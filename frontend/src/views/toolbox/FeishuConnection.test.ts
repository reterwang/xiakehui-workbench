import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, h, nextTick } from 'vue'

const require = createRequire(import.meta.url)
const filename = fileURLToPath(new URL('./FeishuConnection.vue', import.meta.url))
const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
const source = compileScript(descriptor, { id: 'feishu-connection-test' }).content
  .replace('__expose();', '').replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(source, { compilerOptions: {
  module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022,
} }).outputText
const flush = async () => { await new Promise(resolve => setImmediate(resolve)); await nextTick() }

async function fixture(url = 'https://accounts.feishu.cn/device?user_code=fixture', legacy = false, appMissing = false) {
  const calls: string[] = []
  const timers = new Map<number, () => Promise<void>>()
  let authorized = legacy
  let complete = false
  let timer = 0
  let disconnected = false
  let lastSignal: AbortSignal | undefined
  const api = {
    async getFeishuConnection(signal: AbortSignal) {
      lastSignal = signal; calls.push('status')
      return { enabled: true, authorized, authorization_complete: complete && !appMissing,
        required_scopes: ['docx:document:create', 'drive:file:read', ...(appMissing ? ['drive:file:upload'] : [])],
        missing_scopes: complete ? [] : ['docx:document:create', 'drive:file:read'],
        application_missing_scopes: appMissing ? ['drive:file:upload'] : [],
        account_name: authorized ? '测试账号' : undefined, cli_ready: true, browser: false, scopes: [] }
    },
    async startFeishuConnection() {
      calls.push('start')
      return { attempt: 'fixture-attempt', verification_url: url, user_code: 'AB-CD', expires_in: 60, poll_after: 1 }
    },
    async pollFeishuConnection(attempt: string) {
      assert.equal(attempt, 'fixture-attempt'); calls.push('poll'); authorized = true; complete = true
      return { state: 'authorized' }
    },
    async disconnectFeishuConnection() { authorized = false; complete = false; disconnected = true },
    async listFeishuFiles() { return { files: [] } },
  }
  const module = { exports: {} as any }
  runInNewContext(compiled, { module, exports: module.exports, require: (id: string) => {
    if (id === '@/api/feishu') return api
    if (id === 'vue-i18n') return { useI18n: () => ({ t: (key: string) => key }) }
    return require(id)
  }, AbortController, URL, Date, Math, console,
  setTimeout: (callback: () => Promise<void>) => { timers.set(++timer, callback); return timer },
  clearTimeout: (id: number) => timers.delete(id),
  window: { open: () => null },
  })
  const component = module.exports.default
  component.render = () => null
  const renderer = createRenderer<any, any>({
    patchProp() {}, insert() {}, remove() {}, createElement: () => ({}), createText: () => ({}),
    createComment: () => ({}), setText() {}, setElementText() {}, parentNode: () => null, nextSibling: () => null,
  })
  let vm: any
  const app = renderer.createApp({ render: () => h(component, { ref: (value: unknown) => { vm = value } }) })
  app.mount({}); await flush()
  return { get vm() { return vm }, calls, timers, unmount: () => app.unmount(),
    get signal() { return lastSignal }, get disconnected() { return disconnected } }
}

test('personal connection completes QR consent and refreshes the shared grant', async () => {
  const f = await fixture()
  assert.equal(f.vm.status.authorized, false)
  await f.vm.connect()
  assert.equal(f.vm.challenge.user_code, 'AB-CD')
  await [...f.timers.values()][0]()
  assert.equal(f.vm.status.authorized, true)
  assert.equal(f.vm.status.authorization_complete, true)
  assert.equal(f.vm.confirmedScopeCount, 2)
  assert.equal(f.vm.status.account_name, '测试账号')
  assert.equal(f.vm.challenge, null)
  assert.deepEqual(f.calls, ['status', 'start', 'poll', 'status'])
  await f.vm.disconnect()
  assert.equal(f.disconnected, true)
  assert.equal(f.vm.status.authorized, false)
  f.unmount()
})

test('a legacy connected grant is not presented as full document consent', async () => {
  const f = await fixture(undefined, true)
  assert.equal(f.vm.status.authorized, true)
  assert.equal(f.vm.connectionTheme, 'warning')
  assert.equal(f.vm.connectionLabel, 'feishuConnection.partialConnected')
  assert.equal(f.vm.confirmedScopeCount, 0)
  await f.vm.connect()
  await [...f.timers.values()][0]()
  assert.equal(f.vm.connectionTheme, 'success')
  assert.equal(f.vm.connectionLabel, 'feishuConnection.fullConnected')
  f.unmount()
})

test('personal consent cannot mark missing application document scopes as complete', async () => {
  const f = await fixture(undefined, true, true)
  assert.equal(f.vm.connectionLabel, 'feishuConnection.appLimited')
  await f.vm.connect()
  await [...f.timers.values()][0]()
  assert.equal(f.vm.connectionTheme, 'warning')
  assert.equal(f.vm.connectionLabel, 'feishuConnection.appLimited')
  assert.equal(f.vm.confirmedScopeCount, 2)
  f.unmount()
})

test('workspace/account unmount cancels the old authorization timer and requests', async () => {
  const f = await fixture()
  await f.vm.connect()
  assert.equal(f.timers.size, 1)
  f.unmount()
  assert.equal(f.timers.size, 0)
  assert.equal(f.signal?.aborted, true)
  assert.equal(f.calls.includes('poll'), false)
})

test('an untrusted authorization URL cannot be rendered as a QR or opened', async () => {
  const f = await fixture('https://outside.example/authorize')
  await f.vm.connect()
  assert.equal(f.vm.challenge, null)
  assert.equal(f.timers.size, 0)
  assert.equal(f.vm.error, 'feishuConnection.failed')
  f.unmount()
})
