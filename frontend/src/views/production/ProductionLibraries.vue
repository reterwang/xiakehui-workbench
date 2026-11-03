<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { productionAPI, type ProductionDocument, type ProductionLibrary } from '@/api/production'
import { listModels, type ModelConfig } from '@/api/model'
import { useAuthStore } from '@/stores/auth'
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
const dialog = ref<HTMLDialogElement>(), name = ref(''), description = ref('')
const canEdit = computed(() => auth.hasRole('contributor'))
const labels: Record<string, string> = { unprocessed: '未处理', queued: '等待处理', running: '生产中', succeeded: '生产完成', failed: '处理失败' }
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
    libraries.value = libs; dialog.value?.close(); name.value = ''; description.value = ''
    await router.replace({ query: { library: l.id } })
  })
}
async function openDocument(id: string) { if (!busy.value) await router.replace({ query: { library: library.value!.id, document: id } }) }
async function closeDocument() { await router.replace({ query: { library: library.value!.id } }); await load() }
async function imported() { try { await refresh() } catch (e) { error.value = message(e) } }
function toggleAll() { selected.value = allSelected.value ? selected.value.filter(id => !visible.value.some(d => d.id === id)) : [...new Set([...selected.value, ...visible.value.map(d => d.id)])] }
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
  working.value = false; importing.value = false; dialog.value?.close(); name.value = ''; description.value = ''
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
    <header><div><div class="breadcrumb"><button v-if="library" :disabled="busy" @click="back">知识生产</button><span v-else>知识生产</span><span v-if="library"> / {{ library.name }}</span></div><h1>{{ library ? library.name : '资料库' }}</h1><p>{{ library ? library.description || '管理项目资料，识别内容单元并进行语义打标。' : '按项目组织清洗后的资料，独立管理生产过程和成果。' }}</p></div><button v-if="!library && canEdit" class="primary" :disabled="busy" @click="dialog?.showModal()">＋ 创建资料库</button></header>
    <div v-if="error" class="banner error" role="alert">{{ error }}</div><div v-if="notice" class="banner" role="status">{{ notice }}</div>
    <p v-if="loading">正在加载…</p>
    <template v-else-if="!library"><div v-if="route.query.library" class="banner error">资料库不存在或无权访问，请返回资料库列表。</div><div class="cards"><button v-for="l in libraries" :key="l.id" class="library-card" :disabled="busy" @click="openLibrary(l.id)"><span class="folder">▤</span><h2>{{ l.name }}</h2><p>{{ l.description || '项目生产资料' }}</p><small>{{ l.document_count }} 份资料 · {{ new Date(l.created_at).toLocaleDateString('zh-CN') }}</small></button></div></template>
    <template v-else>
      <div class="toolbar"><span>{{ documents.length }} 份资料</span><input v-model="search" placeholder="搜索文档名称、业务或目录" aria-label="搜索资料" /><select v-model="status" aria-label="筛选状态"><option value="">全部状态</option><option v-for="(label, key) in labels" :key="key" :value="key">{{ label }}</option></select><select v-model="sort" aria-label="排序"><option value="newest">导入时间：最新</option><option value="oldest">导入时间：最早</option><option value="title">文档名称</option></select><button :disabled="busy" @click="action(refresh)">刷新</button><button :disabled="busy || !documents.length" @click="exportAll">导出整库 ZIP</button><FolderImport v-if="canEdit" :key="`folder-${auth.effectiveTenantId}-${library.id}`" :library-id="library.id" :disabled="busy" @busy="importing = $event" @imported="imported" /><FileImport v-if="canEdit" :key="`files-${auth.effectiveTenantId}-${library.id}`" :library-id="library.id" :disabled="busy" @busy="importing = $event" @imported="imported" /></div>
      <div v-if="documents.length" class="batch"><span>已选择 {{ selected.length }} 份</span><select v-model="model" :disabled="busy" aria-label="批量生产模型"><option value="">选择对话模型</option><option v-for="m in models" :key="m.id" :value="m.id">{{ m.display_name || m.name }}</option></select><button v-if="canEdit" class="primary" :disabled="busy || !selected.length || !model" @click="processSelected">识别打标（{{ selected.length }}）</button><span class="muted">已完成资料再次处理将保留历史；运行中的任务自动跳过。</span></div>
      <div v-if="!documents.length" class="empty"><span>▤</span><h2>资料库为空，添加文档开始生产</h2><p>支持 UTF-8 Markdown／TXT，或选择飞书导出的资料类型文件夹。</p><p>导入文件夹会继承目录中的资料类型、业务领域和完整路径。</p></div>
      <div v-else class="table-wrap"><table><thead><tr><th><input type="checkbox" aria-label="全选筛选结果" :checked="allSelected" :disabled="busy" @change="toggleAll" /></th><th>文档名称</th><th>业务领域 / 资料类型</th><th>来源目录</th><th>处理状态</th><th>导入时间</th><th>操作</th></tr></thead><tbody><tr v-for="d in visible" :key="d.id"><td><input v-model="selected" type="checkbox" :value="d.id" :aria-label="`选择 ${d.title}`" :disabled="busy" /></td><td><button class="link" :disabled="busy" @click="openDocument(d.id)">{{ d.title }}</button></td><td>{{ d.domain || '未填写' }} / {{ d.document_type || '未填写' }}</td><td>{{ d.source_path || '本地文件' }}</td><td><span class="status" :class="d.status">{{ labels[d.status] || d.status }}</span></td><td>{{ new Date(d.created_at).toLocaleString('zh-CN') }}</td><td><button class="link" :disabled="busy" @click="openDocument(d.id)">查看 / 生产</button></td></tr></tbody></table><p v-if="!visible.length" class="empty">没有匹配的资料</p></div>
    </template>
    <dialog ref="dialog" @cancel="busy && $event.preventDefault()"><form @submit.prevent="create"><h2>创建资料库</h2><p>用于项目分组管理，与知识库独立；资料仍按个人和空间隔离。</p><label>名称<input v-model="name" required maxlength="100" placeholder="例如：商业化项目" /></label><label>项目说明<textarea v-model="description" maxlength="600" rows="3" /></label><p v-if="error" role="alert">{{ error }}</p><footer><button type="button" :disabled="busy" @click="dialog?.close()">取消</button><button class="primary" :disabled="busy || !name.trim()">创建</button></footer></form></dialog>
  </main>
