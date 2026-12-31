<template>
  <div class="eval-runs">
    <section class="eval-card" :aria-label="t('aiEvaluation.runs.listAria')">
      <header class="eval-card__header eval-card__header--list">
        <div class="eval-runs__filters">
          <span class="eval-card__list-title">
            {{ t('aiEvaluation.runs.title') }}
            <span class="eval-count-pill">{{ total ?? runs.length }}</span>
          </span>
          <div class="eval-type-seg">
            <button
              v-for="opt in typeOptions"
              :key="opt.value"
              type="button"
              class="eval-type-seg__btn"
              :class="{ 'is-active': typeFilter === opt.value }"
              @click="onSelectType(opt.value)"
            >
              {{ opt.label }}
            </button>
          </div>
          <button type="button" class="eval-tool-btn" @click="emit('refresh')">
            <t-icon name="refresh" size="14px" />
            <span>{{ t('aiEvaluation.common.refresh') }}</span>
          </button>
          <t-input
            v-model="runKeywordInput"
            clearable
            size="small"
            class="eval-runs__search"
            :placeholder="t('aiEvaluation.runs.runSearchPlaceholder')"
            @enter="onRunSearchNow"
            @clear="onRunSearchClear"
            @change="onRunSearchChange"
          >
            <template #prefix-icon>
              <t-icon name="search" size="14px" />
            </template>
          </t-input>
        </div>

        <div v-if="selectedRunIds.length" class="eval-batch-bar">
          <span class="eval-batch-bar__count">{{ t('aiEvaluation.runs.selectedCount', { count: selectedRunIds.length }) }}</span>
          <t-button
            size="small"
            variant="outline"
            :disabled="selectedRunIds.length !== 2"
            @click="handleCompare"
          >
            {{ t('aiEvaluation.runs.compareTwo') }}
          </t-button>
          <t-button
            v-if="canEdit && selectedRunningIds.length"
            size="small"
            variant="outline"
            @click="handleBatchCancel"
          >
            {{ t('aiEvaluation.runs.batchCancel', { count: selectedRunningIds.length }) }}
          </t-button>
          <t-button
            v-if="canEdit"
            size="small"
            theme="danger"
            variant="outline"
            :loading="batchDeleting"
            @click="handleBatchDelete"
          >
            {{ t('aiEvaluation.runs.batchDelete') }}
          </t-button>
          <button type="button" class="eval-tool-btn" @click="selectedRunIds = []">
            {{ t('aiEvaluation.runs.clearSelection') }}
          </button>
        </div>
      </header>

      <div class="eval-card__table-wrap">
        <t-table
          class="eval-runs__table"
          :data="runs"
          :columns="runColumns"
          row-key="id"
          :row-class-name="runRowClassName"
          v-model:selected-row-keys="selectedRunIds"
          size="small"
          @row-click="({ row }: { row: any }) => selectRun(row.id, true)"
        >
          <template #run_type="{ row }">
            <span class="eval-type-pill">{{ runTypeLabel(row.run_type) }}</span>
          </template>
          <template #status="{ row }">
            <span class="eval-status">
              <span class="eval-status__dot" :class="`is-${row.status}`" />
              {{ statusLabel(row.status) }}
            </span>
          </template>
          <template #created_at="{ row }">
            <span class="eval-cell-mono">{{ formatDateTime(row.started_at || row.created_at) }}</span>
          </template>
          <template #progress="{ row }">
            <span class="eval-cell-mono">{{ row.completed_cases + row.failed_cases }} / {{ row.total_cases }}</span>
          </template>
          <template #avg_score="{ row }">
            <span
              v-if="row.summary_metrics?.avg_judge_score"
              class="eval-score-pill"
              :class="`is-${scoreTheme(row.summary_metrics.avg_judge_score)}`"
            >
              {{ formatScore(row.summary_metrics.avg_judge_score) }}
            </span>
            <span v-else class="eval-cell-mono is-muted">—</span>
          </template>
          <template #avg_duration="{ row }">
            <span class="eval-cell-mono">{{ formatDuration(row.summary_metrics?.avg_duration_ms) }}</span>
          </template>
          <template #actions="{ row }">
            <div v-if="canEdit" class="eval-row-ops" @click.stop>
              <button
                v-if="row.status === 'running' || row.status === 'pending'"
                type="button"
                class="eval-op-btn"
                @click="handleCancel(row.id)"
              >
                {{ t('aiEvaluation.common.cancel') }}
              </button>
              <button
                type="button"
                class="eval-op-btn is-danger"
                @click="handleDelete(row.id)"
              >
                {{ t('aiEvaluation.common.delete') }}
              </button>
            </div>
          </template>
        </t-table>
        <div v-if="(total ?? runs.length) > 0" class="eval-table-footer">
          <t-pagination
            size="small"
            :current="page"
            :page-size="pageSize"
            :page-size-options="PAGE_SIZE_OPTIONS"
            :total="total ?? runs.length"
            :show-jumper="false"
            @change="onRunsPaginationChange"
          />
        </div>
      </div>
    </section>

    <section v-if="activeRun" class="eval-card eval-card--detail" :aria-label="t('aiEvaluation.runs.detailAria')">
      <header class="eval-detail-header">
        <div class="eval-detail-header__main">
          <div class="eval-detail-meta-row">
            <span class="eval-detail-status">
              <span class="eval-status__dot" :class="`is-${activeRun.status}`" />
              {{ statusLabel(activeRun.status) }}
            </span>
            <span class="eval-detail-sep" aria-hidden="true">·</span>
            <span>{{ activeRun.agent_snapshot?.name || activeRun.agent_id }}</span>
            <span class="eval-detail-sep" aria-hidden="true">·</span>
            <span class="eval-detail-mono">{{ activeRun.agent_snapshot?.agent_mode || '—' }}</span>
            <span class="eval-detail-sep" aria-hidden="true">·</span>
            <span class="eval-detail-mono">
              {{
                t('aiEvaluation.runs.casesUnit', {
                  done: activeRun.completed_cases + activeRun.failed_cases,
                  total: activeRun.total_cases,
                })
              }}
            </span>
          </div>
          <h3 class="eval-detail-header__title">{{ activeRun.name }}</h3>
        </div>
        <div class="eval-detail-header__actions">
          <t-progress
            v-if="activeRun.status === 'running'"
            class="eval-card__progress"
            theme="line"
            :percentage="runProgressPct"
          />
          <button type="button" class="eval-collapse-btn" @click="closeRunPanel">
            {{ t('aiEvaluation.common.collapse') }}
          </button>
        </div>
      </header>

      <div v-if="hasOverview" class="eval-detail-block">
        <div class="eval-block-head">
          <h4 class="eval-block-title">{{ t('aiEvaluation.runs.overviewTitle') }}</h4>
        </div>

        <div v-if="activeRun.summary_metrics" class="eval-metrics-board">
          <div class="eval-metrics-group eval-metrics-group--quality">
            <div class="eval-metrics-group__head">{{ t('aiEvaluation.runs.qualityGroup') }}</div>
            <div class="eval-metrics-row eval-metrics-row--4">
              <div class="eval-metric-cell">
                <span class="eval-metric-cell__label">{{ t('aiEvaluation.runs.avgJudgeScore') }}</span>
                <div class="eval-metric-cell__val-row">
                  <span
                    class="eval-metric-cell__val is-primary"
                    :class="activeRun.summary_metrics.avg_judge_score ? `is-${scoreTheme(activeRun.summary_metrics.avg_judge_score)}` : 'is-muted'"
                  >
                    {{ activeRun.summary_metrics.avg_judge_score ? formatScore(activeRun.summary_metrics.avg_judge_score) : '—' }}
                  </span>
                  <span class="eval-metric-cell__unit">/ 5</span>
                </div>
              </div>
              <div class="eval-metric-cell">
                <span class="eval-metric-cell__label">{{ t('aiEvaluation.runs.hitAtK') }}</span>
                <div class="eval-metric-cell__val-row">
                  <span class="eval-metric-cell__val">{{ formatPercent(activeRun.summary_metrics.avg_hit_at_k) }}</span>
                </div>
              </div>
              <div class="eval-metric-cell">
                <span class="eval-metric-cell__label">{{ t('aiEvaluation.runs.rougeL') }}</span>
                <div class="eval-metric-cell__val-row">
                  <span class="eval-metric-cell__val">{{ formatPercent(activeRun.summary_metrics.avg_rouge_l) }}</span>
                </div>
              </div>
              <div class="eval-metric-cell">
                <span class="eval-metric-cell__label">{{ t('aiEvaluation.runs.humanPassRate') }}</span>
                <div class="eval-metric-cell__val-row">
                  <span class="eval-metric-cell__val">{{ formatPercent(activeRun.summary_metrics.human_pass_rate) }}</span>
                </div>
              </div>
            </div>
          </div>

          <div class="eval-metrics-group eval-metrics-group--perf">
            <div class="eval-metrics-group__head">{{ t('aiEvaluation.runs.performanceGroup') }}</div>
            <div class="eval-metrics-row eval-metrics-row--2">
              <div class="eval-metric-cell">
                <span class="eval-metric-cell__label">{{ t('aiEvaluation.runs.avgDuration') }}</span>
                <div class="eval-metric-cell__val-row">
                  <span class="eval-metric-cell__val">{{ formatDuration(activeRun.summary_metrics.avg_duration_ms) }}</span>
                </div>
              </div>
              <div class="eval-metric-cell">
                <span class="eval-metric-cell__label">{{ t('aiEvaluation.runs.avgTokens') }}</span>
                <div class="eval-metric-cell__val-row">
                  <span class="eval-metric-cell__val">{{ Math.round(activeRun.summary_metrics.avg_tokens || 0) }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div v-if="attributionEntries.length" class="eval-attr-inline">
          <span class="eval-attr-inline__label">{{ t('aiEvaluation.runs.attributionTitle') }}</span>
          <div class="eval-attr-inline__list">
            <span v-for="[tag, cnt] in attributionEntries" :key="tag" class="eval-attr-item">
              <span>{{ tag }}</span>
              <span class="eval-attr-item__cnt">{{ cnt }}</span>
            </span>
          </div>
        </div>
      </div>

      <div class="eval-detail-cases">
        <div class="eval-cases-head">
          <div class="eval-cases-head__left">
            <h4 class="eval-block-title">{{ t('aiEvaluation.runs.caseDetailsTitle') }}</h4>
            <span class="eval-quiet-count">{{ resultsTotal }}</span>
          </div>
          <span class="eval-cases-head__hint">{{ t('aiEvaluation.runs.caseDetailsHint') }}</span>
        </div>

        <div class="eval-detail-toolbar">
          <t-input
            v-model="resultFilters.keyword"
            clearable
            size="small"
            class="eval-filter-input"
            :placeholder="t('aiEvaluation.runs.searchPlaceholder')"
            @enter="applyResultFilters"
            @clear="applyResultFilters"
          />
          <t-select
            v-model="resultFilters.status"
            clearable
            size="small"
            class="eval-filter-select"
            :placeholder="t('aiEvaluation.runs.statusPlaceholder')"
            @change="applyResultFilters"
          >
            <t-option value="completed" :label="t('aiEvaluation.runs.statusCompleted')" />
            <t-option value="failed" :label="t('aiEvaluation.runs.statusFailed')" />
            <t-option value="cancelled" :label="t('aiEvaluation.runs.statusCancelled')" />
          </t-select>
          <t-select
            v-model="resultFilters.human_verdict"
            clearable
            size="small"
            class="eval-filter-select"
            :placeholder="t('aiEvaluation.runs.verdictPlaceholder')"
            @change="applyResultFilters"
          >
            <t-option value="pass" :label="t('aiEvaluation.runs.verdictPass')" />
            <t-option value="fail" :label="t('aiEvaluation.runs.verdictFail')" />
            <t-option value="needs_review" :label="t('aiEvaluation.runs.verdictNeedsReview')" />
          </t-select>
          <t-select
            v-model="resultFilters.tag"
            clearable
            size="small"
            class="eval-filter-select"
            :placeholder="t('aiEvaluation.runs.tagPlaceholder')"
            @change="applyResultFilters"
          >
            <t-option v-for="tag in presetTags" :key="tag" :value="tag" :label="tag" />
          </t-select>
          <t-button size="small" variant="outline" @click="applyResultFilters">
            {{ t('aiEvaluation.common.filter') }}
          </t-button>
        </div>

        <div class="eval-card__table-wrap">
          <t-table
            class="eval-results__table"
            :data="activeResults"
            :columns="resultColumns"
            row-key="id"
            size="small"
            @row-click="({ row }: { row: any }) => openResultDrawer(row)"
          >
            <template #seq_no="{ row }">
              <span class="eval-cell-mono is-muted">{{ row.seq_no }}</span>
            </template>
            <template #judge_score="{ row }">
              <span
                v-if="row.judge_result?.overall_score"
                class="eval-score-pill"
                :class="`is-${scoreTheme(row.judge_result.overall_score)}`"
              >
                {{ formatScore(row.judge_result.overall_score) }}
              </span>
              <span v-else class="eval-cell-mono is-muted">—</span>
            </template>
            <template #human_verdict="{ row }">
              <span v-if="row.human_verdict" class="eval-verdict-pill" :class="`is-${row.human_verdict}`">
                {{ verdictLabel(row.human_verdict) }}
              </span>
              <span v-else class="eval-cell-muted">—</span>
            </template>
            <template #duration="{ row }">
              <span class="eval-duration-cell">
                <span class="eval-cell-mono">{{ formatDuration(row.duration_ms) }}</span>
                <span class="eval-row-chevron" aria-hidden="true">›</span>
              </span>
            </template>
          </t-table>
          <div v-if="resultsTotal > 0" class="eval-table-footer">
            <t-pagination
              size="small"
              :current="resultsPage"
              :page-size="resultsPageSize"
              :page-size-options="PAGE_SIZE_OPTIONS"
              :total="resultsTotal"
              :show-jumper="false"
              @change="onResultsPaginationChange"
            />
          </div>
        </div>
      </div>
    </section>

    <t-drawer v-model:visible="drawerVisible" attach="body" drawer-class-name="eval-trace-drawer" :header="t('aiEvaluation.runs.drawerTitle')" size="min(1120px, 94vw)" :footer="false">
      <EvalTraceInspector
        v-if="drawerResult"
        :result="drawerResult"
        :preset-tags="presetTags"
        :chat-models="chatModels"
        :default-chat-model-id="defaultChatModelId"
        :can-edit="canEdit"
        @updated="onResultUpdated"
      />
    </t-drawer>

    <RunCompareModal :visible="compareVisible" :diff="compareDiff" @close="compareVisible = false" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  batchDeleteEvalRuns,
  cancelEvalRun,
  compareEvalRuns,
  deleteEvalRun,
  getEvalRunDetail,
  type AIEvalDataset,
  type AIEvalResult,
  type AIEvalRun,
  type EvalRunCompareResult,
} from '@/api/aiEvaluation'
import { formatDateTime, formatDuration, formatPercent, formatScore, scoreTheme } from './evalUtils'
import EvalTraceInspector from './components/EvalTraceInspector.vue'
import RunCompareModal from './RunCompareModal.vue'

