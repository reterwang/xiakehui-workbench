import type { EvalCasePayload } from '@/api/aiEvaluation'

export function splitListField(value: unknown): string[] {
  if (Array.isArray(value)) {
    return value.map((v) => String(v).trim()).filter(Boolean)
  }
  if (typeof value !== 'string') return []
  return value
    .split(/[;\n,|；，、]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

export function normalizeImportedRows(rows: Record<string, unknown>[]): EvalCasePayload[] {
  const pick = (row: Record<string, unknown>, keys: string[]) => {
    for (const k of keys) {
      if (row[k] !== undefined && row[k] !== null && String(row[k]).trim() !== '') {
        return row[k]
      }
      const lower = k.toLowerCase()
      const matched = Object.keys(row).find((rk) => rk.trim().toLowerCase() === lower)
      if (matched && row[matched] !== undefined && row[matched] !== null && String(row[matched]).trim() !== '') {
        return row[matched]
      }
    }
    return ''
  }

  const result: EvalCasePayload[] = []
  for (const row of rows) {
    const query = String(pick(row, ['query', 'question', '问题', '提问'])).trim()
    if (!query) continue
    const expectedAnswer = String(pick(row, ['expected_answer', 'answer', 'reference', '参考答案', '标准答案'])).trim()
    const expectedSources = splitListField(pick(row, ['expected_sources', 'sources', '期望来源', '参考文档']))
    const expectedTools = splitListField(pick(row, ['expected_tools', 'tools', '期望工具']))
    const tags = splitListField(pick(row, ['tags', 'tag', '标签']))
    result.push({
      query,
      expected_answer: expectedAnswer,
      expected_sources: expectedSources,
      expected_tools: expectedTools,
      tags,
    })
  }
  return result
}

export function parseJsonlCases(text: string): EvalCasePayload[] {
  const rows: Record<string, unknown>[] = []
  for (const line of text.split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const parsed = JSON.parse(trimmed)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      rows.push(parsed as Record<string, unknown>)
    }
  }
  return normalizeImportedRows(rows)
}

export function formatDuration(ms?: number | null): string {
  if (!ms || ms <= 0) return '0 ms'
  if (ms < 1000) return `${Math.round(ms)} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

export function formatDateTime(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

export function formatPercent(val?: number | null): string {
  if (val === null || val === undefined || Number.isNaN(val)) return '-'
  return `${(val * 100).toFixed(1)}%`
}

export function formatScore(val?: number | null): string {
  if (val === null || val === undefined || Number.isNaN(val)) return '-'
  return val.toFixed(1)
}

export function scoreTheme(score?: number | null): 'success' | 'warning' | 'danger' | 'default' {
  if (score === null || score === undefined) return 'default'
  if (score >= 4) return 'success'
  if (score >= 2.5) return 'warning'
  return 'danger'
}

export function stepTypeLabel(stepType: string): string {
  switch (stepType) {
    case 'input': return '输入'
    case 'query_rewrite': return '改写'
    case 'memory_recall': return '记忆'
    case 'rag_retrieve': return 'RAG 检索'
    case 'rag_rerank': return 'Rerank 重排'
    case 'agent_think': return '推理'
    case 'tool_call': return '工具'
    case 'final_answer': return '输出'
    default: return stepType
  }
}

export function formatStepTitle(title: string): string {
  if (title === 'RAG 重排筛选') return 'Rerank 重排'
  if (title.startsWith('RAG 重排')) return `Rerank 重排${title.slice('RAG 重排'.length)}`
  return title
}

export function formatPrettyJson(val: unknown): string {
  if (val === null || val === undefined) return ''
  if (typeof val === 'string') return val
  try {
    return JSON.stringify(val, null, 2)
  } catch {
    return String(val)
  }
}

export function extractStreamErrorMessage(status: number, bodyText: string): string {
  const trimmed = (bodyText || '').trim()
  if (trimmed) {
    try {
      const parsed = JSON.parse(trimmed) as {
        error?: string | { message?: string }
        message?: string
        detail?: string
      }
      if (parsed && typeof parsed === 'object') {
        if (typeof parsed.error === 'string' && parsed.error.trim()) {
          return parsed.error.trim()
        }
        if (parsed.error && typeof parsed.error === 'object' && typeof parsed.error.message === 'string' && parsed.error.message.trim()) {
          return parsed.error.message.trim()
        }
        if (typeof parsed.message === 'string' && parsed.message.trim()) {
          return parsed.message.trim()
        }
        if (typeof parsed.detail === 'string' && parsed.detail.trim()) {
          return parsed.detail.trim()
        }
      }
    } catch {
      // Non-JSON response body; fall back to plain text if it is not HTML.
    }
    if (!trimmed.startsWith('<')) {
      return trimmed.slice(0, 300)
    }
  }
  return status > 0 ? `HTTP ${status}` : 'Stream request failed'
}

export function downloadTextFile(filename: string, content: string, mime = 'text/plain;charset=utf-8') {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}
