import { del, get, post } from '@/utils/request'

interface ShareResponse<T> {
  success: boolean
  data: T
}

export interface SessionShareInfo {
  id: string
  created_at: string
}

export interface SharedConversation {
  title: string
  messages: { role: 'user' | 'assistant'; content: string }[]
  shared_at: string
}

function shareSettingsPath(sessionId: string) {
  return `/api/v1/sessions/${encodeURIComponent(sessionId)}/share`
}

export function fetchSessionShare(sessionId: string) {
  return get<ShareResponse<SessionShareInfo | null>>(shareSettingsPath(sessionId))
}

export function createSessionShare(sessionId: string) {
  return post<ShareResponse<SessionShareInfo>>(shareSettingsPath(sessionId), {})
}

export function revokeSessionShare(sessionId: string) {
  return del<{ success: boolean }>(shareSettingsPath(sessionId))
}

export function readSessionShare(shareId: string) {
  return get<ShareResponse<SharedConversation>>(`/api/v1/session-shares/${encodeURIComponent(shareId)}`)
}
