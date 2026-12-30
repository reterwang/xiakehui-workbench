<template>
  <div class="eval-ds">
    <aside class="eval-ds__side">
      <div class="eval-ds__sidehead">
        <div class="eval-ds__sidehead-left">
          <span class="eval-ds__sidetitle">{{ t('aiEvaluation.datasets.title') }}</span>
          <span class="eval-ds__total-pill">{{ datasets.length }}</span>
        </div>
        <t-button v-if="canEdit" size="small" variant="outline" @click="openDatasetDialog()">
          {{ t('aiEvaluation.datasets.newDataset') }}
        </t-button>
      </div>
      <div v-if="!datasets.length" class="eval-ds__empty">{{ t('aiEvaluation.datasets.empty') }}</div>
      <div v-else class="eval-ds__list">
        <div
          v-for="ds in datasets"
          :key="ds.id"
          class="eval-ds__item"
          :class="{ 'is-active': selectedDatasetId === ds.id }"
          @click="selectDataset(ds.id)"
        >
          <div class="eval-ds__item-top">
            <div class="eval-ds__item-name" :title="ds.name">{{ ds.name }}</div>
            <span class="eval-ds__count">{{ t('aiEvaluation.datasets.caseCountUnit', { count: ds.case_count }) }}</span>
          </div>
          <div v-if="canEdit" class="eval-ds__item-ops" @click.stop>
            <button type="button" class="eval-op-btn" @click="openDatasetDialog(ds)">
              {{ t('aiEvaluation.common.edit') }}
            </button>
            <button type="button" class="eval-op-btn is-danger" @click="handleDeleteDataset(ds.id)">
              {{ t('aiEvaluation.common.delete') }}
            </button>
          </div>
        </div>
      </div>
    </aside>

    <section class="eval-ds__main">
      <template v-if="activeDataset">
        <div class="eval-ds__head">
          <div class="eval-ds__head-info">
            <div class="eval-ds__title-row">
              <h2 class="eval-ds__title">{{ activeDataset.name }}</h2>
              <span class="eval-ds__head-pill">{{ t('aiEvaluation.datasets.caseCountUnit', { count: cases.length }) }}</span>
            </div>
            <p v-if="activeDataset.description" class="eval-ds__desc">{{ activeDataset.description }}</p>
          </div>
          <div class="eval-ds__actions">
            <div class="eval-ds__action-group">
              <t-button v-if="canEdit" variant="outline" size="small" @click="importVisible = true">
                {{ t('aiEvaluation.datasets.import') }}
              </t-button>
              <t-button variant="outline" size="small" :disabled="!cases.length" @click="exportCsv">
                {{ t('aiEvaluation.datasets.exportCsv') }}
              </t-button>
              <t-button variant="outline" size="small" :disabled="!cases.length" @click="exportJsonl">
                {{ t('aiEvaluation.datasets.exportJsonl') }}
              </t-button>
            </div>
            <t-button v-if="canEdit" variant="outline" size="small" @click="openCaseDialog()">
              {{ t('aiEvaluation.datasets.newCase') }}
            </t-button>
            <t-button v-if="canEdit" theme="primary" size="small" :disabled="!cases.length" @click="batchVisible = true">
              {{ t('aiEvaluation.datasets.batchEval') }}
            </t-button>
          </div>
        </div>

        <div class="eval-table-card">
          <div class="eval-ds__toolbar">
            <div class="eval-ds__filters">
              <t-input
                v-model="caseKeyword"
                clearable
                size="small"
                class="eval-ds__search"
                :placeholder="t('aiEvaluation.datasets.searchPlaceholder')"
              />
              <t-select
                v-model="caseTagFilter"
                clearable
                size="small"
                class="eval-ds__tag-select"
                :placeholder="t('aiEvaluation.datasets.filterByTag')"
              >
                <t-option v-for="tag in availableCaseTags" :key="tag" :value="tag" :label="tag" />
              </t-select>
            </div>
            <span class="eval-ds__filter-count">{{ filteredCases.length }} / {{ cases.length }}</span>
          </div>

          <t-table class="eval-ds__table" :data="filteredCases" :columns="caseColumns" row-key="id" :loading="loadingCases" size="small">
            <template #seq_no="{ row }">
              <span class="eval-seq-mono">{{ row.seq_no }}</span>
            </template>
            <template #expected_sources="{ row }">
              <div v-if="row.expected_sources?.length" class="eval-chip-list">
                <span v-for="(src, idx) in row.expected_sources" :key="`${src}-${idx}`" class="eval-mini-pill" :title="src">
                  {{ src }}
                </span>
              </div>
              <span v-else class="eval-muted">—</span>
            </template>
            <template #expected_tools="{ row }">
              <div v-if="row.expected_tools?.length" class="eval-chip-list">
                <span v-for="(tool, idx) in row.expected_tools" :key="`${tool}-${idx}`" class="eval-mini-pill is-mono" :title="tool">
                  {{ tool }}
                </span>
              </div>
              <span v-else class="eval-muted">—</span>
            </template>
            <template #tags="{ row }">
              <div v-if="row.tags?.length" class="eval-chip-list">
                <span v-for="(tag, idx) in row.tags" :key="`${tag}-${idx}`" class="eval-mini-pill is-tag" :title="tag">
                  {{ tag }}
                </span>
              </div>
              <span v-else class="eval-muted">—</span>
            </template>
            <template #actions="{ row }">
              <div v-if="canEdit" class="eval-row-ops">
                <button type="button" class="eval-op-btn" @click="openCaseDialog(row)">
                  {{ t('aiEvaluation.common.edit') }}
                </button>
                <button type="button" class="eval-op-btn is-danger" @click="handleDeleteCase(row.id)">
                  {{ t('aiEvaluation.common.delete') }}
                </button>
              </div>
            </template>
          </t-table>
        </div>
      </template>
      <div v-else class="eval-ds__placeholder-card">
        <div class="eval-ds__placeholder-icon" aria-hidden="true">
          <t-icon name="folder-open" size="22px" />
        </div>
        <div class="eval-ds__placeholder">{{ t('aiEvaluation.datasets.placeholderSelect') }}</div>
      </div>
    </section>

    <t-dialog
      v-model:visible="datasetDialogVisible"
      attach="body"
      placement="center"
      :header="editingDatasetId ? t('aiEvaluation.datasets.editDatasetTitle') : t('aiEvaluation.datasets.createDatasetTitle')"
      @confirm="confirmDataset"
    >
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.name') }}</label>
        <t-input v-model="datasetForm.name" :placeholder="t('aiEvaluation.datasets.namePlaceholder')" />
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.description') }}</label>
        <t-textarea v-model="datasetForm.description" :autosize="{ minRows: 2, maxRows: 4 }" :placeholder="t('aiEvaluation.datasets.descriptionPlaceholder')" />
      </div>
    </t-dialog>

    <t-dialog
      v-model:visible="caseDialogVisible"
      attach="body"
      placement="center"
      :header="editingCaseId ? t('aiEvaluation.datasets.editCaseTitle') : t('aiEvaluation.datasets.createCaseTitle')"
      width="560px"
      @confirm="confirmCase"
    >
      <div class="eval-field">
        <label>{{ t('aiEvaluation.playground.query') }}</label>
        <t-textarea v-model="caseForm.query" :autosize="{ minRows: 2, maxRows: 5 }" />
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.playground.expectedAnswer') }}</label>
        <t-textarea v-model="caseForm.expected_answer" :autosize="{ minRows: 2, maxRows: 4 }" />
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.sourcesLabel') }}</label>
        <t-input v-model="caseForm.sourcesText" :placeholder="t('aiEvaluation.datasets.sourcesPlaceholder')" />
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.toolsLabel') }}</label>
        <t-input v-model="caseForm.toolsText" :placeholder="t('aiEvaluation.datasets.toolsPlaceholder')" />
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.tagsLabel') }}</label>
        <t-input v-model="caseForm.tagsText" :placeholder="t('aiEvaluation.datasets.tagsPlaceholder')" />
      </div>
    </t-dialog>

    <t-dialog v-model:visible="importVisible" attach="body" placement="center" :header="t('aiEvaluation.datasets.importTitle')" width="560px" @confirm="confirmImport">
      <p class="eval-import-hint">
        {{ t('aiEvaluation.datasets.importHintPrefix') }}{{ t('aiEvaluation.datasets.importHintColumns') }}
      </p>
      <div class="eval-import-bar">
        <input class="eval-import-input" type="file" accept=".csv,.xlsx,.xls,.jsonl,.json" @change="handleFileSelect" />
        <t-button size="small" variant="text" @click="downloadTemplate">
          {{ t('aiEvaluation.datasets.downloadTemplate') }}
        </t-button>
      </div>
      <div v-if="importPreview.length" class="eval-import-preview">
        <div>{{ t('aiEvaluation.datasets.parsedCount', { count: importPreview.length }) }}</div>
        <div v-for="(item, idx) in importPreview.slice(0, 3)" :key="idx" class="eval-preview-row">
          {{ idx + 1 }}. {{ item.query }}
        </div>
      </div>
    </t-dialog>

    <t-dialog v-model:visible="batchVisible" attach="body" placement="center" :header="t('aiEvaluation.datasets.batchTitle')" width="480px" @confirm="confirmBatchRun">
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.batchName') }}</label>
        <t-input v-model="batchForm.name" :placeholder="t('aiEvaluation.datasets.batchNamePlaceholder')" />
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.playground.agent') }}</label>
        <t-select v-model="batchForm.agent_id" :placeholder="t('aiEvaluation.playground.selectAgent')">
          <t-option v-for="ag in agents" :key="ag.id" :value="ag.id" :label="`${ag.name} (${ag.config?.agent_mode || 'smart-reasoning'})`" />
        </t-select>
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.playground.chatModel') }}</label>
        <t-select v-model="batchForm.model_id" clearable filterable :placeholder="t('aiEvaluation.playground.overrideModelPlaceholder')">
          <t-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="formatModelLabel(m)" />
        </t-select>
      </div>
      <div v-if="knowledgeBases?.length" class="eval-field">
        <label>{{ t('aiEvaluation.playground.overrideKb') }}</label>
        <t-select v-model="batchForm.knowledge_base_ids" multiple clearable filterable :placeholder="t('aiEvaluation.playground.overrideKbPlaceholder')">
          <t-option v-for="kb in knowledgeBases" :key="kb.id" :value="kb.id" :label="kb.name" />
        </t-select>
      </div>
      <div class="eval-field">
        <label>{{ t('aiEvaluation.datasets.concurrency') }}</label>
        <t-input-number v-model="batchForm.concurrency" :min="1" :max="5" />
      </div>
      <div class="eval-field-inline">
        <span>{{ t('aiEvaluation.playground.aiJudge') }}</span>
        <t-switch v-model="batchForm.judge_enabled" size="small" />
      </div>
      <div v-if="batchForm.judge_enabled" class="eval-field">
        <label>{{ t('aiEvaluation.playground.judgeModel') }}</label>
        <t-select v-model="batchForm.judge_model_id" clearable filterable :placeholder="t('aiEvaluation.playground.defaultChatModel')">
          <t-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="formatModelLabel(m)" />
        </t-select>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Papa from 'papaparse'
