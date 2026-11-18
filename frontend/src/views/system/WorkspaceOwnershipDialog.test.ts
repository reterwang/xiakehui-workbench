import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture'

const owner = { user_id: 'a', username: '原所有者', email: 'a@example.test', role: 'owner', status: 'active' }
const viewer = { user_id: 'b', username: '接替人', email: 'b@example.test', role: 'viewer', status: 'active' }
const account = (id: string, username = id, is_active = true) => ({ id, username, email: `${id}@example.test`, is_active, is_system_admin: false })

function setup(t: TestContext, pages = [[owner, viewer]], userPages = [[account('a'), account('b', '接替人'), account('outside', '空间外人员')]]) {
  const f = fixture(t)
  const requests: Array<{ url: string; data: any }> = [], events: any[] = []
  let write: () => Promise<any> = async () => ({ success: true })
  const userReads: any[] = []
  let readUsers = async (params: { offset: number; limit: number }): Promise<any> => {
    const index = userPages.findIndex((_, index) => userPages.slice(0, index).reduce((n, page) => n + page.length, 0) === params.offset)
    return { users: userPages[index] || [], has_more: index >= 0 && index < userPages.length - 1 }
  }
  let read: (url: string) => Promise<any> = async url => ({ data: {
    members: pages[Number(new URL(url, 'https://example.test').searchParams.get('page')) - 1] || [],
    total: pages.reduce((n, page) => n + page.length, 0),
  } })
  const { vm, close } = f.component(new URL('./WorkspaceOwnershipDialog.vue', import.meta.url), {
    'tdesign-vue-next': { MessagePlugin: { success: (message: string) => events.push(['message', message]) } },
    '@/api/system': { listAllUsers: (params: any) => { userReads.push(params); return readUsers(params) } },
    '@/utils/steerId': { makeSteerClientId: () => 'e588d5bb-c2cf-4de5-9767-aef2959cb21f' },
    '@/utils/request': {
      get: (url: string) => read(url),
      post: (url: string, data: any) => { requests.push({ url, data }); return write() },
    },
  }, {
    visible: true, tenantId: '42', tenantName: '原空间',
    'onUpdate:visible': (visible: boolean) => events.push(['visible', visible]),
    onSuccess: () => events.push(['success']),
  })
  return { vm, close, requests, events, userReads,
    write: (fn: typeof write) => { write = fn }, read: (fn: typeof read) => { read = fn },
    readUsers: (fn: typeof readUsers) => { readUsers = fn },
  }
}

test('ownership transfer sends one space-scoped request and succeeds only after the server commits', async t => {
  const h = setup(t)
  await flush()
  assert.equal(h.vm.previousOwner, 'a')
  assert.equal(h.vm.owners.length, 1)
  assert.equal(h.vm.canSubmit, false)
  h.vm.successorId = 'b'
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
    data: { previous_owner_id: 'a', successor_email: 'b@example.test', request_id: 'e588d5bb-c2cf-4de5-9767-aef2959cb21f' },
  })
  commit()
  await pending
  assert.deepEqual(h.events.map(event => event[0]), ['message', 'visible', 'success'])
  assert.equal(h.vm.submitting, false)
})

test('ordinary successor sees success after the server completes both the copy and transfer', async t => {
  const h = setup(t)
  await flush()
  h.vm.successorId = 'b'
  h.write(async () => ({ mode: 'transfer_and_copy', data: { id: 'e588d5bb-c2cf-4de5-9767-aef2959cb21f' } }))
  h.read(async () => ({ data: { completed: 1, status: 'failed', error: '技能同名' }, total: 1 }))
  await h.vm.submit()
  assert.match(h.vm.error, /技能同名/)
  assert.equal(h.events.length, 0)
  h.read(async () => ({ data: { completed: 1, status: 'completed' }, total: 1 }))
  await h.vm.submit()
  assert.equal(h.requests[0]!.data.request_id, h.requests[1]!.data.request_id)
  assert.match(h.events[0][1], /空间已交接.*个人空间/)
})

test('root receives a copy and success is reported only after the copy completes', async t => {
  const root = { ...account('root'), is_system_admin: true }
  const h = setup(t, [[owner, { ...viewer, user_id: 'root', status: 'suspended' }]], [[account('a'), root]])
  await flush()
  h.vm.successorId = 'root'
  assert.equal(h.vm.copyToRoot, true)
  assert.equal(h.vm.canSubmit, true)
  h.write(async () => ({ mode: 'copy_to_root', data: { id: 'job' } }))
  h.read(async () => ({ data: { completed: 1, status: 'completed' }, total: 1 }))
  await h.vm.submit()
  assert.equal(h.requests[0]!.data.request_id, 'e588d5bb-c2cf-4de5-9767-aef2959cb21f')
  assert.match(h.events[0][1], /已复制到 root.*原用户资料和编辑权限保持原样/)
})

test('a failed root copy preserves its task identity for retry and never reports a transfer', async t => {
  const h = setup(t, [[owner]], [[account('a'), { ...account('root'), is_system_admin: true }]])
  await flush()
  h.vm.successorId = 'root'
  h.write(async () => ({ mode: 'copy_to_root', data: { id: 'e588d5bb-c2cf-4de5-9767-aef2959cb21f' } }))
  h.read(async () => ({ data: { completed: 0, status: 'failed', error: '文件存储不可用' }, total: 1 }))
  await h.vm.submit()
  assert.equal(h.vm.submitting, false)
  assert.match(h.vm.error, /文件存储不可用/)
  assert.equal(h.events.length, 0)
  await h.vm.submit()
  assert.equal(h.requests[0]!.data.request_id, h.requests[1]!.data.request_id)
})

