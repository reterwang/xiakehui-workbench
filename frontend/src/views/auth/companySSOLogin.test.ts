import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'

const { descriptor } = parse(readFileSync(new URL('./Login.vue', import.meta.url), 'utf8'))
const source = ts.createSourceFile('Login.ts', descriptor.scriptSetup!.content, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
const declarations = source.statements.filter(ts.isVariableStatement).flatMap(s => [...s.declarationList.declarations])
const login = declarations.find(d => d.name.getText(source) === 'startCompanySSO')!.initializer!.getText(source)
const mount = source.statements.filter(s => ts.isExpressionStatement(s) && ts.isCallExpression(s.expression) && s.expression.expression.getText(source) === 'onMounted').at(-1) as ts.ExpressionStatement
const mounted = (mount.expression as ts.CallExpression).arguments[0]!.getText(source)

function fixture(admin = false, status = 200) {
  const ref = (value: unknown) => ({ value })
  const requests: string[] = [], redirects: string[] = [], sessions: unknown[] = []
  const context: any = {
    loading: ref(false), companySSOError: ref(''), companySSOURL: ref(''), companySSOEnabled: ref(false),
    feishuEnabled: ref(false), feishuConfigLoaded: ref(false), adminLogin: ref(false),
    route: { query: admin ? { admin: '1' } : {} }, authStore: { isLoggedIn: false },
    router: { replace: (path: string) => redirects.push(path) },
    get: async () => ({ enabled: true, login_url: 'https://sso.example/login' }),
    fetch: async (url: string) => { requests.push(url); return { status, ok: status === 200, json: async () => ({ success: status === 200, message: 'denied' }) } },
    persistLoginResponse: async (response: unknown) => { sessions.push(response) },
    window: { location: { assign: (url: string) => redirects.push(url) } },
    loadAuthConfig: () => {}, MessagePlugin: { error: () => {} }, t: (key: string) => key,
  }
  runInNewContext(ts.transpileModule(`globalThis.start = ${login}; globalThis.mount = ${mounted};`, {
    compilerOptions: { target: ts.ScriptTarget.ES2022 },
  }).outputText, context)
  return { context, requests, redirects, sessions }
}

test('退出后进入或刷新登录页不交换公司会话，主动登录才建立平台会话', async () => {
  const f = fixture()
  await f.context.mount()
  await f.context.mount()
  assert.equal(f.requests.length, 0)
  assert.equal(f.redirects.length, 0)
  assert.equal(f.sessions.length, 0)
  await f.context.start()
  assert.deepEqual(f.requests, ['/api/v1/auth/company-sso/exchange'])
  assert.equal(f.sessions.length, 1)
  assert.equal(f.context.loading.value, false)
})

test('管理员入口加载时不交换公司会话', async () => {
  const f = fixture(true)
  await f.context.mount()
  assert.equal(f.context.adminLogin.value, true)
  assert.equal(f.requests.length, 0)
})

test('公司会话过期只在主动登录后跳转统一认证', async () => {
  const f = fixture(false, 401)
  await f.context.mount()
  assert.equal(f.redirects.length, 0)
  await f.context.start()
  assert.deepEqual(f.redirects, ['https://sso.example/login'])
  assert.equal(f.sessions.length, 0)
})

test('交换失败保留登录页和重试入口，防止重复提交', async () => {
  const f = fixture(false, 403)
  await f.context.mount()
  f.context.loading.value = true
  await f.context.start()
  assert.equal(f.requests.length, 0)
  f.context.loading.value = false
  await f.context.start()
  assert.equal(f.context.companySSOError.value, 'denied')
  assert.equal(f.context.loading.value, false)
  assert.equal(f.sessions.length, 0)
  assert.equal(f.redirects.length, 0)
})
