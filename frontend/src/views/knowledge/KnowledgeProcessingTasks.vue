<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { get } from '@/utils/request'
import { reparseKnowledge } from '@/api/knowledge-base'
import { triggerSync, type SyncLog } from '@/api/datasource'
import DataSourceSyncLogs from './settings/DataSourceSyncLogs.vue'
import { listProcessingTasks, retryProcessingTasks, type ProcessingTask, type ProcessingStep } from '@/api/knowledge-base/processingTasks'
import KnowledgeProcessingTimeline from '@/components/knowledge-processing-timeline.vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import { withKnowledgeReadContext } from '@/api/knowledge-base/knowledgeReadOptions'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const kbId = computed(() => String(route.params.kbId || ''))
const basePath = computed(() => route.path.replace(/\/processing-tasks\/?$/, ''))
const context = computed(() => ({ agent_id: typeof route.query.agent_id === 'string' ? route.query.agent_id : undefined,
  agent_source_tenant_id: typeof route.query.agent_source_tenant_id === 'string' ? route.query.agent_source_tenant_id : undefined }))
const kbName = ref('')
const tasks = ref<ProcessingTask[]>([])
const counts = ref<Record<string, number>>({})
const total = ref(0)
const page = ref(1)
const query = ref('')
const state = ref('')
const sourceBatch = ref('')
const batches = ref<Record<string,string>>({})
const tab = ref('documents')
const loading = ref(false)
const error = ref('')
const canRetry = ref(false)
const autoRefresh = ref(true)
const busy = ref(false)
const selected = ref<Array<string | number>>([])
const detail = ref<ProcessingTask>()
const drawer = ref(false)
const syncs = ref<(SyncLog & { source_name: string })[]>([])
const syncPage = ref(1)
const syncTotal = ref(0)
const syncDetail=ref<{id:string;name:string}>()
const syncDrawer=ref(false)
let revision = 0
let timer: ReturnType<typeof setTimeout> | undefined
const states = ['pending', 'processing', 'completed', 'partial_failed', 'failed', 'cancelled']
const columns = computed(() => [
  ...(canRetry.value ? [{ colKey: 'row-select', type: 'multiple' as const, width: 46, checkProps: ({row}: {row: ProcessingTask}) => ({disabled: !row.retryable_steps}) }] : []),
  {colKey: 'title', title: t('processingTasks.document'), minWidth: 180},
  {colKey: 'source', title: t('processingTasks.source'), width: 100},
  {colKey: 'state', title: t('processingTasks.status'), width: 120},
  {colKey: 'updated_at', title: t('processingTasks.updated'), width: 160},
  {colKey: 'actions', title: t('processingTasks.actions'), width: 250},
])
const syncColumns = computed(() => [
  {colKey: 'source_name', title: t('processingTasks.source'), minWidth: 160, ellipsis: true},
  {colKey: 'status', title: t('processingTasks.status'), width: 120},
  {colKey: 'items_total', title: t('processingTasks.total'), width: 90},
  {colKey: 'items_failed', title: t('processingTasks.failed'), width: 90},
  {colKey: 'started_at', title: t('processingTasks.started'), width: 160},
  {colKey: 'actions', title: t('processingTasks.actions'), width: 190},
])
const tone = (value: string): 'success' | 'warning' | 'danger' | 'primary' | 'default' =>
  value === 'completed' || value === 'success' ? 'success' : value === 'failed' ? 'danger' : value === 'partial_failed' || value === 'partial' ? 'warning' : value === 'processing' || value === 'running' ? 'primary' : 'default'
const date = (value: string) => value ? new Date(value).toLocaleString() : '—'
const sourceName = (value: string) => value === 'web' ? t('processingTasks.upload') : value === 'feishu' ? t('datasource.connector.feishu') : value || t('processingTasks.unknown')
const statusName = (value: string) => t(`processingTasks.states.${value}`)
const stepName = (step: ProcessingStep) => step.name.startsWith('multimodal.image[') ? `${t('processingTasks.imageStep')} ${Number(step.name.match(/\[(\d+)\]/)?.[1] || 0) + 1}${step.name.endsWith('.ocr') ? ' · OCR' : step.name.endsWith('.caption') ? ` · ${t('processingTasks.caption')}` : ''}` :
  step.name === 'recovery.failed_images' ? t('processingTasks.recovery') :
  ['docreader','chunking','embedding','multimodal','postprocess'].includes(step.name) ? t(`processingTasks.stages.${step.name}`) : step.name