import * as XLSX from 'xlsx'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createEvalBatchRun,
  createEvalCase,
  createEvalDataset,
  deleteEvalCase,
  deleteEvalDataset,
  importEvalCases,
  listEvalCases,
  updateEvalCase,
  updateEvalDataset,
  type AIEvalCase,
  type AIEvalDataset,
  type AIEvalRun,
  type EvalCasePayload,
} from '@/api/aiEvaluation'
import { downloadTextFile, normalizeImportedRows, parseJsonlCases, splitListField } from './evalUtils'

const props = defineProps<{
  datasets: AIEvalDataset[]
  agents: Array<{ id: string; name: string; config?: { agent_mode?: string } }>
  chatModels: Array<{ id: string; name: string; is_default?: boolean }>
  knowledgeBases?: Array<{ id: string; name: string }>
  defaultChatModelId?: string
  canEdit: boolean
}>()

const emit = defineEmits<{
  (e: 'refresh'): void
  (e: 'batch-started', run: AIEvalRun): void
}>()

const { t } = useI18n()

function formatModelLabel(m: { name: string; is_default?: boolean }) {
  return m.is_default ? `${m.name}${t('aiEvaluation.defaultSuffix')}` : m.name
}

const selectedDatasetId = ref('')
const cases = ref<AIEvalCase[]>([])
const loadingCases = ref(false)
const caseKeyword = ref('')
const caseTagFilter = ref('')
let casesRequestSeq = 0
let casesAbortController: AbortController | null = null

