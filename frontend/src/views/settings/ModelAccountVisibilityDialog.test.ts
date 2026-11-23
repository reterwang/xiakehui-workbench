import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import type { ModelAccountVisibility } from '@/api/model'
import { fixture, flush } from '../../test-utils/vueFixture'

function setup(t: TestContext, failLoad = false) {
  const f = fixture(t)
  const reads: number[] = []
  const writes: Array<[string, ModelAccountVisibility]> = []
  const notices: string[] = []
  const closeEvents: boolean[] = []
  const { vm } = f.component(new URL('./ModelAccountVisibilityDialog.vue', import.meta.url), {
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'tdesign-vue-next': { MessagePlugin: { success: () => notices.push('success'), error: () => notices.push('error') } },
    '@/api/model': {
      getModelAccountVisibility: async () => {
        if (failLoad) throw new Error('Cannot load')
        return { mode: 'exclude', user_ids: ['bob'] }
      },
      setModelAccountVisibility: async (id: string, rule: ModelAccountVisibility) => {
        writes.push([id, structuredClone({ mode: rule.mode, user_ids: [...rule.user_ids] })])
      },
    },
    '@/api/system': {
      listAllUsers: async ({ offset }: { offset: number }) => {
        reads.push(offset)
        return offset === 0
          ? { users: [{ id: 'root', is_system_admin: true }, { id: 'alice', username: 'Alice' }], has_more: true }
          : { users: [{ id: 'bob', username: 'Bob' }], has_more: false }
      },
    },
  }, { visible: true, modelId: 'model-1', 'onUpdate:visible': (visible: boolean) => closeEvents.push(visible) })
  return { vm, reads, writes, notices, closeEvents }
}

test('the model settings load the saved rule and page through ordinary accounts', async t => {
  const harness = setup(t)
  await flush()
  assert.equal(harness.vm.loaded, true)
  assert.equal(harness.vm.mode, 'exclude')
  assert.deepEqual([...harness.vm.userIds], ['bob'])
  assert.deepEqual(harness.reads, [0, 2])
  assert.deepEqual(Array.from(harness.vm.options, (option: { value: string }) => option.value), ['alice', 'bob'])
})

test('saving submits the mode and its account IDs, not a snapshot of all accounts', async t => {
  const harness = setup(t)
  await flush()
  for (const mode of ['exclude', 'include', 'all'] as const) {
    harness.vm.mode = mode
    await harness.vm.save()
  }
  assert.deepEqual(harness.writes, [
    ['model-1', { mode: 'exclude', user_ids: ['bob'] }],
    ['model-1', { mode: 'include', user_ids: ['bob'] }],
    ['model-1', { mode: 'all', user_ids: [] }],
  ])
  assert.deepEqual(harness.notices, ['success', 'success', 'success'])
  assert.deepEqual(harness.closeEvents, [false, false, false])
})

test('a load failure cannot overwrite a stored rule with default values', async t => {
  const harness = setup(t, true)
  await flush()
  assert.equal(harness.vm.loadFailed, true)
  assert.equal(harness.vm.loaded, false)
  await harness.vm.save()
  assert.deepEqual(harness.writes, [])
})
