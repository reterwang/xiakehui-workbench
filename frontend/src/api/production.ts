import { get, post, put } from '@/utils/request'

export interface ProductionDocument {
  id: string; library_id: string; status: string; title: string; body: string; source_url: string; source_id: string;
  source_version: string; source_path: string; document_type: string; domain: string;
  scenario: string; document_time: string; hash: string; created_at: string;
}
export interface ProductionLibrary { id: string; name: string; description: string; created_at: string; document_count: number }
export interface ProductionBlock {
  id: number; start_byte: number; end_byte: number; chapter: string; text: string;
}
export interface ProductionCandidate { name: string; definition: string; reason: string }
export interface ProductionGoodCase {
  text: string; source_title: string; source_section: string; source_url: string; why: string;
}
export interface ProductionUnit {
  id: string; start_block: number; end_block: number; tags: string[];
  candidates: ProductionCandidate[];
}
export interface ProductionTag {
  id: string; key: string; name: string; definition: string; example: string; good_cases: ProductionGoodCase[];
  status: 'active' | 'candidate' | 'rejected' | 'merged'; reason: string; run_id: string;
  unit_id: string; evidence: string; source_title: string; reviewer: string; review_note: string; created_at: string;
}
export interface ProductionRun {
  id: string; document_id: string; model_id: string;
  status: 'queued' | 'running' | 'succeeded' | 'failed'; error: string;
  progress: number; dictionary_hash: string; revision: number;
  created_at: string; updated_at: string;
}
export interface ProductionEdit { id: string; actor: string; revision: number; units_json: string; created_at: string }
export interface ProductionDetail {
  document: ProductionDocument; blocks: ProductionBlock[]; runs: ProductionRun[];
  units: ProductionUnit[]; dictionary: ProductionTag[]; edits: ProductionEdit[];
}
async function data<T>(request: Promise<{ success: boolean; data: T }>): Promise<T> {
  const response = await request
  if (!response.success) throw new Error('请求未完成')
  return response.data
}
const base = '/api/v1/production'
export const productionAPI = {
  libraries: () => data(get<{ success: boolean; data: ProductionLibrary[] }>(`${base}/libraries`)),
  createLibrary: (name: string, description: string) => data(post<{ success: boolean; data: ProductionLibrary }>(`${base}/libraries`, { name, description })),
  list: (libraryId = '') => data(get<{ success: boolean; data: ProductionDocument[] }>(`${base}/documents`, { params: { library_id: libraryId } })),
  import: (document: Partial<ProductionDocument>) => data(post<{ success: boolean; data: ProductionDocument }>(`${base}/documents`, document)),
  detail: (id: string, runId = '') => data(get<{ success: boolean; data: ProductionDetail }>(`${base}/documents/${id}`, { params: { run_id: runId } })),
  start: (id: string, modelId: string) => data(post<{ success: boolean; data: ProductionRun }>(`${base}/documents/${id}/runs`, { model_id: modelId })),
  tags: () => data(get<{ success: boolean; data: ProductionTag[] }>(`${base}/tags`)),
  updateTag: (id: string, name: string, definition: string, goodCases: ProductionGoodCase[]) => data(put<{ success: boolean; data: boolean }>(`${base}/tags/${id}`, { name, definition, good_cases: goodCases })),
  review: (id: string, decision: string, note: string, key: string, example: string) => data(post<{ success: boolean; data: boolean }>(`${base}/tags/${id}/review`, { decision, note, key, example })),
  edit: (id: string, revision: number, units: ProductionUnit[]) => data(put<{ success: boolean; data: boolean }>(`${base}/runs/${id}/units`, { revision, units })),
  export: (id: string, runId: string) => data(get<{ success: boolean; data: Record<string, unknown> }>(`${base}/documents/${id}/export`, { params: { run_id: runId } })),
}
