import assert from 'node:assert/strict'
import test from 'node:test'
import { groupToolResources } from '../../utils/toolResourceGroups.ts'

test('shared tools have exactly one group and preserve resource identities', () => {
  const builtin = { id: 'a', name: 'same', resource_group: 'builtin' }
  const privateTool = { id: 'b', name: 'same', resource_group: 'mine' }
  const shared = { id: 'c', name: 'same', resource_group: 'shared' }
  const groups = groupToolResources([builtin, privateTool, shared])
  assert.deepEqual(groups.map(group => group.rows.map(row => row.id)), [['a'], ['b'], ['c']])
  assert.equal(groups[2].rows[0], shared)
  shared.resource_group = 'mine'
  assert.deepEqual(groupToolResources([builtin, privateTool, shared]).map(group => group.rows.length), [1, 2, 0])
})
