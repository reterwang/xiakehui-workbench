import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, h, nextTick, reactive } from 'vue'
import * as permissions from '../../utils/feishuPermissions.ts'

const require = createRequire(import.meta.url)
const filename = fileURLToPath(new URL('./FeishuConnection.vue', import.meta.url))
const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
const source = compileScript(descriptor, { id: 'feishu-connection-test' }).content
  .replace('__expose();', '').replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(source, { compilerOptions: {
  module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022,
} }).outputText
const flush = async () => { await new Promise(resolve => setImmediate(resolve)); await nextTick() }

const consentID = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'

async function fixture({ url = 'https://accounts.feishu.cn/device?user_code=fixture', legacy = false,
  appMissing = false, requestID, browser = false, blocked = false, denied = false, expired = false,
}: { url?: string; legacy?: boolean; appMissing?: boolean; requestID?: string; browser?: boolean;
  blocked?: boolean; denied?: boolean; expired?: boolean } = {}) {
  const calls: string[] = []
  const timers = new Map<number, () => Promise<void>>()
  const route = reactive({ query: { authorization: requestID } })
  const popup = { location: { href: '' }, closed: false, opener: {}, close() { this.closed = true } }
  const challenge = { attempt: 'fixture-attempt', expires_in: 60, poll_after: 1,
    ...(browser ? { authorization_url: url } : { verification_url: url, user_code: 'AB-CD' }) }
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
        account_name: authorized ? '测试账号' : undefined, cli_ready: true, browser,
        scopes: complete ? ['docx:document:create', 'drive:file:read'] : [] }
    },
    async startFeishuConnection() {
      calls.push('start')
      return challenge
    },
    async getFeishuConsentRequest(id: string) {
      calls.push('get-consent')
      if (expired) throw new Error('expired')
      return { id, scope: 'docx:document:create', expires_at: '2099-01-01T00:00:00Z' }
    },
    async startFeishuConsentRequest(id: string) {
      assert.equal(id, consentID)
      calls.push('start-consent')
      return challenge
    },
    async pollFeishuConnection(attempt: string) {
      assert.equal(attempt, 'fixture-attempt'); calls.push('poll')
      if (denied) return { state: 'denied' }
      authorized = true; complete = true
      return { state: 'authorized' }
    },
    async disconnectFeishuConnection() { authorized = false; complete = false; disconnected = true },
    async listFeishuFiles() { return { files: [] } },
  }
  const module = { exports: {} as any }
  runInNewContext(compiled, { module, exports: module.exports, require: (id: string) => {
    if (id === '@/api/feishu') return api
    if (id === '@/utils/feishuPermissions') return permissions
    if (id === 'vue-router') return { useRoute: () => route }
    if (id === 'vue-i18n') return { useI18n: () => ({ t: (key: string) => key }) }
    return require(id)
  }, AbortController, URL, Date, Math, console,
  setTimeout: (callback: () => Promise<void>) => { timers.set(++timer, callback); return timer },
  clearTimeout: (id: number) => timers.delete(id),
  window: { open: () => blocked ? null : popup },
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
  return { get vm() { return vm }, calls, timers, route, popup, unmount: () => app.unmount(),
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
  const f = await fixture({ legacy: true })
  assert.equal(f.vm.status.authorized, true)
  assert.equal(f.vm.confirmedScopeCount, 0)
  assert.equal(f.vm.permissionGroups[0].entries[0].state, 'personal')
  assert.equal(f.vm.canStartAll, true)
  f.unmount()
})

test('personal consent cannot mark missing application document scopes as complete', async () => {
  const f = await fixture({ legacy: true, appMissing: true })
  await f.vm.connect()
  await [...f.timers.values()][0]()
  assert.equal(f.vm.status.authorization_complete, false)
  assert.equal(f.vm.permissionGroups[1].entries[1].state, 'application')
  assert.equal(f.vm.confirmedScopeCount, 2)
  assert.equal(f.vm.scopeCount, 3)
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
  const f = await fixture({ url: 'https://outside.example/authorize' })
  await f.vm.connect()
  assert.equal(f.vm.challenge, null)
  assert.equal(f.timers.size, 0)
  assert.equal(f.vm.permissionError, 'feishuConnection.failed')
  f.unmount()
})

test('a deep link shows one requested scope without starting OAuth until clicked', async () => {
  const f = await fixture({ requestID: consentID, legacy: true })
  assert.deepEqual(f.calls, ['get-consent', 'status'])
  assert.equal(f.vm.requestState, 'ready')
  assert.equal(f.vm.consentRequest.scope, 'docx:document:create')
  assert.equal(f.vm.canStartAll, false)
  await f.vm.connect(consentID)
  assert.equal(f.vm.requestState, 'started')
  await [...f.timers.values()][0]()
  assert.equal(f.vm.requestState, 'complete')
  assert.equal(f.vm.confirmedScopeCount, 2)
  assert.deepEqual(f.calls, ['get-consent', 'status', 'start-consent', 'poll', 'status'])
  f.unmount()
})

test('browser denial keeps the previous connection', async () => {
  const url = 'https://accounts.feishu.cn/open-apis/authen/v1/authorize'
  const f = await fixture({ requestID: consentID, legacy: true, browser: true, denied: true, url })
  await f.vm.connect(consentID)
  assert.equal(f.popup.location.href, url)
  await [...f.timers.values()][0]()
  assert.equal(f.popup.closed, true)
  assert.equal(f.vm.requestState, 'error')
  assert.equal(f.vm.requestError, 'feishuConnection.denied')
  assert.equal(f.vm.status.authorized, true)
  assert.equal(f.vm.confirmedScopeCount, 0)
  f.unmount()
})

test('a blocked popup does not consume the authorization link', async () => {
  const f = await fixture({ requestID: consentID, browser: true, blocked: true })
  await f.vm.connect(consentID)
  assert.equal(f.vm.requestState, 'ready')
  assert.equal(f.vm.requestError, 'feishuConnection.popupBlocked')
  assert.deepEqual(f.calls, ['get-consent', 'status'])
  f.unmount()
})

test('expired and malformed deep links never start consent', async () => {
  const f = await fixture({ requestID: consentID, expired: true })
  assert.equal(f.vm.requestState, 'error')
  assert.equal(f.vm.requestError, 'feishuConnection.requestInvalid')
  f.route.query.authorization = 'malformed-id'
  await flush()
  assert.deepEqual(f.calls, ['get-consent', 'status'])
  f.unmount()
})
