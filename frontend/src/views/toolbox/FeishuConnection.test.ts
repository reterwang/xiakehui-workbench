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
  appMissing = false, requestID, browser = false, blocked = false, denied = false, expired = false, batched = false, expiredBinding = false,
}: { url?: string; legacy?: boolean; appMissing?: boolean; requestID?: string; browser?: boolean;
  blocked?: boolean; denied?: boolean; expired?: boolean; batched?: boolean; expiredBinding?: boolean } = {}) {
  const calls: string[] = []
  const selections: { mode: string; scopes?: string[] }[] = []
  const documents = ['docx:document:create', 'drive:file:read']
  const available = [...documents, 'im:message:read', 'calendar:calendar:read']
  const timers = new Map<number, () => Promise<void>>()
  const route = reactive({ query: { authorization: requestID } })
  const popup = { location: { href: '' }, closed: false, opener: {}, close() { this.closed = true } }
  const challenge = { attempt: 'fixture-attempt', expires_in: 60, poll_after: 1,
    ...(browser ? { authorization_url: url } : { verification_url: url, user_code: 'AB-CD' }) }
  let authorized = legacy
  let granted: string[] = []
  let requested: string[] = []
  let timer = 0
  let disconnected = false
  let lastSignal: AbortSignal | undefined
  const api = {
    async getFeishuConnection(signal: AbortSignal) {
      lastSignal = signal; calls.push('status')
      const missing = documents.filter(scope => !granted.includes(scope))
      return { enabled: true, authorized, authorization_complete: !missing.length && !appMissing,
        available_user_scopes: available,
        required_scopes: [...documents, ...(appMissing ? ['drive:file:upload', 'wiki:node:read'] : [])],
        missing_scopes: missing,
        application_missing_scopes: appMissing ? ['drive:file:upload'] : [],
        account_name: authorized || (expiredBinding && !disconnected) ? '测试账号' : undefined, cli_ready: true, browser,
        scopes: granted }
    },
    async startFeishuConnection(selection: { mode: string; scopes?: string[] }) {
      calls.push('start')
      selections.push({ ...selection, ...(selection.scopes ? { scopes: [...selection.scopes] } : {}) })
      requested = selection.mode === 'all' ? available : selection.scopes ?? []
      if (batched && requested.length > 1) {
        const remaining = requested.slice(1)
        requested = requested.slice(0, 1)
        return { ...challenge, remaining_scopes: remaining }
      }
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
      requested = documents
      return challenge
    },
    async pollFeishuConnection(attempt: string) {
      assert.equal(attempt, 'fixture-attempt'); calls.push('poll')
      if (denied) return { state: 'denied' }
      authorized = true; granted = [...new Set([...granted, ...requested])]
      return { state: 'authorized' }
    },
    async disconnectFeishuConnection() { authorized = false; granted = []; disconnected = true },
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
  return { get vm() { return vm }, calls, selections, timers, route, popup, unmount: () => app.unmount(),
    get signal() { return lastSignal }, get disconnected() { return disconnected } }
}

test('personal connection completes QR consent and refreshes the shared grant', async () => {
  const f = await fixture()
  assert.equal(f.vm.status.authorized, false)
  await f.vm.connect({ mode: 'all' })
  assert.equal(f.vm.challenge.user_code, 'AB-CD')
  await [...f.timers.values()][0]()
  assert.equal(f.vm.status.authorized, true)
  assert.equal(f.vm.status.authorization_complete, true)
  assert.equal(f.vm.confirmedScopeCount, 4)
  assert.equal(f.vm.status.account_name, '测试账号')
  assert.equal(f.vm.challenge, null)
  assert.deepEqual(f.calls, ['status', 'start', 'poll', 'status'])
  assert.deepEqual(f.selections, [{ mode: 'all' }])
  await f.vm.disconnect()
  assert.equal(f.disconnected, true)
  assert.equal(f.vm.status.authorized, false)
  f.unmount()
})

test('an expired binding can be disconnected before selecting another account', async () => {
  const f = await fixture({ expiredBinding: true })
  assert.equal(f.vm.status.authorized, false)
  assert.equal(f.vm.canDisconnect, true)
  await f.vm.disconnect()
  assert.equal(f.vm.status.account_name, undefined)
  assert.equal(f.vm.canDisconnect, false)
  f.unmount()
})

test('a legacy connected grant is not presented as full document consent', async () => {
  const f = await fixture({ legacy: true })
  assert.equal(f.vm.status.authorized, true)
  assert.equal(f.vm.confirmedScopeCount, 0)
  assert.equal(f.vm.permissionGroups[0].entries[0].state, 'unverified')
  assert.equal(f.vm.selectableScopes.size, 0)
  assert.equal(f.vm.canUsePermissionActions, true)
  f.unmount()
})

test('personal consent cannot mark missing application document scopes as complete', async () => {
  const f = await fixture({ legacy: true, appMissing: true })
  await f.vm.connect({ mode: 'all' })
  await [...f.timers.values()][0]()
  assert.equal(f.vm.status.authorization_complete, false)
  assert.equal(f.vm.permissionGroups[1].entries[1].state, 'application')
  assert.equal(f.vm.confirmedScopeCount, 4)
  assert.equal(f.vm.scopeCount, 6)
  f.unmount()
})

test('selective consent requests only checked pending scopes and refresh removes granted selections', async () => {
  const f = await fixture({ appMissing: true })
  await f.vm.authorizeSelected()
  assert.deepEqual(f.selections, [])
  assert.equal(f.vm.selectableScopes.has('wiki:node:read'), false)
  assert.equal(f.vm.selectableScopes.has('drive:file:upload'), false)
  f.vm.selectedScopes = ['im:message:read', 'calendar:calendar:read', 'drive:file:upload']
  await f.vm.authorizeSelected()
  assert.deepEqual(f.selections, [{ mode: 'selected', scopes: ['im:message:read', 'calendar:calendar:read'] }])
  await [...f.timers.values()][0]()
  assert.deepEqual([...f.vm.selectedScopes], [])
  assert.equal(f.vm.selectableScopes.has('im:message:read'), false)
  assert.equal(f.vm.selectableScopes.has('docx:document:create'), true)
  assert.equal(f.vm.confirmedScopeCount, 2)
  f.unmount()
})

test('browser consent keeps only remaining selected scopes for the next explicit confirmation', async () => {
  const f = await fixture({ browser: true, batched: true })
  f.vm.selectedScopes = ['im:message:read', 'calendar:calendar:read']
  await f.vm.authorizeSelected()
  await [...f.timers.values()][0]()
  assert.deepEqual([...f.vm.selectedScopes], ['calendar:calendar:read'])
  assert.equal(f.vm.continueMode, 'selected')
  assert.equal(f.selections.length, 1)
  f.popup.closed = false
  await f.vm.authorizeSelected()
  await [...f.timers.values()][0]()
  assert.deepEqual(f.selections[1], { mode: 'selected', scopes: ['calendar:calendar:read'] })
  assert.equal(f.vm.continueMode, '')
  assert.equal(f.vm.confirmedScopeCount, 2)
  f.unmount()
})

test('workspace/account unmount cancels the old authorization timer and requests', async () => {
  const f = await fixture()
  await f.vm.connect({ mode: 'all' })
  assert.equal(f.timers.size, 1)
  f.unmount()
  assert.equal(f.timers.size, 0)
  assert.equal(f.signal?.aborted, true)
  assert.equal(f.calls.includes('poll'), false)
})

test('an untrusted authorization URL cannot be rendered as a QR or opened', async () => {
  const f = await fixture({ url: 'https://outside.example/authorize' })
  await f.vm.connect({ mode: 'all' })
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
  assert.equal(f.vm.canUsePermissionActions, false)
  await f.vm.connect({ requestID: consentID })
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
  await f.vm.connect({ requestID: consentID })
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
  await f.vm.connect({ requestID: consentID })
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
