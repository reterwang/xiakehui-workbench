import { del, get, getDown, post } from '@/utils/request'
import type { FeishuWikiBrowserChallenge, FeishuWikiDeviceChallenge } from './datasource'

export interface FeishuConnectionStatus {
  enabled: boolean
  authorized: boolean
  account_name?: string
  scopes?: string[]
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
export const getFeishuConnection = (signal?: AbortSignal) =>
  get<FeishuConnectionStatus>('/api/v1/me/feishu', { signal })
export const startFeishuConnection = (signal?: AbortSignal) =>
  post<FeishuWikiDeviceChallenge | FeishuWikiBrowserChallenge>('/api/v1/me/feishu/start', {}, { signal, timeout: 45_000 })
export const pollFeishuConnection = (attempt: string, signal?: AbortSignal) =>
  post<{ state: string; account_name?: string; poll_after?: number; message?: string }>(
    '/api/v1/me/feishu/poll', { attempt }, { signal })
export const disconnectFeishuConnection = () => del('/api/v1/me/feishu')
export const listFeishuFiles = (signal?: AbortSignal) =>
  get<{ files: FeishuWorkspaceFile[] }>('/api/v1/me/feishu/files', { signal, timeout: 45_000 })
export const downloadFeishuFile = (path: string) =>
  getDown(`/api/v1/me/feishu/files?path=${encodeURIComponent(path)}`)
export const getFeishuPermissionTemplate = (signal?: AbortSignal) =>
  get<{ scopes: { user: string[] } }>('/api/v1/me/feishu/permissions', { signal })