function schedule() {
  if (timer) clearTimeout(timer)
  if (autoRefresh.value) timer = setTimeout(() => { void load() }, 10000)
}
async function load() {
  const version = ++revision
  loading.value = true
  error.value = ''
  try {
    if (tab.value === 'documents') {
      const response = await listProcessingTasks(kbId.value, {page: page.value, page_size: 20, query: query.value, state: state.value, batch: sourceBatch.value}, context.value)
      if (version !== revision) return
      tasks.value = response.data.tasks
      counts.value = response.data.counts
      batches.value = response.data.batches || {}
      total.value = response.data.total
      canRetry.value = response.can_retry
      selected.value = selected.value.filter(id => tasks.value.some(row => row.id === id && row.retryable_steps > 0))
      if (drawer.value && detail.value) detail.value = tasks.value.find(row => row.id === detail.value?.id) || detail.value
    } else {
      const response: any = await get(withKnowledgeReadContext(`/api/v1/knowledge-bases/${encodeURIComponent(kbId.value)}/processing-syncs?page=${syncPage.value}`, context.value))
      if (version !== revision) return
      syncs.value = response.data || []
      syncTotal.value = response.total || 0
    }
  } catch {
    if (version === revision) error.value = t('processingTasks.loadFailed')
  } finally {
    if (version === revision) { loading.value = false; schedule() }
  }
}
async function retry(rows: ProcessingTask[], stepID = '') {
  if (busy.value || !canRetry.value) return
  busy.value = true
  try {
    const result = await retryProcessingTasks(kbId.value, rows.map(row => row.id), stepID)
    const accepted = result.data.filter(item => item.accepted).length
    if (accepted) MessagePlugin.success(t('processingTasks.accepted', {count: accepted}))
    if (accepted < rows.length) MessagePlugin.warning(t('processingTasks.someRejected'))
    selected.value = []
    await load()
  } catch { MessagePlugin.error(t('processingTasks.actionFailed')) }
  finally { busy.value = false }
}
async function rebuild(row: ProcessingTask) {
  if (busy.value) return
  busy.value = true
  try { await reparseKnowledge(row.id); MessagePlugin.success(t('processingTasks.rebuildAccepted')); await load() }
  catch { MessagePlugin.error(t('processingTasks.actionFailed')) }
  finally {busy.value = false}
}
async function resync(id: string) {
  if (busy.value) return
  busy.value = true
  try { await triggerSync(id); MessagePlugin.success(t('processingTasks.syncAccepted')); await load() }
  catch { MessagePlugin.error(t('processingTasks.actionFailed')) }
  finally {busy.value = false}
}
function openDetail(row: ProcessingTask) { detail.value = row; drawer.value = true }
function selectRows(keys: Array<string | number>) { selected.value = keys }
watch([kbId, () => route.query.agent_id, () => route.query.agent_source_tenant_id], async () => {
  revision++; tasks.value = []; selected.value = []; drawer.value = false; canRetry.value = false; page.value = 1
  try { const response: any = await get(withKnowledgeReadContext(`/api/v1/knowledge-bases/${encodeURIComponent(kbId.value)}`, context.value)); kbName.value = response.data?.name || '' }
  catch { kbName.value = '' }
  await load()
}, {immediate: true})
watch([tab, state, sourceBatch], () => {page.value = 1; syncPage.value = 1; selected.value = []; void load()})
watch(autoRefresh, schedule)
onBeforeUnmount(() => {revision++; if (timer) clearTimeout(timer)})
</script>

