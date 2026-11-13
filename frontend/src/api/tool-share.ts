import { get, post, del } from '@/utils/request'

export type SharedToolKind = 'skill' | 'mcp'
export interface SharedTool {
  id: string
  organization_id: string
  resource_type: SharedToolKind
  resource_id: string
  source_tenant_id: number
  source_tenant_name: string
  name: string
  description: string
  available: boolean
  can_remove: boolean
}
export function listToolShares(orgId: string) {
  return get<{ data: SharedTool[] }>(`/api/v1/organizations/${orgId}/tool-shares`)
}
export function shareTool(orgId: string, kind: SharedToolKind, id: string) {
  return post(`/api/v1/organizations/${orgId}/tool-shares`, { resource_type: kind, resource_id: id })
}
export function removeToolShare(orgId: string, id: string) {
  return del(`/api/v1/organizations/${orgId}/tool-shares/${id}`)
}
