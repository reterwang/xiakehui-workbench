import type { SessionFolder } from '@/api/chat'
import type { SessionForGrouping } from './sessionGrouping'

export type SidebarChat = SessionForGrouping & { title: string; path: string }

export function partitionWebSessions(items: SidebarChat[], folders: SessionFolder[], archived: boolean) {
  const projects = new Map(folders.filter((folder) => Boolean(folder.archived_at) === archived)
    .map((folder) => [folder.id, { folder, sessions: [] as SidebarChat[] }]))
  const pinned: SidebarChat[] = []
  const unfiled: SidebarChat[] = []

  for (const item of items) {
    const project = item.folder_id ? projects.get(item.folder_id) : undefined
    if (!archived && item.is_pinned) pinned.push(item)
    else if (project) project.sessions.push(item)
    else unfiled.push(item)
  }

  return { projects: [...projects.values()], pinned, unfiled }
}