<template>
  <div class="processing-tasks">
    <div class="processing-main">
      <div class="processing-breadcrumb">
        <t-button size="small" variant="text" @click="router.push({path: basePath, query: route.query})">
          <template #icon><t-icon name="chevron-left" /></template>
          {{ kbName || t('processingTasks.back') }}
        </t-button>
      </div>
      <div class="processing-header">
        <div class="processing-heading">
          <h2><t-icon name="queue" />{{ t('processingTasks.title') }}</h2>
          <p>{{ t('processingTasks.description') }}</p>
        </div>
        <div class="processing-controls">
          <span>{{ t('processingTasks.autoRefresh') }}</span>
          <t-switch v-model="autoRefresh" size="small" :aria-label="t('processingTasks.autoRefresh')" />
          <t-button size="small" variant="outline" :loading="loading" @click="load">
            <template #icon><t-icon name="refresh" /></template>
            {{ t('processingTasks.refresh') }}
          </t-button>
        </div>
      </div>
      <t-tabs v-model="tab" size="medium"><t-tab-panel value="documents" :label="t('processingTasks.documents')" /><t-tab-panel value="sync" :label="t('processingTasks.sync')" /></t-tabs>
      <template v-if="tab === 'documents'">
        <div class="processing-summary">
          <t-button v-for="item in states" :key="item" size="small" :variant="state === item ? 'base' : 'text'" :theme="state === item ? 'primary' : 'default'" @click="state = state === item ? '' : item">
            <span class="processing-count">{{ statusName(item) }} <strong>{{ counts[item] || 0 }}</strong></span>
          </t-button>
        </div>
        <div class="processing-toolbar">
          <t-input v-model="query" class="processing-search" clearable :placeholder="t('processingTasks.search')" @enter="page = 1; load()" @clear="page = 1; load()"><template #prefix-icon><t-icon name="search" /></template></t-input>
          <t-select v-model="sourceBatch" class="processing-batch" clearable filterable :placeholder="t('processingTasks.batchFilter')" :options="Object.entries(batches).map(([value,label]) => ({value,label}))" />
          <t-popconfirm v-if="canRetry" :content="t('processingTasks.retryConfirm')" @confirm="retry(tasks.filter(row => selected.includes(row.id)))"><t-button :disabled="!selected.length || busy" :loading="busy"><template #icon><t-icon name="refresh" /></template>{{ t('processingTasks.retrySelected') }} ({{ selected.length }})</t-button></t-popconfirm>
        </div>
        <t-alert v-if="error" theme="error" :message="error" />
        <div class="processing-table"><t-table row-key="id" size="small" table-layout="fixed" :table-content-width="canRetry ? 'max(100%, 856px)' : 'max(100%, 810px)'" :data="tasks" :columns="columns" :loading="loading" :selected-row-keys="selected" hover @select-change="selectRows">
          <template #title="{row}">
            <div class="processing-document">
              <t-button size="small" variant="text" class="processing-document-title" :title="row.title" @click="openDetail(row)">
                {{ row.title }}
              </t-button>
              <small v-if="row.batch_label">{{ t('processingTasks.batch') }}: {{ row.batch_label }}</small>
              <small v-if="!row.history_available">{{ t('processingTasks.legacy') }}</small>
            </div>
          </template>
          <template #source="{row}">{{ sourceName(row.source) }}</template>
          <template #state="{row}"><t-tag :theme="tone(row.state)" variant="light">{{ statusName(row.state) }}</t-tag><small v-if="row.failed_steps" class="processing-failure">{{ t('processingTasks.failedSteps', {count: row.failed_steps}) }}</small></template>
          <template #updated_at="{row}">{{ date(row.updated_at) }}</template>
          <template #actions="{row}">
            <div class="processing-actions">
              <t-button size="small" variant="text" @click="openDetail(row)">{{ t('processingTasks.details') }}</t-button>
              <t-popconfirm v-if="canRetry && row.retryable_steps" :content="t('processingTasks.retryConfirm')" @confirm="retry([row])">
                <t-button size="small" variant="text" :disabled="busy">{{ t('processingTasks.retryFailed') }}</t-button>
              </t-popconfirm>
              <t-popconfirm v-if="canRetry && !['pending','processing','cancelled'].includes(row.state)" theme="warning" :content="t('processingTasks.rebuildConfirm')" @confirm="rebuild(row)">
                <t-button size="small" variant="text" theme="warning" :disabled="busy">{{ t('processingTasks.rebuild') }}</t-button>
              </t-popconfirm>
            </div>
          </template>
        </t-table></div>
        <t-pagination v-model="page" :total="total" :page-size="20" :show-page-size="false" @current-change="load" />
      </template>
      <template v-else>
        <t-alert theme="info" :message="t('processingTasks.syncHint')" />
        <t-alert v-if="error" theme="error" :message="error" />
        <div class="processing-table"><t-table row-key="id" size="small" table-layout="fixed" table-content-width="max(100%, 810px)" :data="syncs" :columns="syncColumns" :loading="loading" hover>
          <template #status="{row}"><t-tag :theme="tone(row.status)" variant="light">{{ statusName(row.status) }}</t-tag></template>
          <template #started_at="{row}">{{ date(row.started_at) }}</template>
          <template #actions="{row}">
            <div class="processing-actions">
              <t-button size="small" variant="text" @click="syncDetail={id:row.data_source_id,name:row.source_name};syncDrawer=true">{{ t('processingTasks.details') }}</t-button>
              <t-popconfirm v-if="canRetry && ['failed','partial'].includes(row.status)" :content="t('processingTasks.syncConfirm')" @confirm="resync(row.data_source_id)">
                <t-button size="small" variant="text" :disabled="busy">{{ t('processingTasks.resync') }}</t-button>
              </t-popconfirm>
            </div>
          </template>
        </t-table></div>
        <t-pagination v-model="syncPage" :total="syncTotal" :page-size="20" :show-page-size="false" @current-change="load" />
      </template>
      <p class="processing-footnote">{{ t('processingTasks.retention') }}</p>
    </div>
    <SettingDrawer v-model:visible="drawer" :title="detail?.title || t('processingTasks.details')" :description="t('processingTasks.detailsHint')" icon="queue" width="900px" hide-footer>
      <template v-if="detail">
        <t-alert v-if="detail.state === 'partial_failed'" theme="warning" :message="t('processingTasks.partialHint')" />
        <t-alert v-if="!detail.history_available" theme="info" :message="t('processingTasks.legacy')" />
        <section class="setting-drawer__section"><h3>{{ t('processingTasks.steps') }}</h3>
          <article v-for="step in detail.steps" :key="step.id" class="processing-step"><div><strong>{{ stepName(step) }}</strong><t-tag :theme="step.recovered ? 'success' : tone(step.status)" variant="light">{{ step.recovered ? t('processingTasks.recovered') : statusName(step.status) }}</t-tag><p v-if="step.error && !step.recovered">{{ step.error }}</p><small v-if="step.max_retry">{{ t('processingTasks.retryCount', {current:step.retried,max:step.max_retry}) }} · {{ step.auto_retry ? t('processingTasks.autoRetry') : t('processingTasks.manualRetry') }}</small></div><t-popconfirm v-if="canRetry && step.retryable" :content="t('processingTasks.retryConfirm')" @confirm="retry([detail], step.id)"><t-button size="small" variant="outline" :disabled="busy">{{ t('processingTasks.retry') }}</t-button></t-popconfirm></article>
        </section>
        <KnowledgeProcessingTimeline :key="detail.id" :knowledge-id="detail.id" :doc-title="detail.title" :auto-poll="autoRefresh" :read-options="context" read-only />
      </template>
    </SettingDrawer>
    <DataSourceSyncLogs v-if="syncDetail" v-model:visible="syncDrawer" :data-source-id="syncDetail.id" :data-source-name="syncDetail.name" :knowledge-base-id="kbId" :read-options="context" />
  </div>