const props = defineProps<{
  runs: AIEvalRun[]
  total?: number
  page?: number
  pageSize?: number
  runType?: string
  keyword?: string
  datasets: AIEvalDataset[]
  chatModels: Array<{ id: string; name: string; is_default?: boolean }>
  defaultChatModelId?: string
  presetTags: string[]
  canEdit: boolean
  canViewMcpCapture?: boolean
  focusRunId?: string
}>()

const PAGE_SIZE_OPTIONS = [10, 20, 50]
const page = computed(() => props.page ?? 1)
const pageSize = computed(() => props.pageSize ?? 10)
const typeFilter = computed(() => props.runType ?? '')

const emit = defineEmits<{
  (e: 'refresh'): void
  (e: 'page-change', page: number, pageSize: number): void
  (e: 'type-change', runType: string): void
  (e: 'keyword-change', keyword: string): void
}>()

const { t } = useI18n()

const runKeywordInput = ref(props.keyword ?? '')
let runSearchTimer: number | null = null

watch(
  () => props.keyword,
  (val) => {
    const next = val ?? ''
    if (next !== runKeywordInput.value) {
      runKeywordInput.value = next
    }
  },
)

function clearRunSearchTimer() {
  if (runSearchTimer !== null) {
    window.clearTimeout(runSearchTimer)
    runSearchTimer = null
  }
}

