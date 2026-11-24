import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { SessionFolder } from '@/api/chat'
import { partitionWebSessions, type SidebarChat } from './sessionSidebarTree'

const folders: SessionFolder[] = [
  { id: 'project', name: 'Project', pinned_at: null, archived_at: null },
  { id: 'archive', name: 'Archive', pinned_at: '2026-01-01', archived_at: '2026-01-02' },
]

function session(id: string, props: Partial<SidebarChat> = {}): SidebarChat {
  return { id, title: id, path: `chat/${id}`, ...props }
}

test('pinned conversations appear once at top level, regardless of project', () => {
  const pinned = session('pinned', { folder_id: 'project', is_pinned: true })
  const projectChild = session('child', { folder_id: 'project' })
  const unfiled = session('recent')
  assert.deepEqual(partitionWebSessions([pinned, projectChild, unfiled], folders, false), {
    pinned: [pinned], projects: [{ folder: folders[0], sessions: [projectChild] }], unfiled: [unfiled],
  })
})

test('archive groups retain archived project children and independently archived conversations', () => {
  const projectChild = session('child', { folder_id: 'archive', is_pinned: true })
  const separatelyArchived = session('separate', { folder_id: 'project', archived_at: '2026-01-02' })
  assert.deepEqual(partitionWebSessions([projectChild, separatelyArchived], folders, true), {
    pinned: [], projects: [{ folder: folders[1], sessions: [projectChild] }], unfiled: [separatelyArchived],
  })
})
