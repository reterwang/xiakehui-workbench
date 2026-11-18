import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, nextTick, ref } from 'vue'
import { matchesResourceQuery } from '../../utils/resourceListSearch'
import { groupToolResources } from '../../utils/toolResourceGroups'
import * as skillTarget from '../../utils/skillTarget'
import * as skillUpgrade from '../../utils/skillUpgrade'
import type { SkillCatalogItem } from '../../api/skill'

const require = createRequire(import.meta.url)
const filename = fileURLToPath(new URL('./SkillSettings.vue', import.meta.url))
const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
const script = compileScript(descriptor, { id: 'skill-filters-test' }).content
  .replace(/__expose\([^;]*\);/g, '')
  .replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(script, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

function item(id: string, statuses: string[] = []): SkillCatalogItem {
  return {
    id, name: id, description: '', created_at: '', updated_at: '',
    installations: statuses.map((status, index) => ({
      skill_id: `${id}-${index}`, sandbox_config_id: `sandbox-${index}`,
      status, enabled: false, updated_at: '',
    })),
  }
}

async function fixture(initial: SkillCatalogItem[], host = false, options: {
  register?: () => Promise<unknown>
  issue?: string | null
  sandboxes?: () => Promise<unknown>
  publish?: () => Promise<unknown>
} = {}) {
  let catalog = initial
  const uploads: Array<{ kind: string; value: unknown }> = []
  const toggles: Array<{ id: string; enabled: boolean }> = []
  const previews: Array<{ id: string; value: unknown }> = []
  const publishes: Array<{ id: string; preview: string }> = []
  const errors: string[] = []
  const result = { data: { id: 'added', name: 'Added skill', version: '1.0', description: 'Parsed description' } }
  const exports: any = {}
  const mocks: Record<string, unknown> = {
    'vue': require('vue'),
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key, te: () => false }) },
    '@/i18n/skillVersions': { useSkillVersionText: () => (key: string) => key },
    'tdesign-vue-next': { MessagePlugin: { error: (message: string) => errors.push(message), success() {} } },
    '@/stores/ui': { useUIStore: () => ({}) },
    '@/stores/deploymentCapabilities': {
      useDeploymentCapabilitiesStore: () => ({
        ensureLoaded: async () => {},
        isSupported: (key: string) => key.endsWith('.host') ? host : !host,
      }),
    },
    '@/components/settings/useConfirmDelete': { useConfirmDelete: () => () => {} },
    '@/composables/useSkillInstallerModel': {
      useSkillInstallerModel: () => ({ installerModelId: ref(''), savingInstallerModel: ref(false) }),
    },
    '@/composables/useConfigSkillInstallProgress': {
      useConfigSkillInstallProgress: () => ({ percentOf: () => null, sync() {}, stopAll() {} }),
    },
    '@/api/skill': {
      listSkillCatalog: async () => ({ data: catalog }),
      previewSkillUpdateFromSource: async (id: string, value: string) => {
        previews.push({ id, value }); return { data: { id: 'preview', name: id, version: '2.0' } }
      },
      previewSkillUpdateFromFile: async (id: string, value: File) => {
        previews.push({ id, value }); return { data: { id: 'preview', name: id, version: '2.0' } }
      },
      publishSkillRevision: async (id: string, preview: string) => {
        publishes.push({ id, preview })
        if (options.publish) await options.publish()
        catalog = catalog.map(row => row.id === id ? { ...row, revision: 2, version: '2.0' } : row)
      },
      setSkillCatalogEnabled: async (id: string, enabled: boolean) => {
        toggles.push({ id, enabled })
        catalog = catalog.map(row => row.id === id ? { ...row, enabled } : row)
      },
      registerSkillCatalogFromSource: async (value: string) => {
        uploads.push({ kind: 'source', value })
        return options.register ? options.register() : result
      },
      registerSkillCatalogFromFile: async (value: File, progress: (value: number) => void) => {
        uploads.push({ kind: 'file', value }); progress(100)
        return options.register ? options.register() : result
      },
    },
    '@/api/system': {
      listSandboxConfigs: async () => options.sandboxes ? options.sandboxes() : ({ data: [] }),
      isNamedSandboxBackend: (type: string) => ['cube', 'e2b', 'docker'].includes(type),
    },
    '@/utils/resourceListSearch': { matchesResourceQuery },
    '@/utils/toolResourceGroups': { groupToolResources },
    '@/utils/skillBundleValidation': { checkSkillBundle: async () => options.issue || null },
    '@/utils/skillTarget': skillTarget,
    '@/utils/skillUpgrade': skillUpgrade,
    '@/utils': { MAX_SKILL_BUNDLE_SIZE_BYTES: 256 * 1024 * 1024, MAX_SKILL_BUNDLE_SIZE_MB: 256 },
    '@/types/mention': { SKILL_ICON: 'tools' },
    '@/utils/assistantDataChange': { useAssistantDataChange() {} },
    'tdesign-icons-vue-next': {},
  }
  runInNewContext(compiled, {
    exports,
    window: { setInterval: () => 1, clearInterval() {} },
    require(name: string) {
      if (name.endsWith('.vue')) return { default: {} }
      assert.ok(name in mocks, `Unexpected import: ${name}`)
      return mocks[name]
    },
  })
  const component = exports.default
  component.render = () => null
  const renderer = createRenderer<any, any>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const app = renderer.createApp(component)
  const vm: any = app.mount({})
  await new Promise<void>(resolve => setImmediate(resolve))
  await nextTick()
  return {
    vm, uploads, toggles, previews, publishes, errors, close: () => app.unmount(),
    reload: async (rows: SkillCatalogItem[]) => { catalog = rows; await vm.loadCatalog(true) },
  }
}