function onRunSearchNow() {
  clearRunSearchTimer()
  selectedRunIds.value = []
  emit('keyword-change', runKeywordInput.value.trim())
}

function onRunSearchClear() {
  clearRunSearchTimer()
  runKeywordInput.value = ''
  selectedRunIds.value = []
  emit('keyword-change', '')
}

function onRunSearchChange(val: string | number) {
  const next = String(val ?? '')
  clearRunSearchTimer()
  runSearchTimer = window.setTimeout(() => {
    runSearchTimer = null
    selectedRunIds.value = []
    emit('keyword-change', next.trim())
  }, 300)
}

function onRunsPaginationChange(pageInfo: { current: number; pageSize: number }) {
  selectedRunIds.value = []
  const nextSize = pageInfo.pageSize || pageSize.value
  const nextPage = nextSize !== pageSize.value ? 1 : (pageInfo.current || 1)
  emit('page-change', nextPage, nextSize)
}

const resultFilters = ref({
  keyword: '',
  status: '',
  human_verdict: '',
  tag: '',
})

const typeOptions = computed(() => {
  const opts = [
    { value: '', label: t('aiEvaluation.runs.typeAll') },
    { value: 'web_chat', label: t('aiEvaluation.runs.typeWebChat') },
  ]
  if (props.canViewMcpCapture) {
    opts.push({ value: 'mcp_call', label: t('aiEvaluation.runs.typeMcpCall') })
  }
  opts.push(
    { value: 'batch', label: t('aiEvaluation.runs.typeBatch') },
    { value: 'single', label: t('aiEvaluation.runs.typeSingle') },
    { value: 'replay', label: t('aiEvaluation.runs.typeReplay') },
  )
  return opts
})

