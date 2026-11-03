<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import { productionAPI, type ProductionDocument, type ProductionLibrary } from '@/api/production'
import { listModels, type ModelConfig } from '@/api/model'
import { useAuthStore } from '@/stores/auth'
import EmptyState from '@/components/EmptyState.vue'
import FolderImport from './FolderImport.vue'
import FileImport from './FileImport.vue'
import { exportLibrary } from './export'
import { libraryDetailState } from './navigation'

const props = defineProps<{ libraryId: string }>()
const auth = useAuthStore(), router = useRouter()
const libraries = ref<ProductionLibrary[]>([]), documents = ref<ProductionDocument[]>([])
const models = ref<ModelConfig[]>([]), model = ref(''), selected = ref<string[]>([])
const library = computed(() => libraries.value.find(l => l.id === props.libraryId))
const search = ref(''), status = ref(''), sort = ref('newest')
const loading = ref(false), working = ref(false), importing = ref(false), error = ref(''), notice = ref('')
const busy = computed(() => loading.value || working.value || importing.value)
const canEdit = computed(() => auth.hasRole('contributor'))
const labels: Record<string, string> = { unprocessed: '未处理', queued: '等待处理', running: '生产中', succeeded: '生产完成', failed: '处理失败' }
const statusOptions = computed(() => [{ label: '全部状态', value: '' }, ...Object.entries(labels).map(([value, label]) => ({ label, value }))])
const sortOptions = [{ label: '导入时间：最新', value: 'newest' }, { label: '导入时间：最早', value: 'oldest' }, { label: '文档名称', value: 'title' }]
const modelOptions = computed(() => models.value.map(m => ({ label: m.display_name || m.name, value: m.id })))
const statusTheme = (value: string): 'default' | 'primary' | 'warning' | 'success' | 'danger' => value === 'succeeded' ? 'success' : value === 'failed' ? 'danger' : value === 'running' ? 'primary' : value === 'queued' ? 'warning' : 'default'
const visible = computed(() => documents.value.filter(d => `${d.title} ${d.source_path} ${d.domain}`.toLowerCase().includes(search.value.toLowerCase()) && (!status.value || d.status === status.value)).sort((a, b) => sort.value === 'title' ? a.title.localeCompare(b.title, 'zh-CN') : sort.value === 'oldest' ? a.created_at.localeCompare(b.created_at) : b.created_at.localeCompare(a.created_at)))
const allSelected = computed(() => visible.value.length > 0 && visible.value.every(d => selected.value.includes(d.id)))
const scrollArea = ref<HTMLElement>()
let generation = 0, scopeVersion = 0, timer: ReturnType<typeof setTimeout> | undefined, disposed = false
function message(e: unknown) { const f = e as { response?: { data?: { message?: string } }; message?: string }; return f.response?.data?.message || f.message || '操作失败，请重试' }
function scopeCheck() {
  const version = scopeVersion, tenant = auth.effectiveTenantId
  return () => { if (disposed || version !== scopeVersion || tenant !== auth.effectiveTenantId) throw new Error('当前空间已切换，操作已停止') }
}
async function action(fn: () => Promise<void>) {
  if (busy.value) return
  const version = scopeVersion
  working.value = true; error.value = ''; notice.value = ''
  try { await fn() } catch (e) { if (!disposed && version === scopeVersion) error.value = message(e) }
  finally { if (version === scopeVersion) working.value = false }
}
async function refresh() {
  const version = ++generation
  const [libs, docs] = await Promise.all([productionAPI.libraries(), productionAPI.list(props.libraryId)])
  if (disposed || version !== generation) return
  libraries.value = libs; documents.value = docs
  selected.value = selected.value.filter(id => docs.some(d => d.id === id))
}
async function load() {
  const check = scopeCheck(), version = scopeVersion
  loading.value = true; error.value = ''; notice.value = ''
  try {
    await refresh(); check()
    const available = await listModels('KnowledgeQA'); check()
    models.value = available; model.value = available.some(m => m.id === model.value) ? model.value : available[0]?.id || ''
    const saved = libraryDetailState(auth.effectiveTenantId, props.libraryId)
    search.value = saved.search; status.value = saved.status; sort.value = saved.sort
    selected.value = saved.selected.filter(id => documents.value.some(d => d.id === id))
  } catch (e) { if (!disposed && version === scopeVersion) error.value = message(e) }
  finally { if (version === scopeVersion) loading.value = false }
}
async function openDocument(id: string) {
  if (busy.value) return
  await router.push({ name: 'productionWorkbench', params: { libraryId: props.libraryId, documentId: id } })
}
async function back() {
  if (busy.value) return
  await router.push({ name: 'knowledgeProduction' })
}
async function imported() { try { await refresh() } catch (e) { error.value = message(e) } }
function toggleAll() { selected.value = allSelected.value ? selected.value.filter(id => !visible.value.some(d => d.id === id)) : [...new Set([...selected.value, ...visible.value.map(d => d.id)])] }
function toggleRow(id: string, checked: boolean) {
  selected.value = checked ? [...new Set([...selected.value, id])] : selected.value.filter(item => item !== id)
}
async function processSelected() {
  if (!selected.value.length || !model.value || !library.value) return
  await action(async () => {
    const check = scopeCheck(), modelId = model.value
    const sources = documents.value.filter(d => selected.value.includes(d.id))
    const results: string[] = []; let count = 0
    for (const d of sources) {
      check()
      if (['queued', 'running'].includes(d.status)) { results.push(`${d.title}：正在处理，已跳过`); continue }
      try { await productionAPI.start(d.id, modelId); count++ } catch (e) { results.push(`${d.title}：${message(e)}`) }
    }
    check(); await refresh(); check(); notice.value = `已提交 ${count} 份资料。${results.join('；')}`
  })
}
async function exportAll() {
  await action(async () => {
    const check = scopeCheck(), name = library.value!.name
    await refresh(); check(); await exportLibrary(documents.value, name, check); check()
    notice.value = '整库已导出。未完成资料保留完整原文，处理状态见压缩包内清单。'
  })
}
async function poll() {
  if (disposed) return
  if (!busy.value && documents.value.some(d => ['running', 'queued'].includes(d.status))) {
    try { await refresh() } catch { /* Manual refresh reports errors. */ }
  }
  if (!disposed) timer = setTimeout(poll, 3000)
}
watch(() => auth.effectiveTenantId, () => {
  scopeVersion++; generation++; libraries.value = []; documents.value = []; selected.value = []; models.value = []; model.value = ''
  working.value = false; importing.value = false
  search.value = ''; status.value = ''; sort.value = 'newest'
  if (scrollArea.value) scrollArea.value.scrollTop = 0
  load()
})
function mayLeave() { if (working.value || importing.value) { notice.value = '正在导入、提交或导出，请等待完成后离开。'; return false } return true }
function beforeUnload(event: BeforeUnloadEvent) { if (working.value || importing.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(mayLeave)
onMounted(async () => {
  window.addEventListener('beforeunload', beforeUnload)
  await load()
  await nextTick()
  if (scrollArea.value) scrollArea.value.scrollTop = libraryDetailState(auth.effectiveTenantId, props.libraryId).scrollTop
  poll()
})
onBeforeUnmount(() => {
  const saved = libraryDetailState(auth.effectiveTenantId, props.libraryId)
  saved.search = search.value; saved.status = status.value; saved.sort = sort.value
  saved.selected = [...selected.value]
  saved.scrollTop = scrollArea.value?.scrollTop ?? 0
  disposed = true; generation++; scopeVersion++
  clearTimeout(timer); window.removeEventListener('beforeunload', beforeUnload)
})
</script>

<template>
  <main class="libraries">
    <header class="page-header">
      <div class="page-title">
        <div class="title-row">
          <h2>
            <button type="button" class="breadcrumb-link" :disabled="busy" @click="back">资料库</button>
            <t-icon name="chevron-right" class="breadcrumb-sep" />
            <span>{{ library?.name || '资料库详情' }}</span>
          </h2>
        </div>
        <p class="page-subtitle">{{ library ? (library.description || '管理项目资料，识别内容单元并进行语义打标。') : '资料库不存在或无权访问。' }}</p>
      </div>
    </header>
    <div v-if="error" class="page-alert"><t-alert theme="error" :message="error" :close="false" /></div>
    <div v-if="notice" class="page-alert"><t-alert theme="success" :message="notice" :close="false" /></div>
    <div v-if="loading" class="libraries-main loading-state"><t-loading size="small" /><span>正在加载…</span></div>
    <div v-else-if="library" ref="scrollArea" class="libraries-main">
      <div class="libraries-toolbar">
        <span class="count-label">{{ documents.length }} 份资料</span>
        <t-input v-model="search" class="toolbar-search" placeholder="搜索文档名称、业务或目录" clearable>
          <template #prefix-icon><t-icon name="search" size="16px" /></template>
        </t-input>
        <t-select v-model="status" class="toolbar-select" :options="statusOptions" placeholder="全部状态" clearable />
        <t-select v-model="sort" class="toolbar-select" :options="sortOptions" />
        <t-button variant="outline" :disabled="busy" @click="action(refresh)">刷新</t-button>
        <t-button variant="outline" :disabled="busy || !documents.length" @click="exportAll">导出整库 ZIP</t-button>
        <FolderImport v-if="canEdit" :key="`folder-${auth.effectiveTenantId}-${library.id}`" :library-id="library.id" :disabled="busy" @busy="importing = $event" @imported="imported" />
        <FileImport v-if="canEdit" :key="`files-${auth.effectiveTenantId}-${library.id}`" :library-id="library.id" :disabled="busy" @busy="importing = $event" @imported="imported" />
      </div>
      <div v-if="documents.length" class="batch-bar">
        <t-checkbox :checked="allSelected" :disabled="busy" @change="toggleAll" />
        <span>已选择 {{ selected.length }} 份</span>
        <t-select v-model="model" class="batch-model" :options="modelOptions" placeholder="选择对话模型" />
        <t-button v-if="canEdit" theme="primary" :disabled="busy || !selected.length || !model" @click="processSelected">识别打标（{{ selected.length }}）</t-button>
        <span class="muted">已完成资料再次处理将保留历史；运行中的任务自动跳过。</span>
      </div>
      <EmptyState v-if="!documents.length" title="资料库为空" description="支持 UTF-8 Markdown／TXT，或选择飞书导出的资料类型文件夹。导入文件夹会继承目录中的资料类型、业务领域和完整路径。" icon="folder" />
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th class="check-cell"><t-checkbox :checked="allSelected" :disabled="busy" @change="toggleAll" /></th>
              <th>文档名称</th><th>业务领域 / 资料类型</th><th>来源目录</th><th>处理状态</th><th>导入时间</th><th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="d in visible" :key="d.id">
              <td class="check-cell"><t-checkbox :checked="selected.includes(d.id)" :disabled="busy" @change="(checked: boolean) => toggleRow(d.id, checked)" /></td>
              <td><button class="doc-title" :disabled="busy" @click="openDocument(d.id)">{{ d.title }}</button></td>
              <td>{{ d.domain || '未填写' }} / {{ d.document_type || '未填写' }}</td>
              <td>{{ d.source_path || '本地文件' }}</td>
              <td><t-tag variant="light" :theme="statusTheme(d.status)">{{ labels[d.status] || d.status }}</t-tag></td>
              <td>{{ new Date(d.created_at).toLocaleString('zh-CN') }}</td>
              <td><t-button variant="text" size="small" :disabled="busy" @click="openDocument(d.id)">查看 / 生产</t-button></td>
            </tr>
          </tbody>
        </table>
        <EmptyState v-if="!visible.length" title="没有匹配的资料" description="调整搜索或筛选条件后重试。" icon="search" />
      </div>
    </div>
    <div v-else class="libraries-main">
      <div class="page-alert"><t-alert theme="error" message="资料库不存在或无权访问，请返回资料库列表。" :close="false" /></div>
    </div>
  </main>
</template>

<style scoped lang="less">
@import './libraries.less';
</style>