for (const mode of ['file', 'source']) {
  test(`skill updates preview ${mode} without publishing until confirmed and refresh the same skill`, async () => {
    const f = await fixture([{ ...item('skill'), can_manage: true, revision: 1, version: '1.0' }])
    try {
      f.vm.viewFiles(f.vm.catalog[0]); f.vm.openUpdate()
      if (mode === 'file') f.vm.chooseFile({ target: { files: [{ name: 'new.zip', size: 20 }] } })
      else f.vm.source = ' https://example.com/new.zip '
      await f.vm.handleAddPrimary()
      assert.equal(f.vm.addStep, 1); assert.equal(f.publishes.length, 0)
      assert.equal(f.vm.catalog[0].revision, 1); assert.equal(f.uploads.length, 0)
      await f.vm.handleAddPrimary()
      assert.deepEqual(f.publishes, [{ id: 'skill', preview: 'preview' }])
      assert.equal(f.vm.selected.id, 'skill'); assert.equal(f.vm.selected.revision, 2)
      assert.equal(f.vm.adding, false)
    } finally { f.close() }
  })
}

test('a publish conflict keeps the confirmation open, and back allows a fresh preview', async () => {
  const f = await fixture([{ ...item('skill'), can_manage: true }], false, { publish: async () => { throw new Error('conflict') } })
  try {
    f.vm.viewFiles(f.vm.catalog[0]); f.vm.openUpdate(); f.vm.source = 'https://example.com/new.zip'
    await f.vm.handleAddPrimary(); await f.vm.handleAddPrimary()
    assert.equal(f.vm.adding, true); assert.equal(f.vm.addStep, 1); assert.ok(f.errors.includes('conflict'))
    f.vm.backToSource(); assert.equal(f.vm.registeredCatalog, null); assert.equal(f.vm.addStep, 0)
    await f.vm.handleAddPrimary(); assert.equal(f.previews.length, 2)
  } finally { f.close() }
})

test('read-only skills cannot open an update, and ordinary add resets the update target', async () => {
  const f = await fixture([{ ...item('skill'), can_manage: false }])
  try {
    f.vm.viewFiles(f.vm.catalog[0]); f.vm.openUpdate(); assert.equal(f.vm.adding, false)
    f.vm.catalog[0].can_manage = true; f.vm.openUpdate(); assert.equal(f.vm.updateTarget.id, 'skill')
    f.vm.openAdd(); assert.equal(f.vm.updateTarget, null)
  } finally { f.close() }
})

test('a switch callback retained across catalog reloads toggles the latest skill state', async () => {
  const f = await fixture([{ ...item('switch'), can_manage: true, enabled: false }])
  try {
    const captured = f.vm.catalog[0]
    await f.vm.toggle(captured)
    assert.equal(f.vm.catalog[0].enabled, true)
    await f.vm.toggle(captured)
    assert.equal(f.vm.catalog[0].enabled, false)
    assert.deepEqual(f.toggles, [{ id: 'switch', enabled: true }, { id: 'switch', enabled: false }])
  } finally { f.close() }
})

