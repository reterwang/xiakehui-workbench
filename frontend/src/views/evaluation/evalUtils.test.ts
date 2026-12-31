import test from 'node:test'
import assert from 'node:assert/strict'
import {
  extractStreamErrorMessage,
  formatDateTime,
  formatDuration,
  formatPercent,
  formatStepTitle,
  normalizeImportedRows,
  parseJsonlCases,
  scoreTheme,
  splitListField,
} from './evalUtils.ts'

test('splitListField splits Chinese and ASCII separators cleanly', () => {
  assert.deepEqual(splitListField('财务手册;报销规范，出差规定\n补充'), ['财务手册', '报销规范', '出差规定', '补充'])
  assert.deepEqual(splitListField([' a ', '', 'b']), ['a', 'b'])
})

test('normalizeImportedRows maps Chinese and English columns', () => {
  const rows = normalizeImportedRows([
    { 问题: '如何报销差旅费', 参考答案: '30天内提交', 期望来源: '财务手册;报销规范', 期望工具: 'search_knowledge', 标签: '财务' },
    { query: '年假几天', expected_answer: '5天' },
    { query: '   ' },
  ])
  assert.equal(rows.length, 2)
  assert.equal(rows[0].query, '如何报销差旅费')
  assert.deepEqual(rows[0].expected_sources, ['财务手册', '报销规范'])
  assert.deepEqual(rows[0].expected_tools, ['search_knowledge'])
  assert.equal(rows[1].expected_answer, '5天')
})

test('parseJsonlCases parses valid JSONL lines', () => {
  const cases = parseJsonlCases('{"query":"Q1","expected_answer":"A1"}\n\n{"question":"Q2","sources":["doc1"]}\n')
  assert.equal(cases.length, 2)
  assert.equal(cases[0].expected_answer, 'A1')
  assert.deepEqual(cases[1].expected_sources, ['doc1'])
})

test('formatting helpers produce expected labels', () => {
  assert.equal(formatDuration(420), '420 ms')
  assert.equal(formatDuration(1520), '1.52 s')
  assert.equal(formatPercent(0.876), '87.6%')
  assert.equal(formatPercent(null), '-')
  assert.equal(scoreTheme(4.2), 'success')
  assert.equal(scoreTheme(3.0), 'warning')
  assert.equal(scoreTheme(1.8), 'danger')
})

test('extractStreamErrorMessage extracts JSON error fields and falls back safely', () => {
  assert.equal(
    extractStreamErrorMessage(400, '{"success":false,"error":{"code":"BAD_REQUEST","message":"agent_id is required"}}'),
    'agent_id is required',
  )
  assert.equal(extractStreamErrorMessage(500, '{"error":"internal failure"}'), 'internal failure')
  assert.equal(extractStreamErrorMessage(401, '{"message":"unauthorized"}'), 'unauthorized')
  assert.equal(extractStreamErrorMessage(422, '{"detail":"invalid payload"}'), 'invalid payload')
  assert.equal(extractStreamErrorMessage(502, 'plain text error'), 'plain text error')
  assert.equal(extractStreamErrorMessage(502, '<html><body>Bad Gateway</body></html>'), 'HTTP 502')
  assert.equal(extractStreamErrorMessage(500, ''), 'HTTP 500')
})

test('formatStepTitle maps legacy RAG rerank labels to Rerank 重排', () => {
  assert.equal(formatStepTitle('RAG 重排筛选'), 'Rerank 重排')
  assert.equal(formatStepTitle('RAG 重排诊断'), 'Rerank 重排诊断')
  assert.equal(formatStepTitle('RAG 重排诊断明细'), 'Rerank 重排诊断明细')
  assert.equal(formatStepTitle('RAG 检索召回'), 'RAG 检索召回')
})

test('formatDateTime formats valid timestamps and falls back to em dash', () => {
  const formatted = formatDateTime('2026-12-31T06:30:05.000Z')
  assert.match(formatted, /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)
  assert.equal(formatDateTime(''), '—')
  assert.equal(formatDateTime(null), '—')
  assert.equal(formatDateTime('not-a-date'), '—')
})
