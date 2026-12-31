import { fetchEventSource } from '@microsoft/fetch-event-source'
import { get, post, put, del } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'
import { extractStreamErrorMessage } from '@/views/evaluation/evalUtils'

export { extractStreamErrorMessage }

export interface AIEvalCapabilities {
  langfuse_enabled: boolean
  langfuse_ui_base_url?: string
  attribution_tags: string[]
}

export interface EvalTokenUsage {
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  cached_tokens?: number
  cache_read_tokens?: number
  cache_write_tokens?: number
  cache_miss_tokens?: number
  cache_reported?: boolean
}

export interface EvalAgentSnapshot {
  agent_id: string
  name: string
  agent_mode: string
  model_id?: string
  rerank_model_id?: string
  knowledge_base_ids?: string[]
  temperature?: number
  max_iterations?: number
  web_search_enabled?: boolean
}

export interface EvalRagHit {
  rank?: number
  chunk_id?: string
  knowledge_id?: string
  knowledge_title?: string
  engine?: string
  retriever?: string
  score: number
  vector_score?: number
  match_type?: string
  source_type?: string
  decision?: string
  reason?: string
  preview?: string
}

export interface EvalRerankItem {
  chunk_id?: string
  knowledge_id?: string
  knowledge_title?: string
  before_rank: number
  after_rank?: number
  rank_delta?: number
  retrieval_score: number
  rerank_score?: number
  decision: 'kept' | 'dropped' | 'fallback' | string
  reason?: string
  preview?: string
}

export interface EvalRagDetail {
  vector_hits: number
  keyword_hits: number
  total_initial_hits: number
  kept_after_filter: number
  filtered_out_count: number
  rerank_input_count?: number
  rerank_kept_count?: number
  rerank_dropped_count?: number
  top_score?: number
  avg_score?: number
  initial_hits?: EvalRagHit[]
  filtered_out_hits?: EvalRagHit[]
  rerank_comparisons?: EvalRerankItem[]
  final_hits?: EvalRagHit[]
  notes?: string[]
}

export interface EvalToolDetail {
  tool_name: string
  args?: unknown
  output?: unknown
  success: boolean
  error?: string
}

export interface EvalStep {
  step_id: string
  step_type: 'input' | 'query_rewrite' | 'memory_recall' | 'rag_retrieve' | 'rag_rerank' | 'agent_think' | 'tool_call' | 'final_answer' | string
  title: string
  status: 'ok' | 'warning' | 'error' | string
  start_offset_ms: number
  duration_ms: number
  model?: string
  input?: unknown
  output?: unknown
  token_usage?: EvalTokenUsage
  rag_detail?: EvalRagDetail
  tool_detail?: EvalToolDetail
  children?: EvalStep[]
  related_span_ids?: string[]
  error?: string
}

export interface RecordedSpan {
  span_id: string
  parent_span_id?: string
  trace_id: string
  name: string
  obs_type: 'trace' | 'span' | 'generation' | string
  model?: string
  start_time: string
  end_time?: string
  duration_ms: number
  ttft_ms?: number
  input?: unknown
  output?: unknown
  metadata?: Record<string, unknown>
  model_parameters?: Record<string, unknown>
  usage?: {
    input?: number
    output?: number
    total?: number
    cache_read_input_tokens?: number
  }
  error?: string
  truncated?: boolean
}

export interface EvalRuleMetrics {
  total_duration_ms: number
  retrieval_duration_ms: number
  rerank_duration_ms: number
  llm_duration_ms: number
  tool_duration_ms: number
  total_tokens: number
  prompt_tokens: number
  completion_tokens: number
  cached_tokens?: number
  cache_hit_rate?: number
  vector_hits: number
  keyword_hits: number
  initial_rag_hits: number
  filtered_out_count: number
  filter_drop_rate?: number
  rerank_kept_count: number
  rerank_dropped_count: number
  rerank_keep_rate?: number
  top_rag_score?: number
  avg_rag_score?: number
  tool_call_count: number
  tool_error_count: number
  hit_at_k?: number | null
  source_precision?: number | null
  source_recall?: number | null
  source_mrr?: number | null
  tool_hit_rate?: number | null
  rouge_l?: number | null
  bleu_1?: number | null
  stage_duration_ratios?: Record<string, number>
}

export interface EvalStepJudge {
  step_id?: string
  dimension: string
  label?: string
  score: number
  verdict: 'good' | 'warning' | 'poor' | string
  reason: string
  suggestion?: string
}

export interface EvalJudgeResult {
  overall_score: number
  summary: string
  suggestions?: string[]
  step_evaluations?: EvalStepJudge[]
  judge_model_id?: string
  judge_model_name?: string
  evaluated_at?: string
}

