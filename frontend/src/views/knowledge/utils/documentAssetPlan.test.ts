import assert from 'node:assert/strict'
import test from 'node:test'
import { previewDocumentPackages } from './documentAssetPlan'

test('clean directory preview separates resources from the single main document', () => {
  assert.deepEqual(previewDocumentPackages([
    { name: 'Spec.md', webkitRelativePath: 'Spec/Spec.md' },
    { name: 'screen.png', webkitRelativePath: 'Spec/图片和附件/screen.png' },
    { name: 'fields.xlsx', webkitRelativePath: 'Spec/图片和附件/fields.xlsx' },
  ]), { packages: 1, ambiguous: 0, resources: 2 })
})

test('multiple mains and orphan resource folders require an assignment', () => {
  assert.deepEqual(previewDocumentPackages([
    { name: 'A.md', webkitRelativePath: 'Spec/A.md' },
    { name: 'B.md', webkitRelativePath: 'Spec/B.md' },
    { name: 'image.png', webkitRelativePath: 'Spec/图片和附件/image.png' },
    { name: 'orphan.png', webkitRelativePath: 'Unknown/图片和附件/orphan.png' },
  ]), { packages: 0, ambiguous: 2, resources: 2 })
})