const selectedRunIds = ref<string[]>([])
const batchDeleting = ref(false)
const activeRun = ref<AIEvalRun | null>(null)
const activeResults = ref<AIEvalResult[]>([])
const resultsPage = ref(1)
const resultsPageSize = ref(10)
const resultsTotal = ref(0)
const drawerVisible = ref(false)
const drawerResult = ref<AIEvalResult | null>(null)
const compareVisible = ref(false)
const compareDiff = ref<EvalRunCompareResult | null>(null)

let pollTimer: number | null = null
let detailRequestSeq = 0
let detailAbortController: AbortController | null = null
let compareRequestSeq = 0
let compareAbortController: AbortController | null = null

watch(
  () => props.runs,
  (list) => {
    const validIds = new Set((list || []).map((r) => r.id))
    const filtered = selectedRunIds.value.filter((id) => validIds.has(id))
    if (filtered.length !== selectedRunIds.value.length) {
      selectedRunIds.value = filtered
    }
  },
  { immediate: true },
)

function onSelectType(val: string) {
  selectedRunIds.value = []
  emit('type-change', val)
}

const selectedRunningIds = computed(() => {
  const idSet = new Set(selectedRunIds.value)
  return props.runs
    .filter((r) => idSet.has(r.id) && (r.status === 'running' || r.status === 'pending'))
    .map((r) => r.id)
})