const activeDataset = computed(() => props.datasets.find((d) => d.id === selectedDatasetId.value) || null)

const availableCaseTags = computed(() => {
  const set = new Set<string>()
  for (const c of cases.value) {
    for (const t of c.tags || []) {
      if (t) set.add(t)
    }
  }
  return Array.from(set).sort()
})

const filteredCases = computed(() => {
  const kw = caseKeyword.value.trim().toLowerCase()
  const tag = caseTagFilter.value
  return cases.value.filter((c) => {
    if (tag && !(c.tags || []).includes(tag)) return false
    if (!kw) return true
    return (
      c.query.toLowerCase().includes(kw) ||
      (c.expected_answer || '').toLowerCase().includes(kw) ||
      (c.expected_sources || []).some((s) => s.toLowerCase().includes(kw))
    )
  })
})

const caseColumns = computed(() => [
  { colKey: 'seq_no', title: '#', width: 52 },
  { colKey: 'query', title: t('aiEvaluation.datasets.colQuery'), ellipsis: true },
  { colKey: 'expected_answer', title: t('aiEvaluation.datasets.colExpectedAnswer'), ellipsis: true },
  { colKey: 'expected_sources', title: t('aiEvaluation.datasets.colExpectedSources'), width: 160, ellipsis: true },
  { colKey: 'expected_tools', title: t('aiEvaluation.datasets.colExpectedTools'), width: 130, ellipsis: true },
  { colKey: 'tags', title: t('aiEvaluation.datasets.colTags'), width: 120, ellipsis: true },
  { colKey: 'actions', title: t('aiEvaluation.datasets.colActions'), width: 100 },
])