test('only selected existing eligible accounts can initiate a transfer', async t => {
  const h = setup(t)
  await flush()
  for (const id of ['', 'unregistered', 'a', 'b@example.test']) {
    h.vm.successorId = id
    await h.vm.submit()
    assert.equal(h.vm.canSubmit, false)
  }
  assert.ok(!h.vm.successorOptions.some((option: any) => option.value === 'a'))
  assert.equal(h.requests.length, 0)
})

test('failed transfer keeps the dialog open and can be retried without reporting success', async t => {
  const h = setup(t)
  await flush()
  h.vm.successorId = 'b'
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
  h.vm.successorId = 'b'
  assert.equal(h.vm.canSubmit, false)
  h.vm.previousOwner = 'c'
  assert.equal(h.vm.canSubmit, true)
})

test('spaces without an active owner cannot be submitted', async t => {
  const h = setup(t, [[viewer, { ...owner, status: 'suspended' }]])
  await flush()
  h.vm.successorId = 'b'
  assert.equal(h.vm.canSubmit, false)
  assert.match(h.vm.error, /暂无可交接的所有者/)
})

test('all platform account pages are loaded, including people outside the space', async t => {
  const h = setup(t, [[owner, viewer]], [[account('a'), account('disabled', '停用人员', false)], [account('outside', '空间外人员')]])
  await flush()
  assert.deepEqual(JSON.parse(JSON.stringify(h.userReads)), [{ offset: 0, limit: 100 }, { offset: 2, limit: 100 }])
  assert.deepEqual(Array.from(h.vm.successorOptions, (option: any) => option.value), ['outside'])
  h.vm.successorId = 'outside'
  await h.vm.submit()
  assert.equal(h.requests[0]!.data.successor_email, 'outside@example.test')
})

test('name and email searches ignore case and exclude inactive space memberships', async t => {
  const h = setup(t, [[owner, { ...viewer, status: 'suspended' }]])
  await flush()
  assert.ok(!h.vm.successorOptions.some((option: any) => option.value === 'b'))
  const option = h.vm.successorOptions.find((option: any) => option.value === 'outside')
  assert.match(option.label, /空间外人员.*outside@example.test/)
  assert.equal(h.vm.filterSuccessor('空间外', option), true)
  assert.equal(h.vm.filterSuccessor(' OUTSIDE@EXAMPLE.TEST ', option), true)
  assert.equal(h.vm.filterSuccessor('其他人', option), false)
})

test('changing the outgoing owner clears a now ineligible successor', async t => {
  const h = setup(t, [[owner, { ...owner, user_id: 'b', email: 'b@example.test' }]])
  await flush()
  h.vm.previousOwner = 'a'; h.vm.successorId = 'b'
  assert.equal(h.vm.canSubmit, true)
  h.vm.previousOwner = 'b'
  assert.equal(h.vm.canSubmit, false)
  await flush()
  assert.equal(h.vm.successorId, '')
  assert.ok(!h.vm.successorOptions.some((option: any) => option.value === 'b'))
})

test('account load failures never enable partial results and reopening can retry', async t => {
  const h = setup(t)
  h.readUsers(async () => { throw new Error('network') })
  // Reopen while the initial read is pending to exercise a failed fresh request.
  h.vm.$.props.visible = false
  await flush()
  h.vm.$.props.visible = true
  await flush()
  assert.match(h.vm.error, /读取账号或所有者失败/)
  assert.equal(h.vm.loading, false)
  assert.equal(h.vm.canSubmit, false)
  assert.equal(h.vm.successorOptions.length, 0)
  h.readUsers(async () => ({ users: [account('b')], has_more: false }))
  h.vm.$.props.visible = false
  await flush()
  h.vm.$.props.visible = true
  await flush()
  h.vm.successorId = 'b'
  assert.equal(h.vm.error, '')
  assert.equal(h.vm.canSubmit, true)
})

test('stale account responses cannot populate a reopened dialog or another space', async t => {
  const h = setup(t)
  await flush()
  let finish!: (value: any) => void
  h.readUsers(() => new Promise(resolve => { finish = resolve }))
  h.vm.$.props.tenantId = '43'
  await flush()
  assert.equal(h.vm.loading, true)
  h.readUsers(async () => ({ users: [account('new')], has_more: false }))
  h.vm.$.props.tenantId = '44'
  await flush()
  finish({ users: [account('stale')], has_more: false })
  await flush()
  assert.deepEqual(Array.from(h.vm.successorOptions, (option: any) => option.value), ['new'])
  assert.equal(h.vm.loading, false)
})

test('an incomplete account page reports an error instead of looping or allowing submission', async t => {
  const h = setup(t)
  h.readUsers(async () => ({ users: [], has_more: true }))
  h.vm.$.props.tenantId = '43'
  await flush()
  assert.match(h.vm.error, /读取账号或所有者失败/)
  assert.equal(h.vm.canSubmit, false)
  assert.equal(h.vm.loading, false)
})
