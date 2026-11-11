import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { companySignIn, REQUIRE_SCAN_KEY, SSO_ATTEMPT_KEY } from './companySignIn'

function fixture(status = 200) {
  const localMap = new Map<string, string>(), sessionMap = new Map<string, string>()
  const storage = (map: Map<string, string>) => ({getItem: (k: string) => map.get(k) ?? null, setItem: (k: string, v: string) => {map.set(k, v)}, removeItem: (k: string) => {map.delete(k)}})
  const calls: string[] = [], urls: string[] = []
  const deps = {
    config: async () => ({enabled: true, login_url: 'https://zzsso.zhuanspirit.com/login?targetHost=kb.example.com'}),
    restore: async () => false,
    exchange: async () => {calls.push('exchange'); return {status, ok: status === 200, json: async () => ({success: status === 200})}},
    accept: async () => {calls.push('accept')}, enter: () => {calls.push('enter')}, password: () => {calls.push('password')},
    redirect: (url: string) => {urls.push(url)}, local: storage(localMap), session: storage(sessionMap),
    origin: 'https://kb.example.com', state: null as string | null, nonce: () => 'new-attempt', now: () => 1000
  }
  return {deps, calls, urls}
}

test('normal entry reuses corporate session and enters workspace without a second click', async () => {
  const f = fixture(); await companySignIn(f.deps)
  assert.deepEqual(f.calls, ['exchange', 'accept', 'enter']); assert.equal(f.urls.length, 0)
})
test('explicit logout requires QR page even when the corporate cookie would still be valid', async () => {
  const f = fixture(); f.deps.local.setItem(REQUIRE_SCAN_KEY, 'true')
  await companySignIn(f.deps)
  assert.deepEqual(f.calls, []); assert.equal(f.urls.length, 1)
  assert.equal(new URL(f.urls[0]!).searchParams.get('urlParam'), '/redirect?redirect=https://kb.example.com%2Fsso%3Fstate%3Dnew-attempt')
})
test('missing corporate session opens QR; successful matching callback enters directly', async () => {
  const f = fixture(401); await companySignIn(f.deps)
  assert.deepEqual(f.calls, ['exchange']); assert.equal(f.urls.length, 1)
  f.deps.state = 'new-attempt'
  f.deps.exchange = async () => {f.calls.push('exchange'); return {status: 200, ok: true, json: async () => ({success: true})}}
  await companySignIn(f.deps)
  assert.deepEqual(f.calls, ['exchange', 'exchange', 'accept', 'enter'])
  assert.equal(f.deps.local.getItem(REQUIRE_SCAN_KEY), null); assert.equal(f.deps.session.getItem(SSO_ATTEMPT_KEY), null)
})
test('invalid or expired callback never exchanges an old corporate session', async () => {
  for (const at of [0, -700_000]) {
    const f = fixture(); f.deps.state = 'unexpected'
    f.deps.session.setItem(SSO_ATTEMPT_KEY, JSON.stringify({state: at === 0 ? 'other' : 'unexpected', at}))
    await assert.rejects(companySignIn(f.deps), /过期/); assert.deepEqual(f.calls, [])
  }
})
test('failed callback offers retry without an automatic redirect loop', async () => {
  const f = fixture(401); f.deps.state = 'new-attempt'
  f.deps.session.setItem(SSO_ATTEMPT_KEY, JSON.stringify({state: 'new-attempt', at: 1000}))
  await assert.rejects(companySignIn(f.deps), /认证未完成/); assert.equal(f.urls.length, 0)
  await companySignIn(f.deps, true); assert.equal(f.urls.length, 1)
})
test('configuration disabled falls back to password; valid platform session is reused', async () => {
  const f = fixture(); f.deps.config = async () => ({enabled: false, login_url: ''})
  await companySignIn(f.deps); assert.deepEqual(f.calls, ['password'])
  const g = fixture(); g.deps.restore = async () => true
  await companySignIn(g.deps); assert.deepEqual(g.calls, ['enter'])
})
test('failed platform persistence keeps scan requirement', async () => {
  const f = fixture(); f.deps.local.setItem(REQUIRE_SCAN_KEY, 'true'); f.deps.state = 'new-attempt'
  f.deps.session.setItem(SSO_ATTEMPT_KEY, JSON.stringify({state: 'new-attempt', at: 1000}))
  f.deps.accept = async () => {throw new Error('platform unavailable')}
  await assert.rejects(companySignIn(f.deps), /unavailable/)
  assert.equal(f.deps.local.getItem(REQUIRE_SCAN_KEY), 'true'); assert.ok(!f.calls.includes('enter'))
})
test('password entry renders baseline form and registration without starting company login', () => {
  const login = readFileSync(new URL('./Login.vue', import.meta.url), 'utf8')
  assert.ok(!login.includes('/api/v1/auth/company-sso'))
  assert.ok(login.includes(`<h2 class="form-title">{{ $t('auth.login') }}</h2>`))
  assert.ok(login.includes('class="register-cta" v-if="registrationEnabled"'))
  const logout = readFileSync(new URL('../../api/auth/index.ts', import.meta.url), 'utf8')
  assert.ok(logout.includes("localStorage.setItem('weknora_require_scan', 'true')"))
})