test('a retained switch callback cannot manage a removed skill or a revoked permission', async () => {
  const f = await fixture([{ ...item('switch'), can_manage: true, enabled: false }])
  try {
    const captured = f.vm.catalog[0]
    await f.reload([{ ...item('switch'), can_manage: false, enabled: false }])
    await f.vm.toggle(captured)
    await f.reload([])
    await f.vm.toggle(captured)
    assert.deepEqual(f.toggles, [])
  } finally { f.close() }
})

test('source submission preserves the existing API and confirms once across back, next and finish', async () => {
  const f = await fixture([])
  try {
    f.vm.openAdd(); f.vm.source = '  https://example.com/skill  '
    await f.vm.handleAddPrimary()
    assert.deepEqual(f.uploads, [{ kind: 'source', value: 'https://example.com/skill' }])
    assert.equal(f.vm.addStep, 1)
    assert.equal(f.vm.adding, true)
    assert.equal(f.vm.registeredCatalog.name, 'Added skill')
    f.vm.addStep = 0
    await f.vm.handleAddPrimary()
    await f.vm.handleAddPrimary()
    assert.equal(f.uploads.length, 1)
    assert.equal(f.vm.adding, false)
    f.vm.openAdd()
    assert.equal(f.vm.registeredCatalog, null)
    assert.equal(f.vm.addStep, 0)
    assert.equal(f.vm.source, '')
    assert.deepEqual(f.errors, [])
  } finally { f.close() }
})

test('dropped ZIP uses the existing file API and clears the previous file on reopen', async () => {
  const f = await fixture([])
  try {
    const file = { name: 'skill.zip', size: 4096 }
    f.vm.openAdd(); f.vm.dropFile({ dataTransfer: { files: [file] } })
    await f.vm.handleAddPrimary()
    assert.equal(f.uploads.length, 1)
    assert.equal(f.uploads[0]!.kind, 'file')
    assert.equal((f.uploads[0]!.value as File).name, 'skill.zip')
    assert.equal(f.vm.progress, 100)
    assert.equal(f.vm.addStep, 1)
    f.vm.openAdd()
    assert.equal(f.vm.pendingFile, null)
  } finally { f.close() }
})

test('archive size and manifest errors keep the add step and never submit a bundle', async () => {
  const f = await fixture([], false, { issue: 'missingManifest' })
  try {
    f.vm.openAdd()
    f.vm.dropFile({ dataTransfer: { files: [{ name: 'large.zip', size: 257 * 1024 * 1024 }] } })
    assert.equal(f.vm.pendingFile, null)
    f.vm.chooseFile({ target: { files: [{ name: 'missing.zip', size: 32 }] } })
    await f.vm.handleAddPrimary()
    assert.equal(f.uploads.length, 0)
    assert.equal(f.vm.addStep, 0)
    assert.equal(f.vm.adding, true)
    assert.equal(f.vm.uploading, false)
    assert.deepEqual(f.errors, ['settings.sandbox.skillBundleTooLarge', 'settings.sandbox.skillBundleMissingManifest'])
  } finally { f.close() }
})

test('failed upload preserves the selected source for retry and shows no confirmation', async () => {
  const f = await fixture([], false, { register: async () => { throw new Error('Upload failed') } })
  try {
    f.vm.openAdd(); f.vm.source = 'https://example.com/skill'
    await f.vm.handleAddPrimary()
    assert.equal(f.vm.addStep, 0)
    assert.equal(f.vm.registeredCatalog, null)
    assert.equal(f.vm.source, 'https://example.com/skill')
    assert.equal(f.vm.uploading, false)
    assert.deepEqual(f.errors, ['Upload failed'])
  } finally { f.close() }
})

