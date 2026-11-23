import {
  getMessageList,
  pinSession,
  unpinSession,
  updateSession,
  updateSessionArchive,
  updateSessionFolder,
} from '@/api/chat'
import { copyToClipboard } from '@/utils/clipboard'
import { buildSessionMarkdown, collectAllSessionMessages } from '@/utils/sessionMarkdown'

export const SESSION_MUTATION_EVENT = 'weknora:session-mutation'

export interface SessionMutationPatch {
  title?: string
  is_pinned?: boolean
  pinned_at?: string | null
  archived_at?: string | null
  folder_id?: string | null
}

export interface SessionMutationDetail {
  sessionId: string
  patch?: SessionMutationPatch
}

export function notifySessionMutation(detail: SessionMutationDetail): void {
  if (typeof window === 'undefined') return
  window.dispatchEvent(new CustomEvent<SessionMutationDetail>(SESSION_MUTATION_EVENT, { detail }))
}

function ensureSuccess(response: any): any {
  if (!response?.success) {
    throw new Error(response?.message || 'session mutation failed')
  }
  return response
}

export async function renameSession(
  sessionId: string,
  title: string,
  description = '',
): Promise<any> {
  const response = ensureSuccess(await updateSession(sessionId, { title, description }))
  const nextTitle = response.data?.title || title
  notifySessionMutation({ sessionId, patch: { title: nextTitle } })
  return response.data
}

export async function setSessionPinned(sessionId: string, pinned: boolean): Promise<void> {
  const response = ensureSuccess(pinned ? await pinSession(sessionId) : await unpinSession(sessionId))
  notifySessionMutation({
    sessionId,
    patch: {
      is_pinned: pinned,
      pinned_at: pinned ? new Date().toISOString() : null,
    },
  })
}

export async function setSessionArchived(sessionId: string, archived: boolean): Promise<void> {
  const response = ensureSuccess(await updateSessionArchive(sessionId, archived))
  notifySessionMutation({ sessionId, patch: { archived_at: response.data.archived_at } })
}

export async function moveSessionToFolder(sessionId: string, folderId: string): Promise<void> {
  ensureSuccess(await updateSessionFolder(sessionId, folderId))
  notifySessionMutation({ sessionId, patch: { folder_id: folderId || null } })
}

export async function copySessionMarkdown(sessionId: string, title: string, translate: (key: string) => string): Promise<void> {
  const messages = await collectAllSessionMessages(async (beforeTime, limit) => {
    const response = ensureSuccess(await getMessageList({ session_id: sessionId, created_at: beforeTime, limit }))
    if (!Array.isArray(response.data)) throw new Error('failed to load session messages')
    return response.data
  })
  const markdown = buildSessionMarkdown({
    sessionId,
    title,
    messages,
    labels: {
      sessionId: translate('chatHeader.markdown.sessionId'),
      exportedAt: translate('chatHeader.markdown.exportedAt'),
      user: translate('chatHeader.markdown.user'),
      assistant: translate('chatHeader.markdown.assistant'),
      attachments: translate('chatHeader.markdown.attachments'),
      references: translate('chatHeader.markdown.references'),
    },
  })
  if (!await copyToClipboard(markdown)) throw new Error('clipboard unavailable')
}