</template>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.processing-tasks { .resource-list-content(); }
.processing-main { .resource-list-main(); }

.processing-breadcrumb {
  margin-bottom: var(--app-space-2);

  .t-button {
    height: auto;
    max-width: 100%;
    padding-inline: 0;
    white-space: normal;
    text-align: start;
    overflow-wrap: anywhere;
  }
}

.processing-header,
.processing-controls,
.processing-toolbar,
.processing-summary,
.processing-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.processing-header {
  justify-content: space-between;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-3);
}

.processing-heading {
  flex: 1 1 22rem;
  min-width: 0;

  h2 {
    display: flex;
    align-items: center;
    gap: var(--app-space-2);
    margin: 0;
    font-size: var(--app-text-xl);
    color: var(--td-text-color-primary);
  }

  p {
    margin: var(--app-space-1) 0 0;
    color: var(--td-text-color-secondary);
  }
}

.processing-toolbar,
.processing-summary {
  margin: var(--app-space-3) 0;
}

.processing-count {
  display: inline-flex;
  align-items: baseline;
  gap: var(--app-space-1);
}

.processing-toolbar {
  .processing-search,
  .processing-batch {
    min-width: min(100%, 11rem);
  }

  .processing-search {
    flex: 0 1 17rem;
    width: auto;
  }

  .processing-batch {
    flex: 0 1 13rem;
    width: auto;
  }
}

.processing-table {
  margin-top: var(--app-space-3);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  overflow: hidden;
}

.processing-actions {
  gap: var(--app-space-1);
}

.processing-document {
  display: flex;
  flex-direction: column;
  align-items: flex-start;

  .processing-document-title {
    display: block;
    max-width: 100%;
    padding-inline: 0;
    text-align: start;

    :deep(.t-button__text) {
      display: block;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  }

  small {
    color: var(--td-text-color-placeholder);
    overflow-wrap: anywhere;
  }
}
.processing-failure{display:block;color:var(--td-warning-color);margin-top:var(--td-comp-margin-xs);}
.processing-footnote{color:var(--td-text-color-placeholder);margin-top:var(--td-comp-margin-l);}
.processing-step{display:flex;justify-content:space-between;gap:var(--td-comp-margin-m);padding:var(--td-comp-paddingTB-m) 0;border-bottom:1px solid var(--td-component-stroke);strong{margin-right:var(--td-comp-margin-s);}p{color:var(--td-warning-color);}}
:deep(.t-pagination){margin-top:var(--td-comp-margin-l);}
</style>
