import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import { runInNewContext } from 'node:vm'
import * as vue from 'vue'
import { createPinia, defineStore } from 'pinia'
import ts from 'typescript'
import { fixture, flush } from '../../test-utils/vueFixture'
import { createSequencedRefresh } from '../../stores/sequencedRefresh'

function setup(t: TestContext) {
  const storage = new Map<string, string>()
  const f = fixture(t, {
    getItem: key => storage.get(key) ?? null,
    setItem: (key, value) => { storage.set(key, value) },
    removeItem: key => { storage.delete(key) },
  })
  const authModule = f.evaluate(readFileSync(new URL('../../stores/auth.ts', import.meta.url), 'utf8'), {
    vue, pinia: { defineStore },
    '@/api/auth': {}, '@/i18n': {}, '@/api/agent': {},
    '@/composables/useFont': {}, '@/composables/useTheme': {}, '@/composables/preferenceStorage': {},
    '@/stores/chatResources': {}, '@/stores/editorResources': {}, '@/stores/organization': {},
    '@/stores/sequencedRefresh': { createSequencedRefresh },
  })
  const auth = authModule.useAuthStore(createPinia())
  auth.user = { id: 'operator', tenant_id: 1, is_system_admin: true }
  auth.tenant = { id: '1', name: '个人空间' }
  auth.memberships = [{ tenant_id: 1, tenant_name: '个人空间', role: 'owner' }]
  const events: any[] = []
  let detail: () => Promise<any> = async () => ({ data: { id: 'kb-42', tenant_id: 42 } })
  let persist: () => Promise<void> = async () => {}
  const navigation = f.evaluate(readFileSync(new URL('../../utils/tenantSwitch.ts', import.meta.url), 'utf8'), {
    '@/api/auth': {},
  })
  const { vm } = f.component(new URL('./PlatformManagement.vue', import.meta.url), {
    'vue-router': { useRoute: () => ({ query: { target_tenant: 'old' } }), useRouter: () => ({}) },
    'tdesign-vue-next': { MessagePlugin: { error: (message: string) => events.push(['error', message]) } },
    '@/utils/request': { get: async (url: string) => {
      if (url.includes('/knowledge-bases/')) { events.push(['verify', url]); return detail() }
      if (url.includes('/tenants?')) return { data: [{ id: 42, name: '团队空间' }, { id: 1, name: '个人空间' }], total: 2 }
      return { data: [], total: 0 }
    } },
    '@/utils/api-base': {},
    '@/stores/auth': { useAuthStore: () => auth },
    '@/stores/ui': { useUIStore: () => ({ closeSettings: () => events.push(['close']) }) },
    '@/composables/useRoleLabel': { useRoleLabel: () => ({ formatRole: (role: string) => role }) },
    '@/utils/tenantSwitch': {
      persistLastActiveTenantPreference: (id: number) => { events.push(['persist', id]); return persist() },
      stashTenantSwitchToast: (value: any) => events.push(['toast', value.name, value.roleEnum]),
      navigateAfterTenantSwitch: (id: string) => events.push(['navigate', navigation.tenantSwitchTargetPath('/platform/settings?target_tenant=old', id)]),
    },
  })
  return { auth, vm, events, storage, navigation,
    detail: (fn: typeof detail) => { detail = fn },
    persist: (fn: typeof persist) => { persist = fn },
  }
}

const target = { id: 'kb-42', tenant_id: 42, platformRowKey: '42:kb-42' }

test('platform switch verifies ownership, changes the real active space and opens its document page', async t => {
  const { auth, vm, events, storage } = setup(t)
  await flush()
  await vm.switchToKnowledgeBase(target)
  assert.equal(auth.effectiveTenantId, 42)
  assert.equal(auth.currentTenantRole, 'admin')
  assert.equal(storage.get('weknora_selected_tenant_id'), '42')
  assert.equal(storage.get('weknora_selected_tenant_name'), '团队空间')
  assert.deepEqual(events, [
    ['verify', '/api/v1/system/admin/platform/tenants/42/knowledge-bases/kb-42'],
    ['persist', 42], ['toast', '团队空间', 'admin'], ['close'],
    ['navigate', '/platform/knowledge-bases/kb-42'],
  ])
  assert.equal(auth.memberships.length, 1)
})

test('missing, moved or inaccessible knowledge bases leave the current space unchanged', async t => {
  const h = setup(t)
  await flush()
  for (const response of [{ data: { id: 'other', tenant_id: 42 } }, { data: { id: 'kb-42', tenant_id: 43 } }, {}]) {
    h.detail(async () => response)
    await h.vm.switchToKnowledgeBase(target)
    assert.equal(h.auth.effectiveTenantId, 1)
  }
  h.detail(async () => { throw new Error('403') })
  await h.vm.switchToKnowledgeBase(target)
  assert.equal(h.events.filter(e => e[0] === 'error').length, 4)
  assert.ok(!h.events.some(e => ['persist', 'close', 'navigate'].includes(e[0])))
})

