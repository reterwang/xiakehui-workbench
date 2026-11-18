import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { transpileModule } from 'typescript'
import { normalizeSkillSelections, skillSelectionValue } from '../../utils/skillSelection'

const source = readFileSync(new URL('./AgentEditorModal.vue', import.meta.url), 'utf8')
const prune = source.match(/function pruneSelectedSkills\(\) \{[\s\S]*?\n\}/)?.[0]
assert.ok(prune)

function saveSelections(selected: string[], catalog: any[], ready = true): string[] {
  const formData = { value: { config: { selected_skills: [...selected] } } }
  const context = {
    formData, catalogReady: { value: ready }, catalogSkillRows: { value: catalog },
    normalizeSkillSelections, skillSelectionValue,
    isSkillBusy: (skill: any) => ['installing', 'removing'].includes(skill.installStatus),
  }
  runInNewContext(transpileModule(prune! + '\npruneSelectedSkills()', {}).outputText, context)
  return Array.from(formData.value.config.selected_skills)
}

const server = (name: string, id: string, extra = {}) => ({
  name, runtime_name: `${name}--${id}`, selectable: true, installed: true, installStatus: 'ready', ...extra,
})

test('selected server skills survive save, reload and a second save', () => {
  const catalog = [server('upload-check', 'first'), server('eli5', 'second')]
  const selected = catalog.map(skillSelectionValue)
  const saved = saveSelections(selected, catalog)
  assert.deepEqual(saved, selected)
  const reloaded = JSON.parse(JSON.stringify(saved))
  assert.deepEqual(saveSelections(reloaded, catalog), selected)
  assert.ok(catalog.every(skill => reloaded.includes(skillSelectionValue(skill))))
})

test('same-name resources retain only the exact selected identity', () => {
  const catalog = [server('report', 'mine'), server('report', 'shared')]
  assert.deepEqual(saveSelections(['report--shared'], catalog), ['report--shared'])
  assert.deepEqual(saveSelections(['report'], catalog), [])
})

test('unique legacy selections are translated to the checkbox identity', () => {
  const catalog = [server('upload-check', 'first'), { name: 'legacy-install', selectable: true }]
  assert.deepEqual(saveSelections(['upload-check', 'legacy-install'], catalog), ['upload-check--first', 'legacy-install'])
})

test('unavailable resources cannot be substituted with a different resource', () => {
  const catalog = [server('report', 'mine', { selectable: false, installStatus: 'disabled' }), server('report', 'shared')]
  assert.deepEqual(saveSelections(['report--mine', 'report', 'deleted'], catalog), [])
})

test('skill version changes and in-progress upgrades keep the chosen resource', () => {
  const catalog = [server('report', 'same', { version: '2.0' }), {
    name: 'legacy-upgrade', selectable: false, installed: true, installStatus: 'installing',
  }]
  assert.deepEqual(saveSelections(['report--same', 'legacy-upgrade'], catalog), ['report--same', 'legacy-upgrade'])
})

test('an unloaded catalog does not clear saved selections', () => {
  assert.deepEqual(saveSelections(['report--same'], [], false), ['report--same'])
})

test('normalizing mixed legacy and current identities does not duplicate a selection', () => {
  assert.deepEqual(normalizeSkillSelections(['report', 'report--same'], [server('report', 'same')]), ['report--same'])
})
