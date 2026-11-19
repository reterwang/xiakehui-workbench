import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'
import type { SharedToolKind } from '../api/tool-share'

const filename = fileURLToPath(new URL('./SharedToolsPanel.vue', import.meta.url))
const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
const script = compileScript(descriptor, { id: 'shared-tools-test' }).content
  .replace(/__expose\([^;]*\);/g, '')
  .replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(script, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

async function mountPanel(kind: SharedToolKind, canContribute = true) {
  const targetOrg = 'target-org'
  const auth = vue.reactive({ user: { id: 'creator' }, effectiveTenantId: 100, hasRole: () => true })
  const resource = (id: string, fields: Record<string, unknown> = {}) => ({
    id, name: id, created_by: auth.user.id, can_manage: true, resource_group: 'mine',
    tenant_id: 100, source_tenant_id: 100, ...fields,
  })
  const rows = [
    resource('personal'),
    resource('platform', { resource_group: 'builtin' }),
    resource('other-creator', { created_by: 'other', can_manage: false, resource_group: 'shared', shared: true }),
    resource('elsewhere-workspace', { source_tenant_id: 101, tenant_id: 101, resource_group: 'shared', shared: true }),
    resource('shared-elsewhere', { resource_group: 'shared', shared: true }),
    resource('already-here', { resource_group: 'shared', shared: true }),
  ]
  if (kind === 'mcp') {
    rows.push(resource('builtin-service', { is_builtin: true }), resource('platform-service', { platform_provided: true }))
  }
  const row = (id: string, type = kind) => ({ id: `share-${id}`, resource_type: type, resource_id: id, name: id })
  const shared = [row('already-here'), row('personal', kind === 'skill' ? 'mcp' : 'skill')]
  const requests: Array<{ orgId: string; type: SharedToolKind; id: string }> = []
  const counts: number[] = []
  const errors: string[] = []
  const exports: any = {}
  const mocks: Record<string, unknown> = {
    vue,
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'tdesign-vue-next': { MessagePlugin: { error: (message: string) => errors.push(message), success() {} } },
    '@/stores/auth': { useAuthStore: () => auth },
    '@/api/skill': { listSkillCatalog: async () => ({ data: rows }) },
    '@/api/mcp-service': { listMCPServices: async () => rows },
    '@/api/tool-share': {
      listToolShares: async () => ({ data: [...shared] }),
      shareTool: async (orgId: string, type: SharedToolKind, id: string) => {
        requests.push({ orgId, type, id })
        shared.push(row(id, type))
      },
    },
  }
  runInNewContext(compiled, {
    exports,
    require(name: string) {
      assert.ok(name in mocks, `Unexpected import: ${name}`)
      return mocks[name]
    },
  })
  const renderer = vue.createRenderer<object, object>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const component = exports.default
  component.render = () => null
  const app = renderer.createApp(component, { organizationId: targetOrg, kind, canContribute, onCount: (count: number) => counts.push(count) })
  const vm = app.mount({}) as unknown as {
    selected: string
    add: () => Promise<void>
    candidates: { value: string }[]
    items: { resource_id: string }[]
  }
  const settle = () => new Promise<void>(resolve => setImmediate(resolve))
  await settle()
  return { vm, auth, counts, errors, requests, targetOrg, settle, close: () => app.unmount() }
}

for (const kind of ['skill', 'mcp'] as const) {
  test(`${kind} candidates are limited to owned non-platform tools not yet shared here`, async () => {
    const panel = await mountPanel(kind)
    try {
      assert.deepEqual(Array.from(panel.vm.candidates, option => option.value), ['personal', 'shared-elsewhere'])
      panel.vm.selected = 'platform'
      await panel.vm.add()
      assert.deepEqual(panel.requests, [])
      panel.vm.selected = 'shared-elsewhere'
      await panel.vm.add()
      assert.deepEqual(panel.requests, [{ orgId: panel.targetOrg, type: kind, id: 'shared-elsewhere' }])
      assert.deepEqual(panel.counts, [1, 2])
      assert.deepEqual(Array.from(panel.vm.items, item => item.resource_id), ['already-here', 'shared-elsewhere'])
      assert.deepEqual(Array.from(panel.vm.candidates, option => option.value), ['personal'])
      assert.deepEqual(panel.errors, [])
    } finally { panel.close() }
  })
}

test('changing workspaces clears the old selection and recalculates share candidates', async () => {
  const panel = await mountPanel('skill')
  try {
    panel.vm.selected = 'personal'
    panel.auth.effectiveTenantId = 101
    await panel.settle()
    assert.equal(panel.vm.selected, '')
    assert.deepEqual(Array.from(panel.vm.candidates, option => option.value), ['elsewhere-workspace'])
  } finally { panel.close() }
})

test('a read-only member can still see existing shared tools but cannot add them', async () => {
  const panel = await mountPanel('mcp', false)
  try {
    panel.vm.selected = 'personal'
    await panel.vm.add()
    assert.equal(panel.vm.candidates.length, 0)
    assert.deepEqual(panel.counts, [1])
    assert.deepEqual(panel.requests, [])
  } finally { panel.close() }
})
