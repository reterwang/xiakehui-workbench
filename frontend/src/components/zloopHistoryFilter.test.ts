import assert from 'node:assert/strict'
import { test } from 'node:test'
import { zloopHistoryWindow } from './zloopHistoryFilter'

test('Zloop history ranges include today and use an exclusive end date', () => {
  const now = new Date(2026, 10, 26, 15)
  const end = new Date(2026, 10, 27).toISOString()
  assert.deepEqual(zloopHistoryWindow('30', '', '', now), { from: new Date(2026, 9, 28).toISOString(), to: end })
  assert.deepEqual(zloopHistoryWindow('7', '', '', now), { from: new Date(2026, 10, 20).toISOString(), to: end })
  assert.deepEqual(zloopHistoryWindow('custom', '2026-11-26', '2026-11-26'), {
    from: new Date(2026, 10, 26).toISOString(), to: end,
  })
})

test('Zloop history rejects incomplete, inverted or overly broad filters', () => {
  assert.equal(zloopHistoryWindow('custom', '', '2026-11-26'), null)
  assert.equal(zloopHistoryWindow('custom', '2026-11-27', '2026-11-26'), null)
  assert.equal(zloopHistoryWindow('custom', '2026-06-01', '2026-11-26'), null)
})