const runColumns = computed(() => [
  { colKey: 'row-select', type: 'multiple', width: 42 },
  { colKey: 'name', title: t('aiEvaluation.runs.colName'), ellipsis: true },
  { colKey: 'run_type', title: t('aiEvaluation.runs.colType'), width: 92, align: 'center' as const },
  { colKey: 'status', title: t('aiEvaluation.runs.colStatus'), width: 92, align: 'center' as const },
  { colKey: 'created_at', title: t('aiEvaluation.runs.colTime'), width: 164, align: 'center' as const },
  { colKey: 'progress', title: t('aiEvaluation.runs.colProgress'), width: 84, align: 'center' as const },
  { colKey: 'avg_score', title: t('aiEvaluation.runs.colAvgScore'), width: 72, align: 'center' as const },
  { colKey: 'avg_duration', title: t('aiEvaluation.runs.colAvgDuration'), width: 96, align: 'center' as const },
  { colKey: 'actions', title: t('aiEvaluation.runs.colActions'), width: 100, align: 'center' as const },
])

const resultColumns = computed(() => [
  { colKey: 'seq_no', title: '#', width: 52 },
  { colKey: 'query', title: t('aiEvaluation.runs.colQuery'), ellipsis: true },
  { colKey: 'judge_score', title: t('aiEvaluation.runs.colAiScore'), width: 76, align: 'right' as const },
  { colKey: 'human_verdict', title: t('aiEvaluation.runs.colHumanVerdict'), width: 92 },
  { colKey: 'duration', title: t('aiEvaluation.runs.colDuration'), width: 108, align: 'right' as const },
])

const runProgressPct = computed(() => {
  if (!activeRun.value || !activeRun.value.total_cases) return 0
  return Math.round(((activeRun.value.completed_cases + activeRun.value.failed_cases) / activeRun.value.total_cases) * 100)
})

const attributionEntries = computed(() => Object.entries(activeRun.value?.summary_metrics?.attribution_counts || {}))
const hasOverview = computed(() => Boolean(activeRun.value?.summary_metrics || attributionEntries.value.length))

watch(
  () => props.focusRunId,
  (id) => {
    if (id) void selectRun(id, true)
  },
  { immediate: true },
)

watch(
  () => activeRun.value?.status,
  (status) => {
    if (status === 'running' || status === 'pending') startPolling()
    else stopPolling()
  },
)

onBeforeUnmount(() => {
  stopPolling()
  clearRunSearchTimer()
  detailRequestSeq++
  compareRequestSeq++
  detailAbortController?.abort()
  compareAbortController?.abort()
})

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(() => {
    if (activeRun.value) {
      void selectRun(activeRun.value.id)
      emit('refresh')
    }
  }, 2500)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

function runRowClassName({ row }: { row: AIEvalRun }) {
  return row.id === activeRun.value?.id ? 'is-active-run' : ''
}

function closeRunPanel() {
  stopPolling()
  detailRequestSeq++
  detailAbortController?.abort()
  detailAbortController = null
  activeRun.value = null
  activeResults.value = []
  resultsPage.value = 1
  resultsTotal.value = 0
}

async function selectRun(id: string, resetPage = false) {
  if (resetPage || activeRun.value?.id !== id) {
    resultsPage.value = 1
  }
  detailAbortController?.abort()
  const controller = new AbortController()
  detailAbortController = controller
  const reqSeq = ++detailRequestSeq
  const currentPage = resultsPage.value
  const currentSize = resultsPageSize.value
  try {
    const detail = await getEvalRunDetail(
      id,
      {
        status: resultFilters.value.status || undefined,
        human_verdict: resultFilters.value.human_verdict || undefined,
        tag: resultFilters.value.tag || undefined,
        keyword: resultFilters.value.keyword.trim() || undefined,
        limit: currentSize,
        offset: (currentPage - 1) * currentSize,
      },
      controller.signal,
    )
    if (reqSeq !== detailRequestSeq) return
    const items = detail.results || []
    const total = detail.results_total ?? items.length
    if (items.length === 0 && currentPage > 1 && total > 0) {
      const lastValidPage = Math.max(1, Math.ceil(total / currentSize))
      if (lastValidPage < currentPage) {
        resultsPage.value = lastValidPage
        void selectRun(id, false)
        return
      }
    }
    activeRun.value = detail.run
    activeResults.value = items
    resultsTotal.value = total
  } catch {
    // Ignore transient poll errors and aborted requests.
  }
}

function applyResultFilters() {
  if (activeRun.value) {
    resultsPage.value = 1
    void selectRun(activeRun.value.id, true)
  }
}

function onResultsPaginationChange(pageInfo: { current: number; pageSize: number }) {
  const nextSize = pageInfo.pageSize || resultsPageSize.value
  const nextPage = nextSize !== resultsPageSize.value ? 1 : (pageInfo.current || 1)
  resultsPageSize.value = nextSize
  resultsPage.value = nextPage
  if (activeRun.value) {
    void selectRun(activeRun.value.id, false)
  }
}

function openResultDrawer(row: AIEvalResult) {
  drawerResult.value = row
  drawerVisible.value = true
}