test('duplicate clicks are ignored and slow preference writes cannot block navigation', async t => {
  const h = setup(t)
  await flush()
  h.persist(() => new Promise(() => {}))
  const first = h.vm.switchToKnowledgeBase(target)
  await flush()
  await h.vm.switchToKnowledgeBase(target)
  assert.equal(h.events.filter(e => e[0] === 'verify').length, 1)
  assert.ok(!h.events.some(e => e[0] === 'navigate'))
  t.mock.timers.tick(500)
  await first
  assert.equal(h.events.filter(e => e[0] === 'navigate').length, 1)
})

test('switching to home opens the requested knowledge base and keeps the real owner role', async t => {
  const h = setup(t)
  await flush()
  h.auth.setSelectedTenant(42, '团队空间')
  h.detail(async () => ({ data: { id: 'home-kb', tenant_id: 1 } }))
  await h.vm.switchToKnowledgeBase({ id: 'home-kb', tenant_id: 1 })
  assert.equal(h.auth.effectiveTenantId, 1)
  assert.equal(h.auth.currentTenantRole, 'owner')
  assert.deepEqual(h.events.slice(1), [
    ['persist', null], ['toast', '个人空间', 'owner'], ['close'], ['navigate', '/platform/knowledge-bases/home-kb'],
  ])
})

test('nonadministrators and malformed targets cannot begin the switch', async t => {
  const h = setup(t)
  await flush()
  for (const tenant_id of [0, -1, 'bad', 1.5]) await h.vm.switchToKnowledgeBase({ ...target, tenant_id })
  await h.vm.switchToKnowledgeBase({ ...target, id: '' })
  h.auth.user.is_system_admin = false
  await h.vm.switchToKnowledgeBase(target)
  assert.deepEqual(h.events, [])
})

// Evaluate the actual menu computeds with the real store; the menu presents a
// temporary current-space entry without persisting a membership or its role.
const menuSource = readFileSync(new URL('../../components/UserMenu.vue', import.meta.url), 'utf8')
const menuScript = menuSource.match(/<script setup lang="ts">([\s\S]*?)<\/script>/)![1]!
const menuAst = ts.createSourceFile('menu.ts', menuScript, ts.ScriptTarget.Latest, true)
const names = ['activeTenantName', 'showTenantIdentityLine', 'switchableMemberships', 'isCurrentTenant']
const menuDeclarations = menuAst.statements.filter(s => ts.isVariableStatement(s) && s.declarationList.declarations.some(d => ts.isIdentifier(d.name) && names.includes(d.name.text)))
assert.equal(menuDeclarations.length, names.length)
const compiledMenu = ts.transpileModule(menuDeclarations.map(s => s.getText(menuAst)).join('\n'), {
  compilerOptions: { target: ts.ScriptTarget.ES2022 },
}).outputText

test('menu and roles track temporary access, revocation and return home without membership mutation', async t => {
  const h = setup(t)
  await flush()
  const menu = runInNewContext(`${compiledMenu}\n({switchableMemberships, showTenantIdentityLine})`, {
    computed: vue.computed, authStore: h.auth,
  })
  h.auth.setSelectedTenant(42, '团队空间')
  assert.equal(menu.showTenantIdentityLine.value, true)
  assert.equal(menu.switchableMemberships.value[1].tenant_name, '团队空间')
  assert.equal(menu.switchableMemberships.value[1].role, 'admin')
  assert.equal(h.auth.memberships.length, 1)
  h.auth.memberships.push({ tenant_id: 42, tenant_name: '团队空间', role: 'viewer' })
  assert.equal(h.auth.currentTenantRole, 'admin')
  assert.equal(menu.switchableMemberships.value[1].role, 'admin')
  assert.equal(h.auth.memberships[1].role, 'viewer')
  h.auth.user.is_system_admin = false
  assert.equal(h.auth.currentTenantRole, 'viewer')
  assert.equal(menu.switchableMemberships.value[1].role, 'viewer')
  h.auth.setSelectedTenant(1, '个人空间')
  assert.equal(h.auth.currentTenantRole, 'owner')
})

test('ordinary navigation still opens the list, and KB navigation discards old queries safely', t => {
  const { navigation } = setup(t)
  assert.equal(navigation.tenantSwitchTargetPath('/platform/chat/old'), '/platform/knowledge-bases')
  assert.equal(navigation.tenantSwitchTargetPath('/platform/settings?target_tenant=old', 'kb/a?tab=wiki'),
    '/platform/knowledge-bases/kb%2Fa%3Ftab%3Dwiki')
})
