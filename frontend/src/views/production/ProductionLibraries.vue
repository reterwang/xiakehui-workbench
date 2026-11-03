<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { productionAPI, type ProductionDocument, type ProductionLibrary } from '@/api/production'
import { listModels, type ModelConfig } from '@/api/model'
import { useAuthStore } from '@/stores/auth'
import EmptyState from '@/components/EmptyState.vue'
import ResourceIcon from '@/components/icons/ResourceIcon.vue'
import FolderImport from './FolderImport.vue'
import FileImport from './FileImport.vue'
import ProductionWorkbench from './ProductionWorkbench.vue'
import { exportLibrary } from './export'

const auth = useAuthStore(), route = useRoute(), router = useRouter()
const libraries = ref<ProductionLibrary[]>([]), documents = ref<ProductionDocument[]>([])
const models = ref<ModelConfig[]>([]), model = ref(''), selected = ref<string[]>([])
const library = computed(() => libraries.value.find(l => l.id === route.query.library))
const detail = computed(() => !!route.query.document && !!library.value)
const search = ref(''), status = ref(''), sort = ref('newest')
const loading = ref(false), working = ref(false), importing = ref(false), error = ref(''), notice = ref('')
const busy = computed(() => loading.value || working.value || importing.value)
const createVisible = ref(false), name = ref(''), description = ref('')
const canEdit = computed(() => auth.hasRole('contributor'))
const labels: Record<string, string> = { unprocessed: '未处理', queued: '等待处理', running: '生产中', succeeded: '生产完成', failed: '处理失败' }
const statusOptions = computed(() => [{ label: '全部状态', value: '' }, ...Object.entries(labels).map(([value, label]) => ({ label, value }))])
const sortOptions = [{ label: '导入时间：最新', value: 'newest' }, { label: '导入时间：最早', value: 'oldest' }, { label: '文档名称', value: 'title' }]
const modelOptions = computed(() => models.value.map(m => ({ label: m.display_name || m.name, value: m.id })))
const statusTheme = (value: string): 'default' | 'primary' | 'warning' | 'success' | 'danger' => value === 'succeeded' ? 'success' : value === 'failed' ? 'danger' : value === 'running' ? 'primary' : value === 'queued' ? 'warning' : 'default'
const formatDate = (value: string) => new Date(value).toLocaleDateString('zh-CN')
const visible = computed(() => documents.value.filter(d => `${d.title} ${d.source_path} ${d.domain}`.toLowerCase().includes(search.value.toLowerCase()) && (!status.value || d.status === status.value)).sort((a, b) => sort.value === 'title' ? a.title.localeCompare(b.title, 'zh-CN') : sort.value === 'oldest' ? a.created_at.localeCompare(b.created_at) : b.created_at.localeCompare(a.created_at)))
const allSelected = computed(() => visible.value.length > 0 && visible.value.every(d => selected.value.includes(d.id)))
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
  const version = ++generation, id = typeof route.query.library === 'string' ? route.query.library : ''
  const [libs, docs] = await Promise.all([productionAPI.libraries(), id ? productionAPI.list(id) : Promise.resolve([])])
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
  } catch (e) { if (!disposed && version === scopeVersion) error.value = message(e) }
  finally { if (version === scopeVersion) loading.value = false }
}
async function openLibrary(id: string) { if (!busy.value) await router.replace({ query: { library: id } }) }
async function back() { if (!busy.value) await router.replace({ query: {} }) }
async function create() {
  await action(async () => {
    const check = scopeCheck(), l = await productionAPI.createLibrary(name.value, description.value); check()
    const libs = await productionAPI.libraries(); check()
    libraries.value = libs; createVisible.value = false; name.value = ''; description.value = ''
    await router.replace({ query: { library: l.id } })
  })
}
async function openDocument(id: string) { if (!busy.value) await router.replace({ query: { library: library.value!.id, document: id } }) }
async function closeDocument() { await router.replace({ query: { library: library.value!.id } }); await load() }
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
  if (!busy.value && !detail.value && documents.value.some(d => ['running', 'queued'].includes(d.status))) {
    try { await refresh() } catch { /* Manual refresh reports errors. */ }
  }
  if (!disposed) timer = setTimeout(poll, 3000)
}
watch(() => route.query.library, () => { generation++; documents.value = []; selected.value = []; search.value = ''; status.value = ''; load() })
watch(() => auth.effectiveTenantId, () => {
  scopeVersion++; generation++; libraries.value = []; documents.value = []; selected.value = []; models.value = []; model.value = ''
  working.value = false; importing.value = false; createVisible.value = false; name.value = ''; description.value = ''
  if (route.query.library) router.replace({ query: {} }); else load()
})
function mayLeave() { if (working.value || importing.value) { notice.value = '正在导入、提交或导出，请等待完成后离开。'; return false } return true }
function beforeUnload(event: BeforeUnloadEvent) { if (working.value || importing.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(mayLeave)
onMounted(async () => { window.addEventListener('beforeunload', beforeUnload); await load(); poll() })
onBeforeUnmount(() => { disposed = true; generation++; scopeVersion++; clearTimeout(timer); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<template>
  <ProductionWorkbench v-if="detail && library" :key="library.id" :library-id="library.id" :library-name="library.name" @back="closeDocument" />
  <main v-else class="libraries">
    <header class="page-header">
      <div class="page-title">
        <div class="title-row">
          <h2 v-if="!library"><ResourceIcon type="knowledge" :size="24" />资料库</h2>
          <h2 v-else><button type="button" class="breadcrumb-link" :disabled="busy" @click="back">资料库</button><t-icon name="chevron-right" class="breadcrumb-sep" /><span>{{ library.name }}</span></h2>
          <div class="header-actions">
            <t-button v-if="!library && canEdit" variant="text" theme="default" size="small" class="header-action-btn" :disabled="busy" @click="createVisible = true">
              <template #icon><t-icon name="folder-add" size="16px" /></template>
              创建资料库
            </t-button>
          </div>
        </div>
        <p class="page-subtitle">{{ library ? (library.description || '管理项目资料，识别内容单元并进行语义打标。') : '按项目组织清洗后的资料，独立管理生产过程和成果。' }}</p>
      </div>
    </header>
    <div v-if="error" class="page-alert"><t-alert theme="error" :message="error" :close="false" /></div>
    <div v-if="notice" class="page-alert"><t-alert theme="success" :message="notice" :close="false" /></div>
    <div v-if="loading" class="libraries-main loading-state"><t-loading size="small" /><span>正在加载…</span></div>
    <div v-else-if="!library" class="libraries-main">
      <div v-if="route.query.library" class="page-alert"><t-alert theme="error" message="资料库不存在或无权访问，请返回资料库列表。" :close="false" /></div>
      <div v-if="libraries.length" class="cards">
        <button v-for="l in libraries" :key="l.id" type="button" class="library-card" :disabled="busy" @click="openLibrary(l.id)">
          <div class="card-header"><span class="library-avatar"><t-icon name="folder" size="18px" /></span><span class="card-title">{{ l.name }}</span></div>
          <div class="card-content"><p class="card-description">{{ l.description || '项目生产资料' }}</p></div>
          <div class="card-bottom"><span class="library-meta">{{ l.document_count }} 份资料</span><span class="library-meta">{{ formatDate(l.created_at) }}</span></div>
        </button>
      </div>
      <EmptyState v-else title="还没有资料库" description="创建项目资料库，开始整理清洗后的资料。" icon="folder">
        <t-button v-if="canEdit" theme="primary" @click="createVisible = true">创建资料库</t-button>
      </EmptyState>
    </div>
    <div v-else class="libraries-main">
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
    <t-dialog v-model:visible="createVisible" header="创建资料库" :footer="false" width="520px">
      <form @submit.prevent="create" class="create-form">
        <p class="dialog-hint">用于项目分组管理，与知识库独立；资料仍按个人和空间隔离。</p>
        <label>名称<t-input v-model="name" maxlength="100" placeholder="例如：商业化项目" /></label>
        <label>项目说明<t-textarea v-model="description" maxlength="600" :autosize="{ minRows: 3, maxRows: 6 }" /></label>
        <div v-if="error" class="page-alert"><t-alert theme="error" :message="error" :close="false" /></div>
        <div class="dialog-actions">
          <t-button variant="outline" :disabled="busy" @click="createVisible = false">取消</t-button>
          <t-button theme="primary" type="submit" :disabled="busy || !name.trim()">创建</t-button>
        </div>
      </form>
    </t-dialog>
  </main>
</template>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.libraries {
  .resource-list-content();
  background: transparent;
}

.libraries-main {
  .resource-list-main();
}

.page-header {
  flex-shrink: 0;
  margin-bottom: 16px;
}

.page-title {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.title-row h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-3xl);
  font-weight: 600;
  line-height: 28px;
}

.breadcrumb-link {
  padding: 0;
  border: 0;
  background: none;
  color: var(--td-text-color-secondary);
  font: inherit;
  cursor: pointer;
}

.breadcrumb-link:hover:not(:disabled) {
  color: var(--td-text-color-primary);
}

.breadcrumb-link:disabled {
  cursor: default;
  opacity: .5;
}

.breadcrumb-sep {
  color: var(--td-text-color-placeholder);
  font-size: 16px;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}

.page-subtitle {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 22px;
}

.page-alert {
  margin: 8px 0;
}

.loading-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.cards {
  .resource-card-grid();
}

.library-card {
  .resource-card();
  .resource-card-footer();
  width: 100%;
  font: inherit;
  text-align: left;
  appearance: none;
}

.library-avatar {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 28px;
  width: 28px;
  height: 28px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-brand-color);
}

.library-meta {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.libraries-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding-bottom: 12px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.count-label {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  white-space: nowrap;
}

.toolbar-search {
  width: 260px;
}

.toolbar-select {
  width: 150px;
}

.batch-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  padding: 10px 12px;
  margin-bottom: 12px;
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.batch-model {
  width: 220px;
}

.muted {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm);
}

.table-wrap {
  overflow: auto;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

table {
  width: 100%;
  border-collapse: collapse;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  text-align: left;
}

th {
  position: sticky;
  top: 0;
  z-index: 1;
  padding: 10px 12px;
  border-bottom: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-weight: 500;
  white-space: nowrap;
}

td {
  padding: 12px;
  border-bottom: 1px solid var(--td-component-stroke);
  vertical-align: middle;
  overflow-wrap: anywhere;
}

tbody tr:hover {
  background: var(--td-bg-color-container-hover);
}

.check-cell {
  width: 40px;
}

.doc-title {
  padding: 0;
  border: 0;
  background: none;
  color: var(--td-text-color-primary);
  font: inherit;
  font-weight: 500;
  text-align: left;
  cursor: pointer;
}

.doc-title:hover:not(:disabled) {
  color: var(--td-brand-color);
}

.doc-title:disabled {
  cursor: default;
  opacity: .5;
}

.create-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding-top: 4px;
}

.create-form label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.dialog-hint {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 20px;
}

.dialog-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 4px;
}

@media (max-width: 720px) {
  .libraries {
    padding: var(--app-space-4) var(--app-space-4) 0;
  }

  .toolbar-search,
  .toolbar-select,
  .batch-model {
    width: 100%;
  }

  .batch-bar .muted {
    width: 100%;
  }

  .table-wrap {
    margin-top: 4px;
  }
}
</style>
