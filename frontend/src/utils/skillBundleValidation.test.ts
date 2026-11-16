import assert from 'node:assert/strict'
import test from 'node:test'
import JSZip from 'jszip'
import { checkSkillBundle } from './skillBundleValidation'

async function archive(files: Record<string, string>) {
  const zip = new JSZip()
  for (const [path, content] of Object.entries(files)) zip.file(path, content)
  return new Blob([await zip.generateAsync({ type: 'arraybuffer' })])
}

test('accepts a root manifest and a manifest inside a skill directory', async () => {
  for (const path of ['SKILL.md', 'upload-check/SKILL.md', 'package/skills/upload-check/SKILL.md']) {
    assert.equal(await checkSkillBundle(await archive({ [path]: '# Skill' })), null)
  }
})

test('reports missing SKILL.md before sending a bundle to the server', async () => {
  const samples: Record<string, string>[] = [{ 'README.md': '# Not a skill' }, { 'skill.md': '# Wrong case' }, { 'SKILL.md/': '' }]
  for (const files of samples) {
    assert.equal(await checkSkillBundle(await archive(files)), 'missingManifest')
  }
})

test('rejects renamed text, empty files and truncated ZIP archives', async () => {
  const valid = await archive({ 'SKILL.md': '# Skill' })
  for (const blob of [new Blob(['not a zip']), new Blob(), valid.slice(0, 15)]) {
    assert.equal(await checkSkillBundle(blob), 'invalidZip')
  }
})

test('leaves metadata validation to the server', async () => {
  assert.equal(await checkSkillBundle(await archive({ 'SKILL.md': 'not valid skill metadata' })), null)
})
