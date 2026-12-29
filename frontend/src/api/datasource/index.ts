import { get, post, put, del } from '../../utils/request'

// --- Types ---

export interface DataSource {
  id: string
  tenant_id: number
  knowledge_base_id: string
  name: string
  type: string
  config: any
  feishu_user_auth?: boolean
  feishu_revalidation_required?: boolean
  sync_schedule: string
  sync_mode: 'incremental' | 'full'
  status: 'active' | 'paused' | 'error'
  conflict_strategy: 'overwrite' | 'skip'
  sync_deletions: boolean
  last_sync_at: string | null
  last_sync_result: any
  error_message: string
  // Single-field "credentials" map from the main response — DataSource
  // credentials are a per-connector atomic set.
  credentials?: { credentials: { configured: boolean } }
  created_at: string
  updated_at: string
  latest_sync_log?: SyncLog
}

/**
 * One user-facing failure sample. The backend sends a stable i18n `code`
 * (+ interpolation `params`) so the UI localises it to the viewer's language;
 * `message` is a fallback when no i18n key exists (old logs decode into it).
 */
export interface SyncItemError {
  title?: string
  code?: string
  params?: Record<string, string>
  message?: string
}

export interface SyncResultDetail {
  total?: number
  created?: number
  updated?: number
  deleted?: number
  skipped?: number
  failed?: number
  /** Per-item failure samples (capped); localised in the sync-log drawer. */
  errors?: SyncItemError[]
}

export interface SyncLog {
  id: string
  data_source_id: string
  status: 'running' | 'success' | 'partial' | 'failed' | 'canceled'
  started_at: string
  finished_at: string | null
  items_total: number
  items_created: number
  items_updated: number
  items_deleted: number
  items_skipped: number
  items_failed: number
  error_message: string
  result?: SyncResultDetail
}

export interface ConnectorMeta {
  type: string
  name: string
  description: string
  icon: string
  priority: number
  auth_type: string
  capabilities: string[]
}

export interface Resource {
  external_id: string
  name: string
  type: string
  description: string
  url: string
  parent_id?: string
  has_children?: boolean
  /** Connector-specific hints, e.g. Confluence Cloud's top-level-container limitation. */
  metadata?: Record<string, any>
}

// --- API calls ---

export function getConnectorTypes() {
  return get('/api/v1/datasource/types')
}

export function listDataSources(kbId: string) {
  return get(`/api/v1/datasource?kb_id=${encodeURIComponent(kbId)}`)
}

export function getDataSource(id: string) {
  return get(`/api/v1/datasource/${id}`)
}

export function createDataSource(data: Partial<DataSource>) {
  return post('/api/v1/datasource', data)
}

export function updateDataSource(id: string, data: Partial<DataSource>) {
  return put(`/api/v1/datasource/${id}`, data)
}

export function deleteDataSource(id: string) {
  return del(`/api/v1/datasource/${id}`)
}

export function validateConnection(id: string) {
  return post(`/api/v1/datasource/${id}/validate`, {})
}

// Validate credentials without persisting (during creation or credential replacement).
export function validateCredentials(type: string, credentials: Record<string, any>) {
  return post('/api/v1/datasource/validate-credentials', { type, credentials })
}

export function validateFeishuWikiParent(
  parentUrl: string,
  authorization: FeishuWikiAppInput,
) {
  return post<{ data: Resource }>('/api/v1/datasource/validate-feishu-wiki-parent', {
    parent_url: parentUrl,
    ...authorization,
  }, { timeout: 120000 })
}

export type FeishuWikiLinkMode = 'children' | 'single_page'

export function validateFeishuWikiParents(
  parentUrls: string[], authorization: FeishuWikiAppInput, linkModes?: FeishuWikiLinkMode[],
) {
  return post<{ data: Resource[] }>('/api/v1/datasource/validate-feishu-wiki-parent', {
    parent_urls: parentUrls,
    link_modes: linkModes,
    ...authorization,
  }, { timeout: 120000 })
}

export interface FeishuWikiAuthorization {
  enabled: boolean
  authorized: boolean
  account_name?: string
  browser?: boolean
}

export interface FeishuWikiAppInput {
  knowledge_base_id: string
  data_source_id?: string
  credentials?: { app_id: string; app_secret: string }
}

export interface FeishuWikiDeviceChallenge {
  attempt: string
  verification_url: string
  user_code: string
  expires_in: number
  poll_after: number
}

export interface FeishuWikiBrowserChallenge {
  attempt: string
  authorization_url: string
  expires_in: number
  poll_after: number
}

export function getFeishuWikiAuthorization(app: FeishuWikiAppInput) {
  return post<FeishuWikiAuthorization>('/api/v1/feishu-wiki-oauth/status', app)
}

export function startFeishuWikiAuthorization(app: FeishuWikiAppInput) {
  return post<FeishuWikiDeviceChallenge | FeishuWikiBrowserChallenge>('/api/v1/feishu-wiki-oauth/start', app)
}

export function pollFeishuWikiAuthorization(attempt: string) {
  return post<{
    state: 'pending' | 'authorized' | 'expired' | 'denied' | 'failed';
    account_name?: string; poll_after?: number; message?: string;
  }>('/api/v1/feishu-wiki-oauth/poll', { attempt })
}

// listResources lists selectable resources for a data source. Pass parentId to
// lazily load the direct children of a resource (e.g. expanding a Feishu wiki
// space/node), which avoids traversing the whole tree up front.
export function listResources(id: string, parentId?: string) {
  const query = parentId ? `?parent_id=${encodeURIComponent(parentId)}` : ''
  return get(`/api/v1/datasource/${id}/resources${query}`, { timeout: 120000 })
}

// resolveResourceAncestors returns the ExternalIDs of every parent that must be
// expanded to reveal the given (possibly deeply nested) selections in a lazily
// loaded picker. Used when editing a data source to restore an existing selection.
export function resolveResourceAncestors(id: string, resourceIds: string[]) {
  return post(`/api/v1/datasource/${id}/resource-ancestors`, { resource_ids: resourceIds }, { timeout: 120000 })
}

export function triggerSync(id: string) {
  return post(`/api/v1/datasource/${id}/sync`, {})
}

export function pauseDataSource(id: string) {
  return post(`/api/v1/datasource/${id}/pause`, {})
}

export function resumeDataSource(id: string) {
  return post(`/api/v1/datasource/${id}/resume`, {})
}

export function getSyncLogs(id: string, limit = 20, offset = 0) {
  return get(`/api/v1/datasource/${id}/logs?limit=${limit}&offset=${offset}`)
}

// ----------------------------------------------------------------------------
// Data source credential subresource. Unlike the other three resources,
// DataSource exposes a single logical field "credentials" because connector
// auth is a per-connector atomic map. See internal/handler/dto/datasource.go.
// ----------------------------------------------------------------------------

export interface DataSourceCredentialsResponse {
  fields: {
    credentials: { configured: boolean }
  }
}

export async function putDataSourceCredentials(
  id: string,
  credentials: Record<string, unknown>,
): Promise<DataSourceCredentialsResponse> {
  const response: any = await put(`/api/v1/datasource/${id}/credentials`, { credentials })
  return (response.data ?? response) as DataSourceCredentialsResponse
}

export async function deleteDataSourceCredentials(id: string): Promise<void> {
  await del(`/api/v1/datasource/${id}/credentials/credentials`)
}