watch(
  () => props.datasets,
  (list) => {
    if (!selectedDatasetId.value && list.length) {
      void selectDataset(list[0].id)
    } else if (selectedDatasetId.value && !list.some((d) => d.id === selectedDatasetId.value)) {
      selectedDatasetId.value = list[0]?.id || ''
      if (selectedDatasetId.value) {
        void loadCases(selectedDatasetId.value)
      } else {
        casesRequestSeq++
        casesAbortController?.abort()
        casesAbortController = null
        loadingCases.value = false
        cases.value = []
      }
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  casesRequestSeq++
  casesAbortController?.abort()
  casesAbortController = null
})

async function selectDataset(id: string) {
  selectedDatasetId.value = id
  await loadCases(id)
}

async function loadCases(id: string) {
  casesAbortController?.abort()
  const controller = new AbortController()
  casesAbortController = controller
  const reqSeq = ++casesRequestSeq
  loadingCases.value = true
  try {
    const items = await listEvalCases(id, controller.signal)
    if (reqSeq !== casesRequestSeq) return
    cases.value = items
  } catch (err) {
    if (controller.signal.aborted || reqSeq !== casesRequestSeq) return
    if ((err as { name?: string })?.name === 'CanceledError') return
    cases.value = []
  } finally {
    if (reqSeq === casesRequestSeq) {
      loadingCases.value = false
    }
  }
}

const datasetDialogVisible = ref(false)
const editingDatasetId = ref('')
const datasetForm = reactive({ name: '', description: '' })

function openDatasetDialog(ds?: AIEvalDataset) {
  editingDatasetId.value = ds?.id || ''
  datasetForm.name = ds?.name || ''
  datasetForm.description = ds?.description || ''
  datasetDialogVisible.value = true
}

async function confirmDataset() {
  if (!datasetForm.name.trim()) {
    MessagePlugin.warning(t('aiEvaluation.datasets.warnDatasetName'))
    return
  }
  try {
    if (editingDatasetId.value) {
      await updateEvalDataset(editingDatasetId.value, { name: datasetForm.name.trim(), description: datasetForm.description })
    } else {
      const created = await createEvalDataset({ name: datasetForm.name.trim(), description: datasetForm.description })
      selectedDatasetId.value = created.id
      cases.value = []
    }
    datasetDialogVisible.value = false
    MessagePlugin.success(t('aiEvaluation.common.saved'))
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.actionFailed'))
  }
}

async function handleDeleteDataset(id: string) {
  try {
    await deleteEvalDataset(id)
    MessagePlugin.success(t('aiEvaluation.common.deleted'))
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.deleteFailed'))
  }
}

const caseDialogVisible = ref(false)
const editingCaseId = ref('')
const caseForm = reactive({ query: '', expected_answer: '', sourcesText: '', toolsText: '', tagsText: '' })

function openCaseDialog(item?: AIEvalCase) {
  editingCaseId.value = item?.id || ''
  caseForm.query = item?.query || ''
  caseForm.expected_answer = item?.expected_answer || ''
  caseForm.sourcesText = (item?.expected_sources || []).join(', ')
  caseForm.toolsText = (item?.expected_tools || []).join(', ')
  caseForm.tagsText = (item?.tags || []).join(', ')
  caseDialogVisible.value = true
}

async function confirmCase() {
  if (!selectedDatasetId.value || !caseForm.query.trim()) {
    MessagePlugin.warning(t('aiEvaluation.datasets.warnCaseQuery'))
    return
  }
  const payload: EvalCasePayload = {
    query: caseForm.query.trim(),
    expected_answer: caseForm.expected_answer.trim(),
    expected_sources: splitListField(caseForm.sourcesText),
    expected_tools: splitListField(caseForm.toolsText),
    tags: splitListField(caseForm.tagsText),
  }
  try {
    if (editingCaseId.value) {
      await updateEvalCase(selectedDatasetId.value, editingCaseId.value, payload)
    } else {
      await createEvalCase(selectedDatasetId.value, payload)
    }
    caseDialogVisible.value = false
    MessagePlugin.success(t('aiEvaluation.common.saved'))
    await loadCases(selectedDatasetId.value)
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.saveFailed'))
  }
}

async function handleDeleteCase(caseId: string) {
  if (!selectedDatasetId.value) return
  try {
    await deleteEvalCase(selectedDatasetId.value, caseId)
    await loadCases(selectedDatasetId.value)
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.deleteFailed'))
  }
}

const importVisible = ref(false)
const importPreview = ref<EvalCasePayload[]>([])

async function handleFileSelect(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  if (!file) return
  const name = file.name.toLowerCase()
  try {
    if (name.endsWith('.csv')) {
      const text = await file.text()
      const parsed = Papa.parse<Record<string, unknown>>(text, { header: true, skipEmptyLines: true })
      importPreview.value = normalizeImportedRows(parsed.data)
    } else if (name.endsWith('.xlsx') || name.endsWith('.xls')) {
      const buf = await file.arrayBuffer()
      const wb = XLSX.read(buf, { type: 'array' })
      const sheet = wb.Sheets[wb.SheetNames[0]]
      const rows = XLSX.utils.sheet_to_json<Record<string, unknown>>(sheet)
      importPreview.value = normalizeImportedRows(rows)
    } else if (name.endsWith('.jsonl')) {
      importPreview.value = parseJsonlCases(await file.text())
    } else if (name.endsWith('.json')) {
      const raw = JSON.parse(await file.text())
      importPreview.value = Array.isArray(raw) ? normalizeImportedRows(raw) : []
    }
    if (!importPreview.value.length) MessagePlugin.warning(t('aiEvaluation.datasets.warnNoValidCases'))
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.datasets.parseFileFailed'))
  }
}

async function confirmImport() {
  if (!selectedDatasetId.value || !importPreview.value.length) return
  try {
    const res = await importEvalCases(selectedDatasetId.value, importPreview.value)
    MessagePlugin.success(t('aiEvaluation.datasets.importedCount', { count: res.imported }))
    importVisible.value = false
    importPreview.value = []
    await loadCases(selectedDatasetId.value)
    emit('refresh')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.datasets.importFailed'))
  }
}

function downloadTemplate() {
  downloadTextFile(
    'eval_cases_template.csv',
    'query,expected_answer,expected_sources,expected_tools,tags\n差旅报销需要在多少天内提交？,需要在30天内提交报销单。,财务报销手册,search_knowledge,财务\n',
    'text/csv;charset=utf-8',
  )
}

function exportCsv() {
  const rows = cases.value.map((c) => ({
    query: c.query,
    expected_answer: c.expected_answer || '',
    expected_sources: (c.expected_sources || []).join(';'),
    expected_tools: (c.expected_tools || []).join(';'),
    tags: (c.tags || []).join(';'),
  }))
  const csv = Papa.unparse(rows)
  downloadTextFile(`${activeDataset.value?.name || 'eval-cases'}.csv`, `\uFEFF${csv}`, 'text/csv;charset=utf-8')
}

function exportJsonl() {
  const content = cases.value
    .map((c) => JSON.stringify({
      query: c.query,
      expected_answer: c.expected_answer,
      expected_sources: c.expected_sources,
      expected_tools: c.expected_tools,
      tags: c.tags,
    }))
    .join('\n')
  downloadTextFile(`${activeDataset.value?.name || 'eval-cases'}.jsonl`, content)
}

const batchVisible = ref(false)
const batchForm = reactive({
  name: '',
  agent_id: '',
  model_id: '',
  knowledge_base_ids: [] as string[],
  concurrency: 3,
  judge_enabled: true,
  judge_model_id: '',
})

watch(() => props.agents, (list) => {
  if (!batchForm.agent_id && list.length) batchForm.agent_id = list[0].id
}, { immediate: true })

watch(() => props.defaultChatModelId, (id) => {
  if (!id) return
  if (!batchForm.judge_model_id) batchForm.judge_model_id = id
}, { immediate: true })

async function confirmBatchRun() {
  if (!selectedDatasetId.value || !batchForm.agent_id) {
    MessagePlugin.warning(t('aiEvaluation.datasets.warnSelectTargetAgent'))
    return
  }
  try {
    const run = await createEvalBatchRun({
      name: batchForm.name.trim() || undefined,
      dataset_id: selectedDatasetId.value,
      agent_id: batchForm.agent_id,
      model_id: batchForm.model_id || undefined,
      knowledge_base_ids: batchForm.knowledge_base_ids.length ? batchForm.knowledge_base_ids : undefined,
      concurrency: batchForm.concurrency,
      judge_enabled: batchForm.judge_enabled,
      judge_model_id: batchForm.judge_model_id || undefined,
    })
    batchVisible.value = false
    MessagePlugin.success(t('aiEvaluation.datasets.batchStarted'))
    emit('batch-started', run)
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.datasets.startBatchFailed'))
  }
}
</script>

<style scoped lang="less">
.eval-ds {
  flex: 1;
  min-height: 0;
  display: flex;
  overflow: hidden;
  background: var(--eval-canvas);

  @media (max-width: 900px) {
    flex-direction: column;
    overflow-y: auto;
  }
}

.eval-ds__side {
  width: 276px;
  flex-shrink: 0;
  background: var(--eval-surface);
  border-right: 1px solid var(--eval-hairline);
  display: flex;
  flex-direction: column;
  min-height: 0;

  @media (max-width: 900px) {
    width: 100%;
    border-right: 0;
    border-bottom: 1px solid var(--eval-hairline);
  }
}

.eval-ds__sidehead {
  flex-shrink: 0;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-4);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-ds__sidehead-left {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
}

.eval-ds__sidetitle {
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.eval-ds__total-pill,
.eval-ds__head-pill,
.eval-ds__filter-count {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.eval-ds__list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-2);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.eval-ds__item {
  position: relative;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-sm);
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease;

  &:hover {
    background: var(--eval-surface-hover);

    .eval-ds__item-ops {
      opacity: 1;
    }
  }

  &:focus-within .eval-ds__item-ops {
    opacity: 1;
  }

  &.is-active {
    background: var(--eval-surface-subtle);

    &::before {
      content: '';
      position: absolute;
      left: 0;
      top: 6px;
      bottom: 6px;
      width: 2px;
      border-radius: var(--app-radius-pill);
      background: var(--td-text-color-primary);
    }

    .eval-ds__item-ops {
      opacity: 1;
    }

    .eval-ds__count {
      border-color: var(--eval-hairline-strong);
      color: var(--td-text-color-primary);
    }
  }
}

.eval-ds__item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
}