</template>

<style scoped>
.libraries{padding:32px 40px;color:var(--td-text-color-primary,#25382d);background:var(--td-bg-color-container,#fff);height:100%;min-height:0;overflow-y:auto;box-sizing:border-box}header,.toolbar,.batch{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap}header{margin-bottom:28px}.breadcrumb{font-size:14px;color:#748078;margin-bottom:18px}.breadcrumb button{border:0;padding:0;color:#078265}h1{font-size:26px;margin:0 0 10px}h2{font-size:18px}p{font-size:13px;line-height:1.8;color:#78847c}button,.upload,select,input,textarea{font:inherit;border:1px solid #dce4de;border-radius:7px;padding:9px 12px;background:var(--td-bg-color-container,#fff);color:inherit;box-sizing:border-box}button,.upload{cursor:pointer;font-size:13px}button:disabled{opacity:.5;cursor:default}.primary{background:#00bd65;color:#fff;border-color:#00bd65}.cards{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:20px}.library-card{padding:26px;text-align:left;min-height:190px;overflow-wrap:anywhere}.library-card:hover{border-color:#00bd65;box-shadow:0 4px 16px #174b2410}.library-card small,.muted{font-size:12px;color:#859087}.folder{font-size:30px;color:#00bd65}.toolbar{justify-content:flex-start;border-bottom:1px solid #e5eae6;padding-bottom:22px;font-size:13px}.toolbar>input{flex:1;min-width:180px}.upload input{display:none}.batch{justify-content:flex-start;background:#f5faf7;padding:14px;margin:18px 0;font-size:13px}.batch select{max-width:300px}.table-wrap{overflow:auto}table{border-collapse:collapse;width:100%;font-size:13px;text-align:left}td,th{padding:16px 10px;border-bottom:1px solid #e8ece9;max-width:300px;overflow-wrap:anywhere}th{color:#839086;font-weight:500}.link{border:0;padding:0;background:none;color:#078265;text-align:left}.status{white-space:nowrap;font-size:12px}.succeeded{color:#078265}.failed{color:#b34836}.running,.queued{color:#a67724}.empty{text-align:center;padding:80px 20px;color:#859087}.empty>span{font-size:58px;color:#00bd65}.banner{padding:14px;border-radius:6px;background:#eef8f1;font-size:13px;margin:14px 0;white-space:pre-wrap;overflow-wrap:anywhere}.error{background:#fff2ef;color:#a33c2c}dialog{width:min(520px,90vw);border:1px solid #dce4de;border-radius:12px;padding:24px;color:inherit}dialog::backdrop{background:#17362566}dialog label{display:flex;flex-direction:column;gap:8px;margin:20px 0;font-size:13px}footer{display:flex;justify-content:flex-end;gap:12px}@media(max-width:800px){.libraries{padding:24px 18px}.toolbar input{width:100%;flex-basis:100%}.batch .muted{width:100%}}
</style>
