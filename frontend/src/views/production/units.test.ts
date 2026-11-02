import assert from 'node:assert/strict'
import test from 'node:test'
import { reactive } from 'vue'
import { mergeUnits, splitUnit, unitText } from './units'
import type { ProductionUnit } from '@/api/production'

const source = (): ProductionUnit[] => [
  { id: 'one', start_block: 1, end_block: 2, tags: ['Concept'], candidates: [] },
  { id: 'two', start_block: 3, end_block: 3, tags: ['Rule', 'Concept'], candidates: [{ name: '流程', definition: '步骤', reason: '依据' }] },
]
test('Vue reactive units can merge without rewriting text or mutating original results', () => {
  const original = reactive(source())
  const merged = mergeUnits(original, 0)
  assert.equal(merged.length, 1)
  assert.deepEqual(merged[0]?.tags, ['Concept', 'Rule'])
  assert.equal(merged[0]?.end_block, 3)
  assert.equal(merged[0]?.candidates.length, 1)
  assert.equal(original.length, 2)
  const blocks = ['中文🙂\n', '\n条件 A\n', '例外 B'].map((text, i) => ({ id: i + 1, text, start_byte: 0, end_byte: 0, chapter: '' }))
  assert.equal(unitText(merged[0]!, blocks), '中文🙂\n\n条件 A\n例外 B')
})
test('splitting keeps complete contiguous coverage and independent tag arrays', () => {
  const result = splitUnit(reactive(source()), 0, 1)
  assert.deepEqual(result.map(u => [u.start_block, u.end_block]), [[1, 1], [2, 2], [3, 3]])
  result[0]!.tags.push('Experience')
  assert.deepEqual(result[1]!.tags, ['Concept'])
  assert.equal(splitUnit(source(), 0, 99).length, 2)
})
test('merging retains all candidate evidence', () => {
  const units = source()
  for (const u of units) u.candidates = Array.from({ length: 3 }, (_, i) => ({ name: String(i), definition: '定义', reason: '依据' }))
  assert.equal(mergeUnits(units, 0)[0]?.candidates.length, 6)
})