function onResultUpdated(updated: AIEvalResult) {
  drawerResult.value = updated
  const idx = activeResults.value.findIndex((r) => r.id === updated.id)
  if (idx >= 0) activeResults.value[idx] = updated
  if (activeRun.value) void selectRun(activeRun.value.id)
}

async function handleCancel(id: string) {
  try {
    await cancelEvalRun(id)
    MessagePlugin.success(t('aiEvaluation.common.cancelled'))
    emit('refresh')
    if (activeRun.value?.id === id) void selectRun(id)
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.cancelFailed'))
  }
}

async function handleBatchCancel() {
  const ids = selectedRunningIds.value
  if (!ids.length) return
  try {
    await Promise.all(ids.map((id) => cancelEvalRun(id)))
    MessagePlugin.success(t('aiEvaluation.runs.batchCancelledCount', { count: ids.length }))
    emit('refresh')
    if (activeRun.value && ids.includes(activeRun.value.id)) void selectRun(activeRun.value.id)
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.runs.batchCancelFailed'))
  }
}

async function handleDelete(id: string) {
  try {
    await deleteEvalRun(id)
    selectedRunIds.value = selectedRunIds.value.filter((item) => item !== id)
    if (activeRun.value?.id === id) {
      closeRunPanel()
    }
    MessagePlugin.success(t('aiEvaluation.common.deleted'))
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.deleteFailed'))
  }
}

async function handleBatchDelete() {
  const ids = [...selectedRunIds.value]
  if (!ids.length) return
  batchDeleting.value = true
  try {
    const res = await batchDeleteEvalRuns(ids)
    const idSet = new Set(ids)
    selectedRunIds.value = []
    if (activeRun.value && idSet.has(activeRun.value.id)) {
      closeRunPanel()
    }
    MessagePlugin.success(t('aiEvaluation.runs.batchDeletedCount', { count: res.deleted || ids.length }))
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.runs.batchDeleteFailed'))
  } finally {
    batchDeleting.value = false
  }
}

async function handleCompare() {
  if (selectedRunIds.value.length !== 2) return
  compareAbortController?.abort()
  const controller = new AbortController()
  compareAbortController = controller
  const reqSeq = ++compareRequestSeq
  try {
    const diff = await compareEvalRuns(selectedRunIds.value[0], selectedRunIds.value[1], controller.signal)
    if (reqSeq !== compareRequestSeq) return
    compareDiff.value = diff
    compareVisible.value = true
  } catch (err: unknown) {
    if (controller.signal.aborted || reqSeq !== compareRequestSeq) return
    if ((err as { name?: string })?.name === 'CanceledError') return
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.runs.compareFailed'))
  }
}

function runTypeLabel(type: string) {
  if (type === 'web_chat') return t('aiEvaluation.runs.typeWebChat')
  if (type === 'mcp_call') return t('aiEvaluation.runs.typeMcpCall')
  if (type === 'batch') return t('aiEvaluation.runs.typeBatch')
  if (type === 'replay') return t('aiEvaluation.runs.typeReplay')
  return t('aiEvaluation.runs.typeSingle')
}

function statusLabel(s: string) {
  switch (s) {
    case 'pending': return t('aiEvaluation.runs.statusPending')
    case 'running': return t('aiEvaluation.runs.statusRunning')
    case 'completed': return t('aiEvaluation.runs.statusCompleted')
    case 'failed': return t('aiEvaluation.runs.statusFailed')
    case 'cancelled': return t('aiEvaluation.runs.statusCancelled')
    default: return s
  }
}

function verdictLabel(v: string) {
  if (v === 'pass') return t('aiEvaluation.runs.verdictPass')
  if (v === 'fail') return t('aiEvaluation.runs.verdictFail')
  if (v === 'needs_review') return t('aiEvaluation.runs.verdictNeedsReview')
  return v
}
</script>

<style scoped lang="less">
.eval-runs {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  background: var(--eval-canvas);
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-8);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-5);

  @media (max-width: 900px) {
    padding: var(--app-space-4);
  }
}

.eval-card {
  flex-shrink: 0;
  border-radius: var(--app-radius-lg);
  background: var(--eval-surface);
  box-shadow: var(--eval-shadow-card);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.eval-card__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  padding: var(--app-space-4) var(--app-space-6);
  background: var(--eval-canvas);
  border-bottom: 1px solid var(--eval-hairline);

  &--list {
    padding: var(--app-space-3) var(--app-space-6);
  }
}

.eval-card__list-title {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.eval-count-pill {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--td-text-color-secondary);
}

.eval-runs__filters {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);
}

.eval-type-seg {
  display: inline-flex;
  padding: 2px;
  gap: 2px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
}

.eval-type-seg__btn {
  height: 26px;
  padding: 0 var(--app-space-3);
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease, box-shadow var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-text-color-primary);
  }
  &.is-active {
    background: var(--eval-surface);
    box-shadow: var(--eval-shadow-segment);
    color: var(--td-text-color-primary);
    font-weight: 500;
  }
}

