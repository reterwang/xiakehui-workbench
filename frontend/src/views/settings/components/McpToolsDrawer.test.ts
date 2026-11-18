import assert from 'node:assert/strict'
import test from 'node:test'
import { fixture, flush } from '../../../test-utils/vueFixture.ts'

const file = new URL('./McpToolsDrawer.vue', import.meta.url)
const directory = (id: string, tools: unknown[] = [{ name: `${id}-tool` }]) => ({ service_id: id, tools, stale: false })
const i18n = { useI18n: () => ({ t: (key: string) => key }) }

test('a closed viewer does not read or synchronize a directory', async t => {
  const getMCPMetadata = t.mock.fn(async () => assert.fail('closed drawer must not read'))
  const f = fixture(t)
  const { vm } = f.component(file, { 'vue-i18n': i18n, '@/api/mcp-service': { getMCPMetadata } }, {
    visible: false, service: { id: 'builtin', name: 'Built in' },
  })
  await flush()
  assert.equal(getMCPMetadata.mock.callCount(), 0)
  assert.equal(vm.loading, false)
})

test('reading an unsynchronized directory never fetches upstream or writes metadata', async t => {
  const getMCPMetadata = t.mock.fn(async (_id: string) => null)
  const f = fixture(t)
  const { vm } = f.component(file, {
    'vue-i18n': i18n,
    '@/api/mcp-service': {
      getMCPMetadata,
      refreshMCPMetadata: () => assert.fail('viewing must not synchronize'),
      getMCPServiceTools: () => assert.fail('viewing must not connect upstream'),
    },
  }, { visible: true, service: { id: 'shared', name: 'Shared' } })
  await flush()
  assert.equal(getMCPMetadata.mock.callCount(), 1)
  assert.equal(getMCPMetadata.mock.calls[0].arguments[0], 'shared')
  assert.equal(vm.snapshot, null)
  assert.equal(vm.error, false)
})

test('a synchronized empty directory stays distinct from a missing directory', async t => {
  const f = fixture(t)
  const { vm } = f.component(file, {
    'vue-i18n': i18n, '@/api/mcp-service': { getMCPMetadata: async () => directory('empty', []) },
  }, { visible: true, service: { id: 'empty', name: 'Empty' } })
  await flush()
  assert.notEqual(vm.snapshot, null)
  assert.equal(vm.snapshot.tools.length, 0)
  assert.equal(vm.error, false)
})

test('a failed directory read can be retried without changing service state', async t => {
  let calls = 0
  const f = fixture(t)
  const { vm } = f.component(file, {
    'vue-i18n': i18n, '@/api/mcp-service': {
      getMCPMetadata: async () => { if (++calls === 1) throw Error('failed'); return directory('mine') },
    },
  }, { visible: true, service: { id: 'mine', name: 'Mine' } })
  await flush()
  assert.equal(vm.error, true)
  assert.equal(vm.loading, false)
  await vm.loadDirectory()
  assert.equal(vm.error, false)
  assert.equal(vm.snapshot.service_id, 'mine')
  assert.equal(calls, 2)
})

test('switching services ignores the previous directory response', async t => {
  let resolveFirst!: (value: unknown) => void
  const f = fixture(t)
  const { vm } = f.component(file, {
    'vue-i18n': i18n, '@/api/mcp-service': {
      getMCPMetadata: async (id: string) => id === 'first'
        ? new Promise(resolve => { resolveFirst = resolve }) : directory(id),
    },
  }, { visible: true, service: { id: 'first', name: 'First' } })
  vm.$.props.service = { id: 'second', name: 'Second' }
  await flush()
  assert.equal(vm.snapshot.service_id, 'second')
  resolveFirst(directory('first'))
  await flush()
  assert.equal(vm.snapshot.service_id, 'second')
})

test('closing and reopening reads fresh data and rejects a response from the closed drawer', async t => {
  let resolveFirst!: (value: unknown) => void
  let calls = 0
  const f = fixture(t)
  const { vm } = f.component(file, {
    'vue-i18n': i18n, '@/api/mcp-service': {
      getMCPMetadata: async () => ++calls === 1
        ? new Promise(resolve => { resolveFirst = resolve }) : directory('fresh'),
    },
  }, { visible: true, service: { id: 'svc', name: 'Service' } })
  vm.$.props.visible = false
  await flush()
  assert.equal(vm.loading, false)
  vm.$.props.visible = true
  await flush()
  resolveFirst(directory('old'))
  await flush()
  assert.equal(vm.snapshot.service_id, 'fresh')
  assert.equal(calls, 2)
})

test('an unmounted viewer ignores late responses', async t => {
  let resolve!: (value: unknown) => void
  const f = fixture(t)
  const { vm, close } = f.component(file, {
    'vue-i18n': i18n, '@/api/mcp-service': { getMCPMetadata: () => new Promise(done => { resolve = done }) },
  }, { visible: true, service: { id: 'svc', name: 'Service' } })
  close()
  resolve(directory('late'))
  await flush()
  assert.equal(vm.snapshot, null)
})
