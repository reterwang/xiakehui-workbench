import { get, post } from '@/utils/request'
import { withKnowledgeReadContext, type KnowledgeReadOptions } from './knowledgeReadOptions'

export interface ProcessingStep {
  id: string
  name: string
  status: string
  error?: string
  retryable: boolean
  recovered: boolean
  updated_at: string
  retried: number
  max_retry: number
  auto_retry: boolean
}
export interface ProcessingTask {
  id: string
  title: string
  source: string
  batch: string
  batch_label: string
  state: string
  parse_status: string
  attempt: number
  failed_steps: number
  retryable_steps: number
  retry_count: number
  steps: ProcessingStep[]
  history_available: boolean
  created_at: string
  updated_at: string
}
export interface ProcessingPage {
  tasks: ProcessingTask[]
  total: number
  page: number
  page_size: number
  counts: Record<string, number>
  batches: Record<string, string>
}
export interface ProcessingResult {
  success: boolean
  data: ProcessingPage
  can_retry: boolean
}
export function listProcessingTasks(id: string, params: Record<string, string | number>, context: KnowledgeReadOptions = {}) {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) if (value !== '') query.set(key, String(value))
  return get(withKnowledgeReadContext(`/api/v1/knowledge-bases/${encodeURIComponent(id)}/processing-tasks?${query}`, context)) as unknown as Promise<ProcessingResult>
}
export function retryProcessingTasks(id: string, knowledgeIDs: string[], stepID = '') {
  return post(`/api/v1/knowledge-bases/${encodeURIComponent(id)}/processing-tasks/retry`, {
    knowledge_ids: knowledgeIDs, step_id: stepID,
  }) as unknown as Promise<{data: {knowledge_id: string; accepted: boolean; error?: string}[]}>
}
