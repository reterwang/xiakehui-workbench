import { del, get, getDown, post } from '@/utils/request'
import type { FeishuWikiBrowserChallenge, FeishuWikiDeviceChallenge } from './datasource'

export interface FeishuConnectionStatus {
  enabled: boolean
  authorized: boolean
  account_name?: string
  scopes?: string[]
  available_user_scopes?: string[]
  required_scopes: string[]
  missing_scopes: string[]
  application_missing_scopes: string[]
  authorization_complete: boolean
  scope_check_error?: string
  browser: boolean
  cli_ready: boolean
  cli_version: string
}
export interface FeishuWorkspaceFile { path: string; size: number }
export interface FeishuConsentRequest { id: string; scope: string; expires_at: string }
export type FeishuConsentSelection = { mode: 'all' } | { mode: 'selected'; scopes: string[] }
export type FeishuConnectionChallenge = FeishuWikiDeviceChallenge | (FeishuWikiBrowserChallenge & { remaining_scopes?: string[] })
export const getFeishuConnection = (signal?: AbortSignal) =>
  get<FeishuConnectionStatus>('/api/v1/me/feishu', { signal })
export const startFeishuConnection = (selection: FeishuConsentSelection, signal?: AbortSignal) =>
  post<FeishuConnectionChallenge>('/api/v1/me/feishu/start', selection, { signal, timeout: 45_000 })
const consentPath = (id: string) => `/api/v1/me/feishu/authorization/${encodeURIComponent(id)}`
export const getFeishuConsentRequest = (id: string, signal?: AbortSignal) =>
  get<FeishuConsentRequest>(consentPath(id), { signal })
export const startFeishuConsentRequest = (id: string, signal?: AbortSignal) =>
  post<FeishuConnectionChallenge>(consentPath(id), {}, { signal, timeout: 45_000 })
export const pollFeishuConnection = (attempt: string, signal?: AbortSignal) =>
  post<{ state: string; account_name?: string; poll_after?: number; message?: string }>(
    '/api/v1/me/feishu/poll', { attempt }, { signal })
export const disconnectFeishuConnection = () => del('/api/v1/me/feishu')
export const listFeishuFiles = (signal?: AbortSignal) =>
  get<{ files: FeishuWorkspaceFile[] }>('/api/v1/me/feishu/files', { signal, timeout: 45_000 })
export const downloadFeishuFile = (path: string) =>
  getDown(`/api/v1/me/feishu/files?path=${encodeURIComponent(path)}`)