.eval-ds__item-name {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.eval-ds__count {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  transition: color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

.eval-ds__item-ops {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin-top: var(--app-space-1);
  opacity: 0;
  transition: opacity var(--app-motion-fast) ease;

  @media (hover: none), (max-width: 900px) {
    opacity: 1;
  }
}

.eval-row-ops {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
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

.eval-ds__main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-5) var(--app-space-6);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);

  @media (max-width: 900px) {
    padding: var(--app-space-4);
    overflow-y: visible;
  }
}

.eval-ds__head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  flex-wrap: wrap;
  gap: var(--app-space-3);
}

.eval-ds__head-info {
  min-width: 0;
  flex: 1;
}

.eval-ds__title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.eval-ds__title {
  margin: 0;
  font-size: var(--app-text-2xl);
  font-weight: 600;
  letter-spacing: -0.02em;
  color: var(--td-text-color-primary);
}

.eval-ds__desc {
  margin: var(--app-space-1) 0 0;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  line-height: 1.5;
}

.eval-ds__actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.eval-ds__action-group {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding-right: var(--app-space-2);
  border-right: 1px solid var(--eval-hairline-strong);
}

.eval-table-card {
  border-radius: var(--app-radius-lg);
  background: var(--eval-surface);
  box-shadow: var(--eval-shadow-card);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.eval-ds__toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  background: var(--eval-canvas);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-ds__filters {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.eval-ds__search {
  width: 240px;
}

.eval-ds__tag-select {
  width: 160px;
}

.eval-ds__table {
  :deep(.t-table__header th) {
    background: var(--eval-canvas);
    font-size: var(--app-text-xs);
    font-weight: 500;
    color: var(--td-text-color-secondary);
    border-bottom: 1px solid var(--eval-hairline);
  }

  :deep(.t-table__body tr:last-child td) {
    border-bottom: 0;
  }
}

.eval-seq-mono {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-chip-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.eval-mini-pill {
  display: inline-flex;
  align-items: center;
  max-width: 140px;
  height: 20px;
  padding: 0 6px;
  border-radius: var(--app-radius-xs);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  &.is-mono {
    font-family: var(--app-font-family-mono);
    background: var(--eval-surface-subtle);
    color: var(--td-text-color-primary);
  }

  &.is-tag {
    border-radius: var(--app-radius-pill);
    background: var(--eval-surface-subtle);
  }
}

.eval-ds__empty {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
  text-align: center;
  padding: var(--app-space-8) var(--app-space-4);
}

.eval-ds__placeholder-card {
  flex: 1;
  min-height: 360px;
  border-radius: var(--app-radius-lg);
  background: var(--eval-surface);
  box-shadow: var(--eval-shadow-card);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-3);
  padding: var(--app-space-8) var(--app-space-4);
}

.eval-ds__placeholder-icon {
  width: 44px;
  height: 44px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  color: var(--td-text-color-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.eval-ds__placeholder {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
  text-align: center;
}

.eval-muted {
  color: var(--td-text-color-placeholder);
}

.eval-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-bottom: var(--app-space-3);

  label {
    font-size: var(--app-text-xs);
    font-weight: 500;
    color: var(--td-text-color-secondary);
  }
}

.eval-field-inline {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: var(--app-space-3);
  font-size: var(--app-text-sm);
  font-weight: 500;
}

.eval-import-hint {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  margin-top: 0;
  line-height: 1.6;
}

.eval-import-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  margin-bottom: var(--app-space-3);
  border: 1px dashed var(--eval-hairline-strong);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
}

.eval-import-input {
  min-width: 0;
  flex: 1;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-import-preview {
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  font-size: var(--app-text-sm);
}

.eval-preview-row {
  margin-top: var(--app-space-1);
  color: var(--td-text-color-primary);
}
</style>
