import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture'

const owner = { user_id: 'a', username: '原所有者', email: 'a@example.test', role: 'owner', status: 'active' }
const viewer = { user_id: 'b', username: '接替人', email: 'b@example.test', role: 'viewer', status: 'active' }

function setup(t: TestContext, pages = [[owner, viewer]]) {
  const f = fixture(t)
  const requests: Array<{ url: string; data: any }> = [], events: any[] = []
  let write: () => Promise<any> = async () => ({ success: true })
  let read: (url: string) => Promise<any> = async url => ({ data: {
    members: pages[Number(new URL(url, 'https://example.test').searchParams.get('page')) - 1] || [],
    total: pages.reduce((n, page) => n + page.length, 0),
  } })
  const { vm, close } = f.component(new URL('./WorkspaceOwnershipDialog.vue', import.meta.url), {
    'tdesign-vue-next': { MessagePlugin: { success: (message: string) => events.push(['message', message]) } },
    '@/utils/request': {
      get: (url: string) => read(url),
      post: (url: string, data: any) => { requests.push({ url, data }); return write() },
    },
  }, {
    visible: true, tenantId: '42', tenantName: '原空间',
    'onUpdate:visible': (visible: boolean) => events.push(['visible', visible]),
    onSuccess: () => events.push(['success']),
  })
  return { vm, close, requests, events,
    write: (fn: typeof write) => { write = fn }, read: (fn: typeof read) => { read = fn },
  }
}

test('ownership transfer sends one space-scoped request and succeeds only after the server commits', async t => {
  const h = setup(t)
  await flush()
  assert.equal(h.vm.previousOwner, 'a')
  assert.equal(h.vm.owners.length, 1)
  assert.equal(h.vm.canSubmit, false)
  h.vm.successorEmail = ' b@example.test '
  assert.equal(h.vm.canSubmit, true)
  let commit!: () => void
  h.write(() => new Promise(resolve => { commit = () => resolve({ success: true }) }))
  const pending = h.vm.submit()
  await h.vm.submit()
  h.vm.close()
  assert.equal(h.requests.length, 1)
  assert.equal(h.events.length, 0)
  assert.equal(h.vm.submitting, true)
  assert.deepEqual(JSON.parse(JSON.stringify(h.requests[0])), {
    url: '/api/v1/system/admin/platform/tenants/42/ownership-transfer',
    data: { previous_owner_id: 'a', successor_email: 'b@example.test' },
  })
  commit()
  await pending
  assert.deepEqual(h.events.map(event => event[0]), ['message', 'visible', 'success'])
  assert.equal(h.vm.submitting, false)
})

test('same account and invalid email cannot initiate a transfer', async t => {
  const h = setup(t)
  await flush()
  for (const email of ['', 'bad-email']) {
    h.vm.successorEmail = email
    await h.vm.submit()
  }
  h.vm.successorEmail = 'A@EXAMPLE.TEST'
  await h.vm.submit()
  assert.match(h.vm.error, /不能是原所有者本人/)
  assert.equal(h.requests.length, 0)
})

test('failed transfer keeps the dialog open and can be retried without reporting success', async t => {
  const h = setup(t)
  await flush()
  h.vm.successorEmail = 'b@example.test'
  h.write(async () => { throw { response: { data: { error: { message: '成员状态已变化' } } } } })
  await h.vm.submit()
  assert.equal(h.vm.error, '成员状态已变化')
  assert.equal(h.vm.submitting, false)
  assert.equal(h.events.length, 0)
  assert.equal(h.vm.previousOwner, 'a')
  h.write(async () => ({ success: true }))
  await h.vm.submit()
  assert.ok(h.events.some(event => event[0] === 'success'))
})

test('all pages are read and multiple owners require explicitly choosing the outgoing owner', async t => {
  const h = setup(t, [[owner, viewer], [{ ...owner, user_id: 'c', email: 'c@example.test' }]])
  await flush()
  assert.equal(h.vm.owners.length, 2)
  assert.equal(h.vm.previousOwner, '')
  h.vm.successorEmail = 'b@example.test'
  assert.equal(h.vm.canSubmit, false)
  h.vm.previousOwner = 'c'
  assert.equal(h.vm.canSubmit, true)
})

test('spaces without an active owner cannot be submitted', async t => {
  const h = setup(t, [[viewer, { ...owner, status: 'suspended' }]])
  await flush()
  h.vm.successorEmail = 'b@example.test'
  assert.equal(h.vm.canSubmit, false)
  assert.match(h.vm.error, /暂无可交接的所有者/)
})