.eval-tool-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 var(--app-space-2);
  border: 1px solid transparent;
  border-radius: var(--app-radius-sm);
  background: transparent;
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  transition: color var(--app-motion-fast) ease, background-color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-text-color-primary);
    background: var(--eval-surface);
    border-color: var(--eval-hairline);
  }
}

.eval-runs__search {
  width: 220px;

  @media (max-width: 640px) {
    width: 100%;
  }
}

.eval-batch-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding: var(--app-space-1) var(--app-space-2) var(--app-space-1) var(--app-space-3);
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline-strong);
  background: var(--eval-surface);
  box-shadow: var(--eval-shadow-segment);
}

.eval-batch-bar__count {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-primary);
  margin-right: var(--app-space-1);
}

.eval-card__table-wrap {
  display: flex;
  flex-direction: column;
  overflow-x: auto;
}

.eval-table-footer {
  display: flex;
  justify-content: flex-end;
  padding: var(--app-space-3) var(--app-space-4);
  border-top: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
}

.eval-cell-muted {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.eval-cell-mono {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);

  &.is-muted {
    color: var(--td-text-color-placeholder);
  }
}

.eval-type-pill {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: var(--app-radius-xs);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.eval-score-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 38px;
  height: 22px;
  padding: 0 7px;
  border-radius: var(--app-radius-pill);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  font-weight: 500;
  border: 1px solid var(--eval-hairline);

  &.is-success {
    color: var(--td-success-color-7);
    background: var(--td-success-color-1);
    border-color: var(--td-success-color-2);
  }
  &.is-warning {
    color: var(--td-warning-color-7);
    background: var(--td-warning-color-1);
    border-color: var(--td-warning-color-2);
  }
  &.is-danger {
    color: var(--td-error-color-7);
    background: var(--td-error-color-1);
    border-color: var(--td-error-color-2);
  }
}

.eval-status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-status__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--td-gray-color-5);

  &.is-completed {
    background: var(--td-success-color);
  }
  &.is-running {
    background: var(--app-accent-blue);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--app-accent-blue) 20%, transparent);
    animation: eval-pulse 1.4s ease-in-out infinite;
  }
  &.is-failed {
    background: var(--td-error-color);
  }
  &.is-cancelled {
    background: var(--td-warning-color);
  }
}

.eval-row-ops {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-3);
}

.eval-op-btn {
  padding: 0;
  border: 0;
  background: transparent;
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  transition: color var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-text-color-primary);
  }
  &.is-danger:hover {
    color: var(--td-error-color-6);
  }
}

.eval-runs__table,
.eval-results__table {
  :deep(.t-table__header th) {
    background: var(--eval-canvas);
    font-size: var(--app-text-xs);
    font-weight: 500;
    color: var(--td-text-color-secondary);
    border-bottom: 1px solid var(--eval-hairline);
  }

  :deep(.t-table__header th:first-child),
  :deep(.t-table__body td:first-child) {
    padding-left: var(--app-space-6);
  }

  :deep(.t-table__body tr) {
    cursor: pointer;
    transition: background-color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1);
  }

  :deep(.t-table__body tr:last-child td) {
    border-bottom: 0;
  }
}

.eval-runs__table {
  :deep(.t-table__body tr.is-active-run) {
    background: var(--eval-surface-subtle);

    td:first-child {
      box-shadow: inset 2px 0 0 var(--td-text-color-primary);
    }
  }
}

.eval-detail-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-4);
  padding: var(--app-space-5) var(--app-space-6);
  background: var(--eval-surface);
  border-bottom: 1px solid var(--eval-hairline);

  @media (max-width: 900px) {
    padding: var(--app-space-4);
  }
}

.eval-detail-header__main {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  min-width: 0;
  flex: 1;
}

.eval-detail-meta-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-2);
  font-size: var(--app-text-xs);
  line-height: 1.35;
  color: var(--td-text-color-secondary);
}

.eval-detail-status {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.eval-detail-sep {
  color: var(--td-text-color-placeholder);
}

.eval-detail-mono {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  color: var(--td-text-color-placeholder);
}

.eval-detail-header__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: 0;
  color: var(--td-text-color-primary);
}

.eval-detail-header__actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  flex-shrink: 0;
}

.eval-card__progress {
  width: 160px;
}

.eval-collapse-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 32px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-sm);
  background: var(--eval-surface);
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
  cursor: pointer;
  transition: color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1), background-color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1), border-color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1);

  &:hover {
    color: var(--td-text-color-primary);
    background: var(--eval-surface-hover);
    border-color: var(--eval-hairline-strong);
  }
}

.eval-detail-block {
  padding: var(--app-space-5) var(--app-space-6);
  background: var(--eval-surface);
  border-bottom: 1px solid var(--eval-hairline);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);

  @media (max-width: 900px) {
    padding: var(--app-space-4);
  }
}

.eval-block-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

.eval-block-title {
  margin: 0;
  font-size: var(--app-text-md);
  font-weight: 500;
  line-height: 1.4;
  letter-spacing: 0;
  color: var(--td-text-color-primary);
}

