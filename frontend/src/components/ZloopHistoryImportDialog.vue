<template>
  <t-dialog :visible="true" :header="copy(mode === 'results' ? 'results' : 'title')" :footer="false"
    :close-btn="!busy" :close-on-overlay-click="!busy" :close-on-esc-keydown="!busy" width="min(700px, 95vw)"
    @close="close">
    <div class="history-import" :aria-busy="loading || busy">
      <t-loading v-if="mode === 'checking'" size="small" />
      <template v-else-if="mode === 'connection' || (mode === 'picker' && needsConnection(error))">
        <p>{{ copy('authRequired') }}</p>
        <t-button @click="connect">{{ copy('connect') }}</t-button>
      </template>
      <template v-else-if="mode === 'unavailable'">
        <p role="status">{{ copy('unavailable') }}</p>
        <t-button variant="outline" @click="initialize">{{ t('common.retry') }}</t-button>
      </template>
      <template v-else-if="mode === 'picker'">
        <p>{{ copy('description') }}</p>
        <p class="connection">{{ copy('connected') }}</p>
        <div class="filters">
          <t-input v-model="keyword" clearable :maxlength="100" :placeholder="copy('search')"
            :aria-label="copy('search')" :disabled="busy">
            <template #prefix-icon><t-icon name="search" /></template>
          </t-input>
          <select v-model="range" :aria-label="copy('dateFilter')" :disabled="busy">
            <option value="30">{{ copy('recent30') }}</option>
            <option value="7">{{ copy('recent7') }}</option>
            <option value="custom">{{ copy('custom') }}</option>
          </select>
        </div>
        <div v-if="range === 'custom'" class="filters dates">
          <label>{{ copy('from') }} <input v-model="from" type="date" :disabled="busy" /></label>
          <label>{{ copy('to') }} <input v-model="to" type="date" :disabled="busy" /></label>
        </div>
        <div v-if="!windowFilter" role="status">{{ copy('dateInvalid') }}</div>
        <div v-else-if="error" role="alert" class="failure">
          {{ copy('listFailed') }}
          <t-button variant="text" @click="load">{{ t('common.retry') }}</t-button>
        </div>
        <div v-else-if="loading" role="status"><t-loading size="small" /></div>
        <div v-else class="candidates">
          <table :aria-label="copy('title')">
            <thead><tr><th scope="col" :aria-label="copy('columnTitle')"></th>
              <th scope="col">{{ copy('columnTitle') }}</th><th scope="col">{{ copy('columnSource') }}</th>
              <th scope="col">{{ copy('columnDate') }}</th></tr></thead>
            <tbody>
              <tr v-for="item in items" :key="item.key" :class="{ imported: isImported(item), selected: selected.has(item.key) }">
                <td class="pick-cell"><input :id="`zloop-pick-${item.key}`" type="checkbox"
                  :aria-label="copy(isImported(item) ? 'imported' : 'pick', { title: title(item) })"
                  :checked="selected.has(item.key) && !isImported(item)" :disabled="disabled(item)"
                  @change="toggle(item)" /></td>
                <td v-if="isImported(item)"><strong>{{ title(item) }}</strong><small>{{ copy('success') }}</small></td>
                <td v-else><label :for="`zloop-pick-${item.key}`">{{ title(item) }}</label></td>
                <td>{{ copy(`sources.${sourceGroup(item.source)}`) }}</td>
                <td><time :datetime="item.updated_at">{{ dateFormat.format(new Date(item.updated_at)) }}</time></td>
              </tr>
              <tr v-if="!items.length"><td colspan="4" class="empty">{{ copy('empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="pagination" v-if="previousCursors.length || nextCursor">
          <t-button size="small" variant="outline" :disabled="!previousCursors.length || busy || loading"
            @click="pageBack">{{ copy('previous') }}</t-button>
          <span>{{ copy('page', { page: previousCursors.length + 1 }) }}</span>
          <t-button size="small" variant="outline" :disabled="!nextCursor || busy || loading"
            @click="pageNext">{{ copy('next') }}</t-button>
        </div>
        <p class="muted">{{ copy('policy') }}</p>
        <div class="actions">
          <span aria-live="polite">{{ busy ? copy('progress', progress) : copy('count', { count: selected.size, limit: ZLOOP_IMPORT_LIMIT }) }}</span>
          <t-button v-if="selected.size" size="small" variant="text" :disabled="busy" @click="selected.clear()">{{ copy('clear') }}</t-button>
          <div class="spacer"></div>
          <t-button variant="outline" :disabled="busy" @click="close">{{ t('common.cancel') }}</t-button>
          <t-button :loading="busy" :disabled="!selected.size || loading || !!error || !windowFilter"
            @click="run([...selected.values()])">{{ copy('confirm') }}</t-button>
        </div>
      </template>
      <template v-else>
        <p>{{ copy('resultHint') }}</p>
        <div class="totals" aria-live="polite">
          <span v-for="state in states" :key="state" class="tag" :class="state">
            {{ copy(state) }} {{ results.filter(result => result.status === state).length }}
          </span>
          <span v-if="busy">{{ copy('progress', progress) }}</span>
        </div>
        <ul class="result-list">
          <li v-for="result in results" :key="result.item.key">
            <div><strong>{{ title(result.item) }}</strong><small>{{ copy(resultHint(result)) }}</small></div>
            <span class="tag" :class="result.status">{{ copy(result.status) }}</span>
            <t-button v-if="result.session_id" size="small" variant="text" :disabled="busy" @click="open(result.session_id)">
              {{ copy('open') }}
            </t-button>
          </li>
        </ul>
        <div class="actions">
          <t-button variant="outline" :disabled="busy" @click="backToList">{{ copy('back') }}</t-button>
          <div class="spacer"></div>
          <t-button v-if="hasConnectionFailure" variant="outline" :disabled="busy" @click="connect">{{ copy('connect') }}</t-button>
          <t-button v-if="retryable.length" variant="outline" :loading="busy" @click="run(retryable, true)">{{ copy('retryFailed') }}</t-button>
          <t-button :disabled="busy" @click="close">{{ copy('done') }}</t-button>
        </div>
      </template>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { getZloopStatus, importZloopHistory, listZloopHistory, type ZloopHistoryItem, type ZloopHistoryImport } from '@/api/zloop'
import { toolboxLocation } from '@/config/toolbox'
import { ZLOOP_IMPORT_LIMIT, zloopHistoryWindow } from './zloopHistoryFilter'

type Result = { item: ZloopHistoryItem; status: ZloopHistoryImport['status'] | 'failed'; session_id?: string; error?: string }
const emit = defineEmits<{ close: []; imported: []; open: [id: string] }>()
const { t, locale } = useI18n()
const router = useRouter()
const copy = (key: string, values: Record<string, string | number> = {}) => t(`zloopConnection.history.${key}`, values)
const dateFormat = computed(() => new Intl.DateTimeFormat(locale.value, { month: 'short', day: 'numeric' }))
const states = ['success', 'skipped', 'failed'] as const
const mode = ref<'checking' | 'connection' | 'unavailable' | 'picker' | 'results'>('checking')
const range = ref<'7' | '30' | 'custom'>('30')
const keyword = ref('')
const from = ref('')
const to = ref('')
const windowFilter = computed(() => zloopHistoryWindow(range.value, from.value, to.value))
const selected = ref(new Map<string, ZloopHistoryItem>())
const imported = ref(new Set<string>())
const items = ref<ZloopHistoryItem[]>([])
const results = ref<Result[]>([])
const progress = ref({ current: 0, total: 0 })
const error = ref('')
const loading = ref(false)
const busy = ref(false)
const cursor = ref('')
const nextCursor = ref('')
const previousCursors = ref<string[]>([])
const lifecycle = new AbortController()
let listController: AbortController | undefined
let loadTimer: ReturnType<typeof setTimeout> | undefined

function codeOf(cause: unknown) {
  return (cause as { error?: { code?: string } } | undefined)?.error?.code || 'IMPORT_FAILED'
}

function needsConnection(code?: string) {
  return ['AUTH_REQUIRED', 'REAUTH_REQUIRED', 'IDENTITY_MISMATCH', 'BINDING_REVOKED', 'STALE_BINDING'].includes(code ?? '')
}

const hasConnectionFailure = computed(() => results.value.some(result => needsConnection(result.error)))
const retryable = computed(() => results.value.filter(result => result.status === 'failed' && !needsConnection(result.error)
  && !['INVALID_HANDLE', 'HISTORY_EMPTY', 'OUTPUT_TOO_LARGE', 'HISTORY_TOO_LARGE'].includes(result.error ?? '')).map(result => result.item))

function resultHint(result: Result) {
  if (result.status !== 'failed') return result.status === 'success' ? 'successHint' : 'skippedHint'
  if (needsConnection(result.error)) return 'authRequired'
  if (result.error === 'INVALID_HANDLE') return 'expired'
  if (result.error === 'HISTORY_EMPTY') return 'noMessages'
  if (result.error === 'HISTORY_TOO_LARGE' || result.error === 'OUTPUT_TOO_LARGE') return 'tooLarge'
  return 'importFailed'
}

function sourceGroup(source: string) {
  if (['chat', 'pc_web'].includes(source)) return 'web'
  if (['desktop', 'zloop_desktop'].includes(source)) return 'desktop'
  if (['mobile', 'zloop_mobile'].includes(source)) return 'mobile'
  if (['cli', 'zloop_cli'].includes(source)) return 'cli'
  if (['tag', 'feishu_bot'].includes(source)) return 'feishu'
  return source === 'loop' ? 'loop' : 'unknown'
}

const title = (item: ZloopHistoryItem) => item.title || copy('untitled')
const isImported = (item: ZloopHistoryItem) => item.imported || imported.value.has(item.key)
const disabled = (item: ZloopHistoryItem) => busy.value || isImported(item)
  || (!selected.value.has(item.key) && selected.value.size >= ZLOOP_IMPORT_LIMIT)

function toggle(item: ZloopHistoryItem) {
  if (disabled(item)) return
  if (!selected.value.delete(item.key)) selected.value.set(item.key, item)
}

async function initialize() {
  mode.value = 'checking'
  try {
    const state = await getZloopStatus(lifecycle.signal)
    if (lifecycle.signal.aborted) return
    if (!state.available || !state.data?.history_import) mode.value = 'unavailable'
    else if (state.data.authorization.status !== 'active') mode.value = 'connection'
    else {
      mode.value = 'picker'
      await load()
    }
  } catch {
    if (!lifecycle.signal.aborted) mode.value = 'unavailable'
  }
}

async function load() {
  listController?.abort()
  const controller = new AbortController()
  listController = controller
  error.value = ''
  items.value = []
  nextCursor.value = ''
  const bounds = windowFilter.value
  loading.value = !!bounds
  if (!bounds) return
  try {
    const reply = await listZloopHistory({ ...bounds, keyword: keyword.value.trim() }, cursor.value, controller.signal)
    if (controller.signal.aborted) return
    if (!reply.data || !Array.isArray(reply.data.items)) throw reply
    items.value = reply.data.items
    nextCursor.value = reply.data.next_cursor
    for (const item of reply.data.items) {
      if (isImported(item)) selected.value.delete(item.key)
      else if (selected.value.has(item.key)) selected.value.set(item.key, item)
    }
  } catch (cause) {
    if (!controller.signal.aborted) error.value = codeOf(cause)
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}

function resetPage() {
  cursor.value = ''
  previousCursors.value = []
  nextCursor.value = ''
}

watch([keyword, range, from, to], () => {
  if (mode.value !== 'picker' || busy.value) return
  clearTimeout(loadTimer)
  listController?.abort()
  resetPage()
  items.value = []
  error.value = ''
  loading.value = !!windowFilter.value
  loadTimer = setTimeout(() => void load(), 300)
})

function pageNext() {
  if (!nextCursor.value || loading.value || busy.value) return
  previousCursors.value.push(cursor.value)
  cursor.value = nextCursor.value
  void load()
}

function pageBack() {
  if (!previousCursors.value.length || loading.value || busy.value) return
  cursor.value = previousCursors.value.pop() ?? ''
  void load()
}

async function run(batch: ZloopHistoryItem[], retry = false) {
  if (busy.value || !batch.length || batch.length > ZLOOP_IMPORT_LIMIT) return
  busy.value = true
  if (!retry) results.value = []
  for (const [index, item] of batch.entries()) {
    if (lifecycle.signal.aborted) return
    progress.value = { current: index + 1, total: batch.length }
    let result: Result
    try {
      const reply = await importZloopHistory(item.handle, lifecycle.signal)
      if (!reply.data?.session_id || !['success', 'skipped'].includes(reply.data.status)) throw reply
      result = { item, ...reply.data }
    } catch (cause) {
      result = { item, status: 'failed', error: codeOf(cause) }
    }
    if (lifecycle.signal.aborted) return
    if (result.session_id) imported.value.add(item.key)
    if (retry) results.value = results.value.map(previous => previous.item.key === item.key ? result : previous)
    else results.value.push(result)
  }
  if (results.value.some(result => result.session_id)) emit('imported')
  selected.value.clear()
  mode.value = 'results'
  busy.value = false
}

function backToList() {
  resetPage()
  mode.value = 'picker'
  void load()
}

function close() {
  if (!busy.value) emit('close')
}

function connect() {
  close()
  void router.push(toolboxLocation('zloop'))
}

function open(id: string) {
  close()
  emit('open', id)
}

onMounted(initialize)
onBeforeUnmount(() => {
  lifecycle.abort()
  listController?.abort()
  clearTimeout(loadTimer)
})
</script>

<style scoped lang="less">
.history-import { display: grid; gap: 12px; }
.connection { color: var(--td-success-color); }
.filters, .pagination, .actions, .totals { display: flex; align-items: center; gap: 8px; }
.filters { flex-wrap: wrap; }
.filters :deep(.t-input__wrap) { flex: 1; min-width: 160px; }
.filters select, .filters input[type="date"] {
  min-height: 32px; color: var(--td-text-color-primary); background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke); border-radius: var(--td-radius-default); padding: 4px 8px;
}
.candidates { overflow: auto; max-height: 42vh; border: 1px solid var(--td-component-stroke); border-radius: var(--td-radius-default); }
table { width: 100%; border-collapse: collapse; text-align: left; }
th, td { padding: 8px 10px; border-bottom: 1px solid var(--td-component-stroke); }
th { background: var(--td-bg-color-secondarycontainer); }
th, time { white-space: nowrap; }
tr:last-child td { border-bottom: 0; }
td label { cursor: pointer; }
td, li strong { overflow-wrap: anywhere; }
small { display: block; color: var(--td-text-color-secondary); }
.pick-cell { width: 40px; text-align: center; }
.pick-cell input { accent-color: var(--td-brand-color); }
tbody tr:not(.imported):is(.selected, :hover) { background: var(--td-brand-color-light); }
.imported { color: var(--td-text-color-secondary); background: var(--td-bg-color-secondarycontainer); }
.imported input { cursor: default; }
.pagination { justify-content: flex-end; }
.actions { flex-wrap: wrap; border-top: 1px solid var(--td-component-stroke); padding-top: 12px; }
.empty, .muted { color: var(--td-text-color-secondary); }
.empty { text-align: center; }
.spacer { flex: 1; }
.tag { font-size: var(--app-text-xs); background: var(--td-bg-color-secondarycontainer); border-radius: var(--td-radius-default); padding: 2px 8px; white-space: nowrap; }
.tag.success { color: var(--td-success-color); }
.tag.failed, .failure { color: var(--td-error-color); }
.result-list { max-height: 40vh; overflow: auto; list-style: none; margin: 0; padding: 0; }
.result-list li { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; gap: 8px; align-items: center; padding: 8px 0; }
.result-list li + li { border-top: 1px solid var(--td-component-stroke); }
</style>