export interface EvalRunSummary {
  total_cases: number
  completed_cases: number
  failed_cases: number
  avg_judge_score?: number | null
  avg_duration_ms: number
  avg_ttft_ms: number
  avg_tokens: number
  avg_hit_at_k?: number | null
  avg_source_recall?: number | null
  avg_rouge_l?: number | null
  dimension_avg_scores?: Record<string, number>
  human_pass_count: number
  human_fail_count: number
  human_review_count: number
  human_pass_rate?: number | null
  attribution_counts?: Record<string, number>
}

export interface AIEvalDataset {
  id: string
  tenant_id: number
  name: string
  description: string
  tags: string[]
  created_by: string
  case_count: number
  created_at: string
  updated_at: string
}

export interface AIEvalCase {
  id: string
  tenant_id: number
  dataset_id: string
  seq_no: number
  query: string
  expected_answer: string
  expected_sources: string[]
  expected_tools: string[]
  tags: string[]
  source_session_id: string
  source_message_id: string
  metadata?: Record<string, unknown>
  created_at: string
  updated_at: string
}

export interface AIEvalRun {
  id: string
  tenant_id: number
  run_type: 'single' | 'batch' | 'replay' | 'web_chat' | 'mcp_call' | string
  name: string
  dataset_id: string
  dataset_name?: string
  source_session_id?: string
  agent_id: string
  agent_snapshot?: EvalAgentSnapshot
  judge_enabled: boolean
  judge_model_id: string
  status: 'pending' | 'running' | 'completed' | 'failed' | 'cancelled' | string
  total_cases: number
  completed_cases: number
  failed_cases: number
  summary_metrics?: EvalRunSummary
  error_message: string
  created_by: string
  started_at?: string
  finished_at?: string
  created_at: string
  updated_at: string
}

export interface AIEvalResult {
  id: string
  tenant_id: number
  run_id: string
  case_id: string
  seq_no: number
  query: string
  expected_answer: string
  expected_sources: string[]
  expected_tools: string[]
  actual_answer: string
  status: string
  error_message: string
  trace_id: string
  trace_completeness: 'full' | 'message_summary' | string
  langfuse_trace_url?: string
  source_session_id: string
  source_message_id: string
  duration_ms: number
  ttft_ms: number
  token_usage?: EvalTokenUsage
  steps: EvalStep[]
  raw_spans?: RecordedSpan[]
  rule_metrics?: EvalRuleMetrics
  judge_status: string
  judge_result?: EvalJudgeResult
  human_verdict: '' | 'pass' | 'fail' | 'needs_review' | string
  human_score?: number | null
  human_attribution_tags: string[]
  human_note: string
  human_reviewed_by: string
  human_reviewed_at?: string
  langfuse_synced_at?: string
  created_at: string
  updated_at: string
}

export interface EvalCaseCompareItem {
  key: string
  case_id?: string
  query: string
  base_result_id?: string
  target_result_id?: string
  base_score?: number | null
  target_score?: number | null
  score_delta?: number | null
  base_duration_ms: number
  target_duration_ms: number
  duration_delta_ms: number
  base_tokens: number
  target_tokens: number
  base_answer?: string
  target_answer?: string
  base_verdict?: string
  target_verdict?: string
}

export interface EvalRunCompareResult {
  base_run: AIEvalRun
  target_run: AIEvalRun
  score_delta?: number | null
  duration_delta_ms: number
  tokens_delta: number
  items: EvalCaseCompareItem[]
}

export interface EvalCasePayload {
  query: string
  expected_answer?: string
  expected_sources?: string[]
  expected_tools?: string[]
  tags?: string[]
  source_session_id?: string
  source_message_id?: string
}

export interface EvalSingleRunPayload {
  agent_id: string
  model_id?: string
  knowledge_base_ids?: string[]
  query: string
  expected_answer?: string
  expected_sources?: string[]
  expected_tools?: string[]
  judge_enabled?: boolean
  judge_model_id?: string
  web_search_enabled?: boolean
  source_session_id?: string
  source_message_id?: string
}

export interface EvalReplayPayload {
  session_id: string
  message_id: string
  rerun?: boolean
  agent_id?: string
  model_id?: string
  knowledge_base_ids?: string[]
  judge_enabled?: boolean
  judge_model_id?: string
}

export interface EvalReplaySessionItem {
  id: string
  title: string
  source: 'web' | 'mcp' | string
  mcp_endpoint_id?: string
  mcp_endpoint_name?: string
  updated_at: string
  created_at: string
}

export interface EvalReplayMessageItem {
  id: string
  session_id: string
  query?: string
  content: string
  channel?: string
  agent_id?: string
  model_id?: string
  agent_duration_ms?: number
  created_at: string
}