.eval-metrics-board {
  display: grid;
  grid-template-columns: 2fr 1fr;
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  overflow: hidden;

  @media (max-width: 1080px) {
    grid-template-columns: 1fr;
  }
}

.eval-metrics-group {
  display: flex;
  flex-direction: column;
  min-width: 0;

  &--quality {
    border-right: 1px solid var(--eval-hairline);

    @media (max-width: 1080px) {
      border-right: 0;
      border-bottom: 1px solid var(--eval-hairline);
    }
  }
}

.eval-metrics-group__head {
  height: 36px;
  padding: 0 var(--app-space-5);
  display: flex;
  align-items: center;
  border-bottom: 1px solid var(--eval-hairline);
  font-size: var(--app-text-xs);
  font-weight: 500;
  letter-spacing: 0;
  color: var(--td-text-color-secondary);
}

.eval-metrics-row {
  display: grid;
  flex: 1;

  &--4 {
    grid-template-columns: repeat(4, minmax(0, 1fr));

    @media (max-width: 640px) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  &--2 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.eval-metric-cell {
  padding: var(--app-space-4) var(--app-space-5);
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: var(--app-space-2);
  min-width: 0;
  border-right: 1px solid var(--eval-hairline);

  &:last-child {
    border-right: 0;
  }

  @media (max-width: 640px) {
    &:nth-child(2n) {
      border-right: 0;
    }
    &:nth-child(n + 3) {
      border-top: 1px solid var(--eval-hairline);
    }
  }
}

.eval-metric-cell__label {
  font-size: var(--app-text-xs);
  line-height: 1.35;
  letter-spacing: 0;
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.eval-metric-cell__val-row {
  min-height: 32px;
  display: flex;
  align-items: baseline;
  gap: var(--app-space-1);
}

.eval-metric-cell__val {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xl);
  font-weight: 500;
  line-height: 1.1;
  letter-spacing: 0;
  color: var(--td-text-color-primary);

  &.is-primary {
    font-size: var(--app-text-3xl);
    font-weight: 600;
  }
  &.is-muted {
    color: var(--td-text-color-placeholder);
  }
  &.is-success {
    color: var(--td-success-color-6);
  }
  &.is-warning {
    color: var(--td-warning-color-6);
  }
  &.is-danger {
    color: var(--td-error-color-6);
  }
}

.eval-metric-cell__unit {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-attr-inline {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  padding-top: var(--app-space-1);
}

.eval-attr-inline__label {
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
}

.eval-attr-inline__list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--app-space-2);
}

.eval-attr-item {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  height: 28px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-sm);
  background: var(--eval-canvas);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-attr-item__cnt {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  color: var(--td-text-color-primary);
}

.eval-detail-cases {
  display: flex;
  flex-direction: column;
  background: var(--eval-surface);
}

.eval-cases-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-3);

  @media (max-width: 900px) {
    padding: var(--app-space-4) var(--app-space-4) var(--app-space-3);
  }
}

.eval-cases-head__left {
  display: inline-flex;
  align-items: baseline;
  gap: var(--app-space-2);
}

.eval-quiet-count {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-cases-head__hint {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-detail-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding: 0 var(--app-space-6) var(--app-space-4);
  background: var(--eval-surface);
  border-bottom: 1px solid var(--eval-hairline);

  @media (max-width: 900px) {
    padding: 0 var(--app-space-4) var(--app-space-4);
  }
}

.eval-duration-cell {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--app-space-2);
}

.eval-row-chevron {
  font-size: var(--app-text-base);
  line-height: 1;
  color: var(--td-text-color-placeholder);
  transition: color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1), transform var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1);
}

.eval-results__table {
  :deep(.t-table__header th:last-child),
  :deep(.t-table__body td:last-child) {
    padding-right: var(--app-space-6);
  }

  :deep(.t-table__body tr:hover) .eval-row-chevron {
    color: var(--td-text-color-primary);
    transform: translateX(2px);
  }
}

.eval-filter-input {
  width: 240px;
}

.eval-filter-select {
  width: 136px;
}

.eval-verdict-pill {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 var(--app-space-2);
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-xs);
  border: 1px solid var(--eval-hairline);

  &.is-pass {
    color: var(--td-success-color-7);
    background: var(--td-success-color-1);
    border-color: var(--td-success-color-2);
  }
  &.is-fail {
    color: var(--td-error-color-7);
    background: var(--td-error-color-1);
    border-color: var(--td-error-color-2);
  }
  &.is-needs_review {
    color: var(--td-warning-color-7);
    background: var(--td-warning-color-1);
    border-color: var(--td-warning-color-2);
  }
}
</style>

<style lang="less">
/* 逐题链路诊断抽屉 teleport 到 body，需全局样式打通 body 高度链，使步骤轨迹左侧按窗口剩余高度自适应滚动 */
.t-drawer.eval-trace-drawer .t-drawer__body {
  display: flex;
  flex-direction: column;
  min-height: 0;
}
</style>
