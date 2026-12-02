import { post } from '@/utils/request'

export interface AssetRequest {
  document_ids?: string[]
  cursor?: string
  limit?: number
  upload_batch_id?: string
  clean_structure?: boolean
  assignments?: Record<string, string[]>
  asset_keyword?: string
}

export interface AssetReport {
  documents: string[]
  names: Record<string, string>
  links: Array<{ document_id: string; child_knowledge_id?: string; resource_id: string; kind: string; basis: string }>
  issues: Array<{ document_id: string; reference: string; reason: string }>
  unassigned: Array<{ id: string; title: string; folder: string }>
  next_cursor?: string
  token: string
  applied: boolean
}

export const previewDocumentAssets = (kbId: string, request: AssetRequest) =>
  post(`/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/knowledge/assets/preview`, request)
export const applyDocumentAssets = (kbId: string, request: AssetRequest, token: string) =>
  post(`/api/v1/knowledge-bases/${encodeURIComponent(kbId)}/knowledge/assets/apply`, { ...request, token })