export interface EvalBatchRunPayload {
  name?: string
  dataset_id: string
  agent_id: string
  model_id?: string
  knowledge_base_ids?: string[]
  concurrency?: number
  judge_enabled?: boolean
  judge_model_id?: string
  web_search_enabled?: boolean
}

export interface EvalAnnotationPayload {
  verdict: '' | 'pass' | 'fail' | 'needs_review'
  score?: number | null
  attribution_tags: string[]
  note: string
}

export interface EvalStreamEvent {
  type: 'started' | 'span' | 'answer_chunk' | 'metrics' | 'judge' | 'complete' | 'error' | string
  message?: string
  data?: unknown
}

const API_PREFIX = '/api/v1/ai-evaluations'

interface ApiEnvelope<T> {
  success: boolean
  data: T
  error?: string
}

export async function getEvalCapabilities(): Promise<AIEvalCapabilities> {
  const res = await get<ApiEnvelope<AIEvalCapabilities>>(`${API_PREFIX}/capabilities`)
  return res.data
}

export async function listEvalDatasets(signal?: AbortSignal): Promise<AIEvalDataset[]> {
  const res = await get<ApiEnvelope<AIEvalDataset[]>>(`${API_PREFIX}/datasets`, { signal })
  return res.data || []
}

export async function createEvalDataset(payload: { name: string; description?: string; tags?: string[] }): Promise<AIEvalDataset> {
  const res = await post<ApiEnvelope<AIEvalDataset>>(`${API_PREFIX}/datasets`, payload)
  return res.data
}

export async function updateEvalDataset(id: string, payload: { name: string; description?: string; tags?: string[] }): Promise<AIEvalDataset> {
  const res = await put<ApiEnvelope<AIEvalDataset>>(`${API_PREFIX}/datasets/${id}`, payload)
  return res.data
}

export async function deleteEvalDataset(id: string): Promise<void> {
  await del(`${API_PREFIX}/datasets/${id}`)
}

export async function listEvalCases(datasetId: string, signal?: AbortSignal): Promise<AIEvalCase[]> {
  const res = await get<ApiEnvelope<AIEvalCase[]>>(`${API_PREFIX}/datasets/${datasetId}/cases`, { signal })
  return res.data || []
}

export async function createEvalCase(datasetId: string, payload: EvalCasePayload): Promise<AIEvalCase> {
  const res = await post<ApiEnvelope<AIEvalCase>>(`${API_PREFIX}/datasets/${datasetId}/cases`, payload)
  return res.data
}

export async function updateEvalCase(datasetId: string, caseId: string, payload: EvalCasePayload): Promise<AIEvalCase> {
  const res = await put<ApiEnvelope<AIEvalCase>>(`${API_PREFIX}/datasets/${datasetId}/cases/${caseId}`, payload)
  return res.data
}

export async function deleteEvalCase(datasetId: string, caseId: string): Promise<void> {
  await del(`${API_PREFIX}/datasets/${datasetId}/cases/${caseId}`)
}

export async function importEvalCases(datasetId: string, cases: EvalCasePayload[]): Promise<{ imported: number }> {
  const res = await post<ApiEnvelope<{ imported: number }>>(`${API_PREFIX}/datasets/${datasetId}/cases/import`, { cases })
  return res.data
}

export async function createEvalCaseFromMessage(datasetId: string, sessionId: string, messageId: string): Promise<AIEvalCase> {
  const res = await post<ApiEnvelope<AIEvalCase>>(`${API_PREFIX}/datasets/${datasetId}/cases/from-message`, {
    session_id: sessionId,
    message_id: messageId,
  })
  return res.data
}

export async function runEvalPlaygroundStream(
  payload: EvalSingleRunPayload,
  onEvent: (evt: EvalStreamEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const token = localStorage.getItem('weknora_token')
  const tenantId = localStorage.getItem('weknora_selected_tenant_id')
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
  }
  if (token) headers.Authorization = `Bearer ${token}`
  if (tenantId) headers['X-Tenant-ID'] = tenantId

  const url = `${getApiBaseUrl()}${API_PREFIX}/playground/run?stream=true`
  let sawTerminal = false
  await fetchEventSource(url, {
    method: 'POST',
    headers,
    body: JSON.stringify(payload),
    signal,
    openWhenHidden: true,
    async onopen(res) {
      const contentType = (res.headers.get('content-type') || '').toLowerCase()
      if (!res.ok || !contentType.includes('text/event-stream')) {
        const text = await res.text().catch(() => '')
        throw new Error(extractStreamErrorMessage(res.status, text))
      }
    },
    onmessage(msg) {
      if (!msg.data || !msg.data.trim()) return
      let parsed: EvalStreamEvent
      try {
        parsed = JSON.parse(msg.data) as EvalStreamEvent
      } catch (err) {
        console.warn('[ai_eval] failed to parse SSE event:', msg.data, err)
        sawTerminal = true
        const message = err instanceof Error ? err.message : 'Failed to parse SSE event'
        onEvent({ type: 'error', message })
        throw new Error(`Invalid SSE payload: ${message}`)
      }
      if (parsed.type === 'complete' || parsed.type === 'error') {
        sawTerminal = true
      }
      onEvent(parsed)
    },
    onclose() {
      if (!sawTerminal && !signal?.aborted) {
        throw new Error('Stream closed unexpectedly before completion')
      }
    },
    onerror(err) {
      throw err
    },
  })
}

