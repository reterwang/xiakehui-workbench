import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { fixture, flush } from '../../test-utils/vueFixture'

type OwnershipUser = { id: string; username: string; display_name?: string }
const creator: OwnershipUser = { id: 'alice', username: 'alice', display_name: '原用户' }
const root: OwnershipUser = { id: 'root', username: 'root' }
function setup(t: TestContext) {
  const f = fixture(t)
  let rows = [{ id: 'kb-1', tenant_id: 42, name: '会议纪要', creator,
    workspace_owners: [creator], last_ownership_transfer: null as any }]
  const reads: string[] = []
  let authRefreshes = 0
  const { vm } = f.component(new URL('./PlatformManagement.vue', import.meta.url), {
    'vue-router': { useRoute: () => ({ query: {} }), useRouter: () => ({}) },
    'tdesign-vue-next': { MessagePlugin: {} },
    '@/utils/request': { get: async (url: string) => {
      reads.push(url)
      if (url.includes('/tenants?')) return { data: [{ id: 42, name: "alice's Workspace" }], total: 1 }
      return { data: rows, total: rows.length }
    } },
    '@/utils/api-base': {},
    '@/stores/auth': { useAuthStore: () => ({ refreshFromAuthMe: async () => { authRefreshes++ } }) },
    '@/stores/ui': { useUIStore: () => ({}) },
    '@/composables/useRoleLabel': { useRoleLabel: () => ({ formatRole: (role: string) => role }) },
    '@/utils/tenantSwitch': {},
  })
  return { vm, reads, setRows: (value: typeof rows) => { rows = value }, refreshes: () => authRefreshes }
}

test('platform KB list separates current ownership from its old workspace name and creator', async t => {
  const h = setup(t)
  h.setRows([{ id: 'kb-1', tenant_id: 42, name: '会议纪要', creator, workspace_owners: [root],
    last_ownership_transfer: { previous_owner: creator, successor: root, created_at: '2026-11-17T10:00:19Z' } }])
  await flush()
  const row = h.vm.rows[0]
  assert.equal(h.vm.tenantName(row.tenant_id), "alice's Workspace")
  assert.equal(h.vm.workspaceOwnerNames(row), 'root')
  assert.equal(h.vm.ownershipUserName(row.creator), '原用户')
  assert.match(h.vm.ownershipTransferDescription(row.last_ownership_transfer), /原用户 → root/)
  const keys = Array.from(h.vm.columns, (column: any) => column.colKey)
  assert.ok(keys.indexOf('ownership') > keys.indexOf('name'))
  assert.ok(keys.indexOf('ownership') < keys.indexOf('updated'))
  for (const tab of ['agents', 'members', 'sessions']) {
    h.vm.tab = tab
    assert.ok(!h.vm.columns.some((column: any) => column.colKey === 'ownership'))
  }
})

test('all owners and absent metadata are displayed without guessing from names or root identity', t => {
  const { vm } = setup(t)
  assert.equal(vm.workspaceOwnerNames({ workspace_owners: [root, creator] }), 'root、原用户')
  assert.equal(vm.workspaceOwnerNames({ workspace_owners: [] }), '暂无有效所有者')
  assert.equal(vm.workspaceOwnerNames({ tenant_id: 42, name: "root's Workspace" }), '暂无法获取')
  assert.equal(vm.ownershipUserName({ id: 'deleted-user' }), 'deleted-user')
  assert.equal(vm.ownershipUserName({}), '未记录')
  assert.match(vm.ownershipTransferDescription({ previous_owner: {}, successor: root, created_at: 'invalid' }), /时间未记录/)
})

test('transfer completion refreshes the displayed owner and history while preserving creator and names', async t => {
  const h = setup(t)
  await flush()
  assert.equal(h.vm.workspaceOwnerNames(h.vm.rows[0]), '原用户')
  h.setRows([{ id: 'kb-1', tenant_id: 42, name: '会议纪要', creator, workspace_owners: [root],
    last_ownership_transfer: { previous_owner: creator, successor: root } }])
  await h.vm.ownershipTransferred()
  assert.equal(h.refreshes(), 1)
  assert.equal(h.vm.workspaceOwnerNames(h.vm.rows[0]), 'root')
  assert.equal(h.vm.ownershipUserName(h.vm.rows[0].creator), '原用户')
  assert.equal(h.vm.rows[0].name, '会议纪要')
  assert.equal(h.vm.tenantName(42), "alice's Workspace")
  assert.equal(h.reads.filter(url => url.includes('/resources/knowledge-bases')).length, 2)
})
