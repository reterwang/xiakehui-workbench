import { del, get, post } from '@/utils/request'

export interface ZloopState {
  execution_mode: 'disabled' | 'mock' | 'live'
  history_import?: boolean
  skill_import?: boolean
  authorization: {
    status: 'unbound' | 'pending' | 'active' | 'reauth_required' | 'revoked'
    masked_account: string | null
    attempt_id: string | null
  }
  adapter: { status: 'ready' | 'disabled' }
  workspace: { enabled: boolean }
}

export interface ZloopAttempt {
  attempt_id: string
  status: 'pending' | 'verified' | 'failed' | 'cancelled' | 'expired'
  expires_at: number
  error_code: string | null
  authorize_url?: string
}

interface ZloopReply<Data> {
  data?: Data | null
  error?: { code: string } | null
  verification_url?: string
}

const endpoint = '/api/v1/zloop'

export interface ZloopBusinessDomain {
  id: string
  name: string
}

export const listZloopBusinessDomains = (signal: AbortSignal) =>
  get<ZloopReply<{ domains: ZloopBusinessDomain[] }>>(`${endpoint}/business-domains`, { signal, timeout: 50_000 })

export interface ZloopHistoryFilter {
  from: string
  to: string
  keyword: string
}

export interface ZloopHistoryItem {
  key: string
  handle: string
  title: string
  source: string
  updated_at: string
  imported: boolean
}

export interface ZloopHistoryImport {
  status: 'success' | 'skipped'
  session_id: string
}

export const listZloopHistory = (filters: ZloopHistoryFilter, cursor: string, signal: AbortSignal) =>
  post<ZloopReply<{ items: ZloopHistoryItem[]; next_cursor: string }>>(`${endpoint}/history/candidates`,
    { ...filters, cursor }, { signal, timeout: 48_000 })

export const importZloopHistory = (handle: string, signal: AbortSignal) =>
  post<ZloopReply<ZloopHistoryImport>>(`${endpoint}/history/import`, { handle }, { signal, timeout: 80_000 })

export interface ZloopSkillItem {
  key: string
  handle?: string
  name: string
  description: string
  version: number
  source?: 'mine' | 'shared' | 'plaza'
  status: 'available' | 'imported' | 'name_conflict'
}

export const listZloopSkills = (page: number, keyword: string, signal: AbortSignal) =>
  post<ZloopReply<{ items: ZloopSkillItem[]; next_page: number }>>(`${endpoint}/skills/candidates`,
    { page, keyword }, { signal, timeout: 48_000 })

export const importZloopSkill = (handle: string, signal: AbortSignal) =>
  post<ZloopReply<{ status: 'success' | 'skipped' }>>(`${endpoint}/skills/import`, { handle }, { signal, timeout: 75_000 })

export const getZloopStatus = (signal: AbortSignal) =>
  get<ZloopReply<ZloopState> & { available: boolean }>(`${endpoint}/me`, { signal })

export const startZloopBinding = (signal: AbortSignal) =>
  post<ZloopReply<ZloopAttempt>>(`${endpoint}/binding-attempts`, {}, {
    signal,
    headers: { 'X-WeKnora-SSO': '1' },
  })

export const getZloopAttempt = (id: string, signal: AbortSignal) =>
  get<ZloopReply<ZloopAttempt>>(`${endpoint}/binding-attempts/${encodeURIComponent(id)}`, { signal })

export const checkZloopConnection = (signal: AbortSignal) =>
  post<ZloopReply<ZloopState>>(`${endpoint}/check-connection`, {}, { signal, timeout: 45_000 })

export const revokeZloopBinding = () => del<ZloopReply<ZloopState>>(`${endpoint}/binding`)