export async function listEvalReplaySessions(
  params?: { source?: 'web' | 'mcp'; endpoint_id?: string; keyword?: string; limit?: number },
  signal?: AbortSignal,
): Promise<EvalReplaySessionItem[]> {
  const res = await get<ApiEnvelope<EvalReplaySessionItem[]>>(`${API_PREFIX}/replay/sessions`, { params, signal })
  return res.data || []
}

export async function listEvalReplayMessages(
  sessionId: string,
  limit = 50,
  signal?: AbortSignal,
): Promise<EvalReplayMessageItem[]> {
  const res = await get<ApiEnvelope<EvalReplayMessageItem[]>>(
    `${API_PREFIX}/replay/sessions/${encodeURIComponent(sessionId)}/messages`,
    { params: { limit }, signal },
  )
  return res.data || []
}

export async function replayEvalMessage(payload: EvalReplayPayload): Promise<{ run: AIEvalRun; result: AIEvalResult }> {
  const res = await post<ApiEnvelope<{ run: AIEvalRun; result: AIEvalResult }>>(`${API_PREFIX}/replay/message`, payload)
  return res.data
}

export async function listEvalRuns(
  params?: { run_type?: string; dataset_id?: string; status?: string; keyword?: string; limit?: number; offset?: number },
  signal?: AbortSignal,
): Promise<{ items: AIEvalRun[]; total: number }> {
  const res = await get<ApiEnvelope<{ items: AIEvalRun[]; total: number }>>(`${API_PREFIX}/runs`, { params, signal })
  return res.data || { items: [], total: 0 }
}

export async function createEvalBatchRun(payload: EvalBatchRunPayload): Promise<AIEvalRun> {
  const res = await post<ApiEnvelope<AIEvalRun>>(`${API_PREFIX}/runs`, payload)
  return res.data
}

export async function getEvalRunDetail(
  runId: string,
  params?: { status?: string; human_verdict?: string; tag?: string; keyword?: string; limit?: number; offset?: number },
  signal?: AbortSignal,
): Promise<{ run: AIEvalRun; results: AIEvalResult[]; results_total?: number }> {
  const res = await get<ApiEnvelope<{ run: AIEvalRun; results: AIEvalResult[]; results_total?: number }>>(
    `${API_PREFIX}/runs/${runId}`,
    { params, signal },
  )
  return res.data
}

export async function deleteEvalRun(runId: string): Promise<void> {
  await del(`${API_PREFIX}/runs/${runId}`)
}

export async function batchDeleteEvalRuns(ids: string[]): Promise<{ deleted: number }> {
  const res = await post<ApiEnvelope<{ deleted: number }>>(`${API_PREFIX}/runs/batch-delete`, { ids })
  return res.data || { deleted: 0 }
}

export async function cancelEvalRun(runId: string): Promise<AIEvalRun> {
  const res = await post<ApiEnvelope<AIEvalRun>>(`${API_PREFIX}/runs/${runId}/cancel`, {})
  return res.data
}

export async function compareEvalRuns(
  baseId: string,
  targetId: string,
  signal?: AbortSignal,
): Promise<EvalRunCompareResult> {
  const res = await get<ApiEnvelope<EvalRunCompareResult>>(`${API_PREFIX}/runs/compare`, {
    params: { base_id: baseId, target_id: targetId },
    signal,
  })
  return res.data
}

export async function getEvalResult(resultId: string): Promise<AIEvalResult> {
  const res = await get<ApiEnvelope<AIEvalResult>>(`${API_PREFIX}/results/${resultId}`)
  return res.data
}

export async function triggerEvalJudge(resultId: string, judgeModelId?: string): Promise<AIEvalResult> {
  const res = await post<ApiEnvelope<AIEvalResult>>(`${API_PREFIX}/results/${resultId}/judge`, {
    judge_model_id: judgeModelId || '',
  })
  return res.data
}

export async function submitEvalAnnotation(resultId: string, payload: EvalAnnotationPayload): Promise<AIEvalResult> {
  const res = await put<ApiEnvelope<AIEvalResult>>(`${API_PREFIX}/results/${resultId}/annotation`, payload)
  return res.data
}
