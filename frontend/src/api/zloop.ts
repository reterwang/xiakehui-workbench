import { del, get, post } from '@/utils/request'

export interface ZloopState {
  execution_mode: 'disabled' | 'mock' | 'live'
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
