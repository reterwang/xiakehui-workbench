import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture'

function setup(t: TestContext) {
  const f = fixture(t)
  const route = { query: { section: 'platform-management', target_tenant: '99' } }
  const replacements: any[] = [], refreshes: any[] = []
  const agents = ['builtin-smart-reasoning', 'builtin-wiki-researcher', 'builtin-quick-answer', 'builtin-data-analyst']
    .map(id => ({ id, name: id, is_builtin: true, config: { model_id: 'global', knowledge_bases: ['kb'] } }))
  let read: () => Promise<any> = async () => ({ data: agents, config_tenant_id: 10 })
  const page = f.component(new URL('./PlatformBuiltinAgents.vue', import.meta.url), {
    'vue-router': { useRoute: () => route, useRouter: () => ({ replace: async (value: any) => { replacements.push(value); route.query = value.query } }) },
    '@/utils/request': { get: (url: string) => { assert.equal(url, '/api/v1/system/admin/platform/builtin-agents'); return read() } },
    '@/stores/chatResources': { useChatResourcesStore: () => ({
      invalidate: (key: string) => refreshes.push(key),
      ensureAgents: async (force: boolean) => { assert.equal(route.query.target_tenant, undefined); refreshes.push(force) },
    }) },
  })
  return { ...page, agents, route, replacements, refreshes, read: (fn: typeof read) => { read = fn } }
}

test('global builtins expose all four and reuse the editor in the fixed configuration workspace', async t => {
  const h = setup(t)
  await flush()
  assert.equal(h.vm.agents.length, 4)
  await h.vm.edit(h.vm.agents[0])
  assert.equal(h.vm.visible, true)
  assert.equal(h.route.query.target_tenant, '10')
  h.vm.editing.config.model_id = 'unsaved'
  assert.equal(h.agents[0].config.model_id, 'global', 'cancelled edits must not change the list snapshot')
  await h.vm.saved()
  assert.deepEqual(h.refreshes, ['agents', true])
})

test('failed and stale global configuration loads cannot leave editable old results', async t => {
  const h = setup(t)
  await flush()
  h.read(async () => { throw new Error('unavailable') })
  await h.vm.load()
  assert.match(h.vm.error, /失败/)
  assert.equal(h.vm.agents.length, 0)
  await h.vm.edit(h.agents[0])
  assert.equal(h.vm.visible, false)
  let finish!: (value: any) => void
  h.read(() => new Promise(resolve => { finish = resolve }))
  const pending = h.vm.load()
  h.close()
  finish({ data: h.agents, config_tenant_id: 10 })
  await pending
  assert.equal(h.vm.agents.length, 0)
})
