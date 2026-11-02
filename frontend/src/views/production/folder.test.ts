import assert from 'node:assert/strict'
import test from 'node:test'
import { folderMetadata } from './folder'

test('按方案提取资料类型和领域，保留更深的目录且不猜测场景', () => {
  assert.deepEqual(folderMetadata('04-会议纪要/商业化/2026/例会.md'), {
    title: '例会', document_type: '会议纪要', domain: '商业化', source_path: '04-会议纪要/商业化/2026',
  })
  assert.equal(folderMetadata('PRD/抢单/需求.TXT').document_type, 'PRD')
})
test('拒绝缺失领域、不支持格式及异常路径', () => {
  for (const path of ['会议纪要/文件.md', '会议纪要/商业化/文件.pdf', '会议纪要/../文件.md', '会议纪要//文件.md']) {
    assert.throws(() => folderMetadata(path))
  }
})