test('repeated actions while uploading cannot reset inputs or send a second request', async () => {
  let complete!: (value: unknown) => void
  const pending = new Promise(resolve => { complete = resolve })
  const f = await fixture([], false, { register: () => pending })
  try {
    f.vm.openAdd(); f.vm.source = 'https://example.com/skill'
    const upload = f.vm.handleAddPrimary()
    await f.vm.handleAddPrimary(); f.vm.openAdd()
    f.vm.dropFile({ dataTransfer: { files: [{ name: 'other.zip', size: 1 }] } })
    assert.equal(f.uploads.length, 1)
    assert.equal(f.vm.pendingFile, null)
    assert.equal(f.vm.source, 'https://example.com/skill')
    complete({ data: { id: 'added', name: 'Added skill' } })
    await upload
    assert.equal(f.vm.addStep, 1)
  } finally { f.close() }
})

test('confirmation reads platform sandbox metadata without binding or retaining credentials', async () => {
  let response = { data: [
    { id: 'platform-docker', name: 'Platform Docker', description: 'Managed runtime', sandbox_type: 'docker', config: { api_key: 'masked' } },
    { id: 'policy', name: 'Policy', sandbox_type: 'disabled' },
  ], workspace_scripts_disabled: false }
  const f = await fixture([], false, { sandboxes: async () => response })
  try {
    f.vm.openAdd()
    await f.vm.loadSandboxConfigs()
    assert.deepEqual(JSON.parse(JSON.stringify(f.vm.sandboxConfigs)), [
      { id: 'platform-docker', name: 'Platform Docker', description: 'Managed runtime', sandbox_type: 'docker' },
    ])
    assert.equal(f.vm.sandboxLoadFailed, false)
    assert.equal(f.vm.sandboxScriptsDisabled, false)
    assert.equal(f.uploads.length, 0)
    response = { data: [response.data[0]!], workspace_scripts_disabled: true }
    await f.vm.loadSandboxConfigs()
    assert.equal(f.vm.sandboxScriptsDisabled, true)
    response = { data: [], workspace_scripts_disabled: false }
    await f.vm.loadSandboxConfigs()
    assert.equal(f.vm.sandboxConfigs.length, 0)
  } finally { f.close() }
})

test('sandbox read failure does not block skill upload or claim an administrator configured it', async () => {
  const f = await fixture([], false, { sandboxes: async () => { throw new Error('Unavailable') } })
  try {
    f.vm.openAdd()
    await f.vm.loadSandboxConfigs()
    assert.equal(f.vm.sandboxLoadFailed, true)
    assert.equal(f.vm.sandboxConfigs.length, 0)
    f.vm.source = 'https://example.com/skill'
    await f.vm.handleAddPrimary()
    assert.equal(f.vm.addStep, 1)
    assert.equal(f.uploads.length, 1)
    assert.deepEqual(f.errors, [])
  } finally { f.close() }
})

const rows = (vm: any) => Array.from(vm.groups).flatMap((group: any) => Array.from(group.rows)) as any[]
const ids = (vm: any) => rows(vm).map(row => row.id)

test('skill search matches names and descriptions without changing order or row identity', async () => {
  const data = [item('财务 Report', ['ready']), item('未安装'), item('mixed', ['ready', 'failed'])]
  data[2]!.description = '财务 REPORT'
  const f = await fixture(data)
  try {
    f.vm.query = ' 财务 report '
    assert.deepEqual(ids(f.vm), ['财务 Report', 'mixed'])
    assert.equal(rows(f.vm)[1], f.vm.catalog[2])
    f.vm.viewFiles(rows(f.vm)[1])
    assert.equal(f.vm.selected.id, 'mixed')
    assert.equal(f.vm.catalog.length, 3)
    f.vm.query = 'missing'
    assert.deepEqual(ids(f.vm), [])
    f.vm.query = '  '
    assert.deepEqual(ids(f.vm), data.map(row => row.id))
  } finally { f.close() }
})

for (const host of [false, true]) {
  test(`skill search updates on catalog reload (${host ? 'Lite' : 'Standard'})`, async () => {
    const f = await fixture([item('report'), item('other')], host)
    try {
      f.vm.query = 'report'
      assert.deepEqual(ids(f.vm), ['report'])
      const updated = item('new')
      updated.description = 'Report tools'
      await f.reload([item('other'), updated])
      assert.deepEqual(ids(f.vm), ['new'])
      assert.equal(f.vm.query, 'report')
      await f.reload([])
      assert.deepEqual(ids(f.vm), [])
    } finally { f.close() }
  })
}
