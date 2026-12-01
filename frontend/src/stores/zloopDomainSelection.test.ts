import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import * as pinia from 'pinia'
import { fixture } from '../test-utils/vueFixture'
import type { useZloopDomainSelectionStore as SelectionStore } from './zloopDomainSelection'

function setup(t: TestContext) {
  const auth = vue.reactive({ currentUserId: 'owner', effectiveTenantId: 1 })
  const { useZloopDomainSelectionStore } = fixture(t).evaluate(
    readFileSync(new URL('./zloopDomainSelection.ts', import.meta.url), 'utf8'),
    { vue, pinia, '@/stores/auth': { useAuthStore: () => auth } },
  ) as { useZloopDomainSelectionStore: typeof SelectionStore }
  const root = pinia.createPinia()
  t.after(() => pinia.disposePinia(root))
  return { auth, selections: useZloopDomainSelectionStore(root) }
}

const domain = { id: '163', name: '样例业务域' }

test('returning to a session restores only its selected domain for the same agent', t => {
  const { selections } = setup(t)
  selections.set('first-chat', 'agent-scope', domain)
  assert.equal(selections.get('second-chat', 'agent-scope'), null)
  assert.equal(selections.get('first-chat', 'other-agent-scope'), null)
  assert.deepEqual(selections.get('first-chat', 'agent-scope'), domain)
  selections.set('first-chat', 'agent-scope', null)
  assert.equal(selections.get('first-chat', 'agent-scope'), null)
})

test('switching workspaces or signing out drops cached domains rather than reviving them later', t => {
  const { auth, selections } = setup(t)
  selections.set('chat', 'agent-scope', domain)
  auth.effectiveTenantId = 2
  assert.equal(selections.get('chat', 'agent-scope'), null)
  auth.effectiveTenantId = 1
  assert.equal(selections.get('chat', 'agent-scope'), null)
  selections.set('chat', 'agent-scope', domain)
  auth.currentUserId = ''
  selections.set('chat', 'agent-scope', domain)
  auth.currentUserId = 'owner'
  assert.equal(selections.get('chat', 'agent-scope'), null)
})
