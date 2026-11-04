<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { listModels, type ModelConfig } from '@/api/model'
import { productionAPI, type ProductionDetail, type ProductionDocument, type ProductionGoodCase, type ProductionLibrary, type ProductionTag, type ProductionUnit } from '@/api/production'
import { useAuthStore } from '@/stores/auth'
import { downloadText, mergeUnits, splitUnit, unitText } from './units'
import FolderImport from './FolderImport.vue'
import { markdownResult } from './export'
import { setProductionFlash, takeProductionFlash } from './navigation'
import { productionFailureMessage, productionRetryHint } from './status'

const props = defineProps<{ libraryId: string; documentId: string }>()
const route = useRoute(), router = useRouter(), auth = useAuthStore()
const libraries = ref<ProductionLibrary[]>([])
const tab = ref(['sources', 'dictionary', 'candidates', 'tasks'].includes(String(route.query.tab)) ? String(route.query.tab) : 'sources'), query = ref(''), documents = ref<ProductionDocument[]>([])
const tags = ref<ProductionTag[]>([]), models = ref<ModelConfig[]>([]), modelId = ref('')
const detail = ref<ProductionDetail>(), selectedId = ref(''), runId = ref(''), selectedUnit = ref(0)
const units = ref<ProductionUnit[]>([]), dirty = ref(false), saving = ref(false), loading = ref(true)
const error = ref(''), notice = ref(''), splitAfter = ref(0), folderImporting = ref(false)
const importDialog = ref<HTMLDialogElement>(), reviewDialog = ref<HTMLDialogElement>()
const reviewing = ref<ProductionTag>()
const reviewForm = reactive({ key: '', example: '', note: '' })
const dictionaryDialog = ref<HTMLDialogElement>()
const dictionaryForm = reactive({ id: '', key: '', name: '', definition: '', goodCases: [] as ProductionGoodCase[] })
const emptyGoodCase = (): ProductionGoodCase => ({ text: '', source_title: '', source_section: '', source_url: '', why: '' })
const emptyForm = () => ({ title: '', body: '', source_url: '', source_id: '', source_version: '', source_path: '', document_type: '会议纪要', domain: '', scenario: '', document_time: '' })
const form = reactive(emptyForm())
const tabs = [{ key: 'sources', title: '资料与生产' }, { key: 'dictionary', title: '正式标签' }, { key: 'candidates', title: '标签候选' }, { key: 'tasks', title: '处理记录' }]
const activeTags = computed(() => tags.value.filter(t => t.status === 'active'))
const candidates = computed(() => tags.value.filter(t => t.status === 'candidate'))
const visibleDocuments = computed(() => documents.value.filter(d => `${d.title} ${d.domain} ${d.source_path}`.toLowerCase().includes(query.value.toLowerCase())))
const currentRun = computed(() => detail.value?.runs.find(r => r.id === runId.value))
const busy = computed(() => detail.value?.runs.some(r => ['queued', 'running'].includes(r.status)) ?? false)
const canEdit = computed(() => auth.hasRole('contributor'))
const canReview = computed(() => auth.hasRole('admin'))
const current = computed(() => units.value[selectedUnit.value])
const libraryName = computed(() => libraries.value.find(l => l.id === props.libraryId)?.name || '')
const documentTitle = computed(() => detail.value?.document.title || '资料')
const stateLabel: Record<string, string> = { queued: '等待处理', running: '生产中', succeeded: '生产完成', failed: '处理失败' }
const date = (value: string) => new Date(value).toLocaleString('zh-CN', { hour12: false })
const modelOptions = computed(() => models.value.map(m => ({ label: m.display_name || m.name, value: m.id })))
const runOptions = computed(() => (detail.value?.runs || []).map(r => ({ label: `${date(r.created_at)} · ${stateLabel[r.status]}`, value: r.id })))
const runTheme = (value: string): 'default' | 'primary' | 'warning' | 'success' | 'danger' => value === 'succeeded' ? 'success' : value === 'failed' ? 'danger' : value === 'running' ? 'primary' : value === 'queued' ? 'warning' : 'default'
let timer: ReturnType<typeof setTimeout> | undefined, requestVersion = 0, disposed = false

async function action(task: () => Promise<void>) {
  saving.value = true; error.value = ''; notice.value = ''
  try { await task() } catch (e: unknown) {
    const failure = e as { response?: { data?: { message?: string } }; message?: string }
    error.value = failure.response?.data?.message || failure.message || '操作未完成，请重试'
  } finally { saving.value = false }
}
async function loadDetail(id: string, requestedRun = '') {
  const version = ++requestVersion
  const result = await productionAPI.detail(id, requestedRun)
  if (disposed || version !== requestVersion) return
  detail.value = result; selectedId.value = id
  runId.value = requestedRun || result.runs[0]?.id || ''
  units.value = structuredClone(result.units); dirty.value = false; selectedUnit.value = 0
  splitAfter.value = result.units[0]?.start_block || 0
  if (!modelId.value) modelId.value = result.runs[0]?.model_id || models.value[0]?.id || ''
}
function mayLeave() { if (folderImporting.value) return false; return !dirty.value || window.confirm('有尚未保存的标注调整，是否放弃这些调整？') }
function setTab(value: string) {
  tab.value = value
  const next = { ...route.query }
  if (value === 'sources') delete next.tab
  else next.tab = value
  router.replace({ name: 'productionWorkbench', params: { libraryId: props.libraryId, documentId: props.documentId }, query: next })
}
async function selectDocument(id: string, nextTab = 'sources') {
  if (id === props.documentId || !mayLeave()) return
  await router.push({ name: 'productionWorkbench', params: { libraryId: props.libraryId, documentId: id }, query: nextTab === 'sources' ? {} : { tab: nextTab } })
}
async function goLibraryDetail() {
  if (!mayLeave()) return
  await router.push({ name: 'productionLibraryDetail', params: { libraryId: props.libraryId } })
}
async function goLibraryList() {
  if (!mayLeave()) return
  await router.push({ name: 'knowledgeProduction' })
}
async function selectRun(value: string | number) {
  const next = String(value)
  if (!mayLeave()) return
  await action(() => loadDetail(selectedId.value, next))
}
async function refresh() {
  if (!mayLeave()) return
  await action(async () => {
    const [sources, dictionary] = await Promise.all([productionAPI.list(props.libraryId), productionAPI.tags()])
    documents.value = sources; tags.value = dictionary
    if (selectedId.value) await loadDetail(selectedId.value, runId.value)
  })
}
async function importDocument() {
  await action(async () => {
    const source = await productionAPI.import({ ...form, library_id: props.libraryId })
    importDialog.value?.close(); Object.assign(form, emptyForm())
    setProductionFlash('资料已保存。选择模型后即可开始生产。')
    await router.push({ name: 'productionWorkbench', params: { libraryId: props.libraryId, documentId: source.id }, query: {} })
  })
}
async function readFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  await action(async () => {
    if (!/\.(md|markdown|txt)$/i.test(file.name) || file.size > 120000) throw new Error('请选择不超过 120 KB 的 UTF-8 Markdown 或文本文件')
    const bytes = await file.arrayBuffer()
    form.body = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    if (!form.title) form.title = file.name.replace(/\.[^.]+$/, '')
  })
  ;(event.target as HTMLInputElement).value = ''
}
async function start() {
  if (!mayLeave()) return
  await action(async () => {
    const result = await productionAPI.start(selectedId.value, modelId.value)
    await loadDetail(selectedId.value, result.id)
    notice.value = '生产任务已提交，可在处理记录中查看进度。'
  })
}
function locate(index: number) {
  selectedUnit.value = index
  splitAfter.value = units.value[index]?.start_block || 0
  nextTick(() => document.getElementById(`production-block-${units.value[index]?.start_block}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' }))
}
function replaceUnits(next: ProductionUnit[]) {
  units.value = next; dirty.value = true; selectedUnit.value = Math.min(selectedUnit.value, next.length - 1)
  splitAfter.value = next[selectedUnit.value]?.start_block || 0
  notice.value = '单元范围已调整，请核对各单元沿用的标签，再保存标注。'
}
function toggleTag(unit: ProductionUnit, key: string) {
  unit.tags = unit.tags.includes(key) ? unit.tags.filter(t => t !== key) : [...unit.tags, key]
  dirty.value = true
}
async function save() {
  await action(async () => {
    if (!currentRun.value) return
    await productionAPI.edit(runId.value, currentRun.value.revision, units.value)
    await loadDetail(selectedId.value, runId.value)
    notice.value = '标注调整已保存并记录历史；原文未改变。'
  })
}
function openReview(tag: ProductionTag) {
  reviewing.value = tag; Object.assign(reviewForm, { key: '', example: '', note: '' }); reviewDialog.value?.showModal()
}
function openDictionary(tag: ProductionTag) {
  const cases = tag.good_cases?.length ? tag.good_cases : [{ ...emptyGoodCase(), text: tag.example, source_title: '管理员维护', why: '管理员维护的正向示例。' }]
  Object.assign(dictionaryForm, {
    id: tag.id, key: tag.key, name: tag.name, definition: tag.definition,
    goodCases: cases.slice(0, 3).map(item => ({ ...item })),
  })
  dictionaryDialog.value?.showModal()
}
function addGoodCase() {
  if (dictionaryForm.goodCases.length < 3) dictionaryForm.goodCases.push(emptyGoodCase())
}
function removeGoodCase(index: number) {
  if (dictionaryForm.goodCases.length > 1) dictionaryForm.goodCases.splice(index, 1)
}
async function updateDictionary() {
  await action(async () => {
    const goodCases = dictionaryForm.goodCases.filter(item => item.text.trim() || item.source_title.trim() || item.why.trim())
    await productionAPI.updateTag(dictionaryForm.id, dictionaryForm.name, dictionaryForm.definition, goodCases)
    tags.value = await productionAPI.tags(); dictionaryDialog.value?.close()
    notice.value = '标签定义已更新，后续任务使用新定义；已有成果保留原字典快照。'
  })
}
async function review(decision: string) {
  await action(async () => {
    if (!reviewing.value) return
    await productionAPI.review(reviewing.value.id, decision, reviewForm.note, reviewForm.key, reviewForm.example)
    tags.value = await productionAPI.tags(); reviewDialog.value?.close()
    notice.value = decision === 'merged' ? '候选已归并到已有正式标签。需要调整旧成果时，可在结果页修改标签，或重新生产。' : decision === 'active' ? '标签已加入正式字典，将在后续生产任务中使用。已有成果不会自动重打标。' : '候选已退回，审核说明已保留。'
  })
}
async function exportResult(format: 'json' | 'markdown') {
  await action(async () => {
    if (dirty.value) throw new Error('请先保存或放弃标注调整，再导出成果')
    if (!detail.value) return
    if (currentRun.value?.status !== 'succeeded') {
      const d = detail.value.document
      const state = currentRun.value?.status || 'unprocessed'
      if (format === 'json') downloadText(`${d.title}.source.json`, JSON.stringify({ document: d, blocks: detail.value.blocks, status: state, error: currentRun.value?.error, publication_status: 'not_published' }, null, 2), 'application/json;charset=utf-8')
      else downloadText(`${d.title}.original.md`, `# ${d.title}\n\n> 尚无已完成成果，当前状态：${stateLabel[state] || '未处理'}。\n\n${d.body}`, 'text/markdown;charset=utf-8')
      notice.value = '已导出完整原文及来源信息，当前任务尚未完成。'; return
    }
    const result = await productionAPI.export(selectedId.value, runId.value)
    const name = detail.value?.document.title || '生产成果'
    if (format === 'json') downloadText(`${name}.production.json`, JSON.stringify(result, null, 2), 'application/json;charset=utf-8')
    else {
      downloadText(`${name}.production.md`, markdownResult(result), 'text/markdown;charset=utf-8')
    }
    notice.value = '成果已导出。生产完成不代表知识已经发布。'
  })
}
async function poll() {
  if (disposed) return
  if (busy.value && !saving.value && !dirty.value && selectedId.value) {
    try {
      const id = selectedId.value, selectedRun = runId.value, version = requestVersion
      const result = await productionAPI.detail(id, selectedRun)
      if (!disposed && version === requestVersion && id === selectedId.value && !dirty.value && !saving.value) {
        detail.value = result; units.value = structuredClone(result.units)
        if (!result.runs.some(r => ['queued', 'running'].includes(r.status))) tags.value = await productionAPI.tags()
      }
    } catch { /* Explicit refresh surfaces errors without repeated polling toasts. */ }
  }
  if (!disposed) timer = setTimeout(poll, 3000)
}
function beforeUnload(event: BeforeUnloadEvent) { if (dirty.value || folderImporting.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(() => mayLeave())
watch(() => auth.effectiveTenantId, () => {
  requestVersion++; selectedId.value = ''; runId.value = ''; detail.value = undefined
  units.value = []; documents.value = []; tags.value = []; models.value = []; libraries.value = []; dirty.value = false; modelId.value = ''
  importDialog.value?.close(); reviewDialog.value?.close(); dictionaryDialog.value?.close()
  Object.assign(form, emptyForm()); error.value = ''; notice.value = ''
  action(async () => {
    const [sources, dictionary, availableModels, availableLibraries] = await Promise.all([productionAPI.list(props.libraryId), productionAPI.tags(), listModels('KnowledgeQA'), productionAPI.libraries().catch(() => [] as ProductionLibrary[])])
    documents.value = sources; tags.value = dictionary; models.value = availableModels; libraries.value = availableLibraries; modelId.value = availableModels[0]?.id || ''
  })
})
onMounted(async () => {
  const flash = takeProductionFlash()
  await action(async () => {
    const result = await Promise.allSettled([productionAPI.list(props.libraryId), productionAPI.tags(), listModels('KnowledgeQA'), productionAPI.libraries()])
    if (result[0].status === 'fulfilled') documents.value = result[0].value
    if (result[1].status === 'fulfilled') tags.value = result[1].value
    if (result[2].status === 'fulfilled') { models.value = result[2].value; modelId.value = models.value[0]?.id || '' }
    if (result[3].status === 'fulfilled') libraries.value = result[3].value
    const failed = result.slice(0, 3).find(r => r.status === 'rejected')
    if (failed?.status === 'rejected') throw failed.reason
    const id = documents.value.find(d => d.id === props.documentId)?.id || props.documentId || documents.value[0]?.id
    if (id) await loadDetail(id)
  })
  if (!error.value && flash) notice.value = flash
  loading.value = false; poll(); window.addEventListener('beforeunload', beforeUnload)
})
onBeforeUnmount(() => { disposed = true; requestVersion++; clearTimeout(timer); window.removeEventListener('beforeunload', beforeUnload) })
</script>

<template>
  <main class="production-workbench">
    <header class="page-header">
      <div class="page-title"><div class="breadcrumb"><button type="button" class="breadcrumb-link" :disabled="saving || folderImporting" @click="goLibraryList">资料库</button><t-icon v-if="libraryName" name="chevron-right" class="breadcrumb-sep" /><button v-if="libraryName" type="button" class="breadcrumb-link" :disabled="saving || folderImporting" @click="goLibraryDetail">{{ libraryName }}</button><t-icon name="chevron-right" class="breadcrumb-sep" /><span class="breadcrumb-current">{{ documentTitle }}</span></div><h1>{{ libraryName || '资料库' }}</h1><p>保留资料原貌，让每一段知识都有上下文、有属性、有来源。</p></div>
      <div class="header-actions"><t-button variant="outline" :disabled="saving || folderImporting" @click="goLibraryDetail">← 资料列表</t-button><FolderImport :library-id="props.libraryId" :disabled="saving" v-if="canEdit" @busy="folderImporting = $event" @imported="() => nextTick(refresh)" /><t-button variant="outline" :disabled="saving" @click="refresh">刷新</t-button><t-button v-if="canEdit" theme="primary" @click="importDialog?.showModal()">＋ 导入资料</t-button></div>
    </header>
    <div class="pipeline" aria-label="生产流程"><span>01 <b>清洗资料</b></span><i>→</i><span>02 <b>内容单元</b></span><i>→</i><span>03 <b>语义打标</b></span><i>→</i><span>04 <b>通用成果</b></span></div>
    <div v-if="error" class="banner danger" role="alert">{{ error }}<button aria-label="关闭错误提示" @click="error = ''">×</button></div>
    <div v-if="notice" class="banner success" role="status">{{ notice }}<button aria-label="关闭提示" @click="notice = ''">×</button></div>
    <nav class="tabs" aria-label="工作台模块"><button v-for="item in tabs" :key="item.key" :class="{ active: tab === item.key }" @click="setTab(item.key)">{{ item.title }}<span v-if="item.key === 'candidates' && candidates.length" class="count">{{ candidates.length }}</span></button><span class="scope-note">个人资料 · 空间标签字典</span></nav>
    <div v-if="loading" class="empty" role="status">正在加载工作台…</div>
    <div v-else-if="tab === 'sources'" class="source-layout">
      <aside class="source-list"><label class="search-label"><span class="sr-only">搜索资料</span><input v-model="query" placeholder="搜索标题、业务或目录" /></label><div class="list-caption">来源资料 <span>{{ documents.length }} 份</span></div>
        <button v-for="d in visibleDocuments" :key="d.id" class="source-item" :class="{ selected: selectedId === d.id }" @click="selectDocument(d.id)"><span class="document-icon"><t-icon name="file" size="14px" /></span><span><strong>{{ d.title }}</strong><small>{{ d.domain }} · {{ d.document_type }}</small><small class="path">{{ d.source_path }}</small></span></button>
        <div v-if="!visibleDocuments.length" class="aside-empty">{{ documents.length ? '没有匹配的资料' : '导入一份清洗后的资料，开始生产。' }}</div>
      </aside>
      <section v-if="detail" class="production-detail">
        <div class="document-header"><div><h2>{{ detail.document.title }}</h2><p>{{ detail.document.source_path }} <span>／ {{ detail.document.domain }}<template v-if="detail.document.scenario"> · {{ detail.document.scenario }}</template></span></p></div><a v-if="detail.document.source_url" :href="detail.document.source_url" target="_blank" rel="noopener noreferrer" class="text-link">查看来源 ↗</a></div>
        <div class="metadata"><span>资料时间：{{ detail.document.document_time || '未填写' }}</span><span>来源版本：{{ detail.document.source_version || '未提供' }}</span><span>原文快照已保留</span></div>
        <div class="run-toolbar"><t-select v-model="modelId" class="run-model" :options="modelOptions" :disabled="busy || !canEdit" placeholder="选择对话模型" /><t-button v-if="canEdit" theme="primary" :disabled="saving || busy || !modelId" @click="start">{{ busy ? '正在处理…' : detail.runs.length ? '重新生产' : '开始生产' }}</t-button><div class="toolbar-spacer" /><t-button variant="outline" :disabled="saving || dirty" @click="exportResult('json')">导出 JSON</t-button><t-button variant="outline" :disabled="saving || dirty" @click="exportResult('markdown')">导出 Markdown</t-button></div>
        <p v-if="!models.length" class="inline-warning">暂无可用对话模型，请先在设置中配置模型，再刷新工作台。</p>
        <div v-if="detail.runs.length" class="run-status"><span>生产记录</span><t-select :value="runId" class="run-select" :options="runOptions" @change="selectRun" /><t-tag v-if="currentRun" variant="light" :theme="runTheme(currentRun.status)">{{ stateLabel[currentRun.status] }}<template v-if="currentRun.status === 'running'"> {{ currentRun.progress }}%</template></t-tag><span v-if="dirty" class="unsaved">有未保存调整</span><t-button v-if="dirty" variant="outline" size="small" :disabled="saving" @click="save">保存标注</t-button></div>
        <div v-if="currentRun?.status === 'failed'" class="banner danger">{{ productionFailureMessage(currentRun.error) }}<span>{{ productionRetryHint }}</span></div>
        <div v-if="busy" class="progress-track"><div :style="{ width: `${detail.runs.find(r => ['running', 'queued'].includes(r.status))?.progress || 2}%` }" /></div>
        <div class="comparison-header"><h3>原文快照 <small>{{ detail.blocks.length }} 个结构块</small></h3><h3>内容单元与语义标注 <small>{{ units.length }} 个单元</small></h3></div>
        <div class="comparison">
          <div class="original-pane" aria-label="原文快照"><div v-for="block in detail.blocks" :id="`production-block-${block.id}`" :key="block.id" class="source-block" :class="{ highlighted: current && block.id >= current.start_block && block.id <= current.end_block }"><span class="block-number">{{ String(block.id).padStart(2, '0') }}</span><pre>{{ block.text }}</pre></div></div>
          <div class="units-pane" aria-label="语义标注"><div v-if="!units.length" class="empty compact"><div class="empty-symbol"><t-icon name="file" size="36px" /></div><h3>{{ busy ? '正在理解资料内容' : '从原文到可追溯的语义结构' }}</h3><p>{{ busy ? '识别内容单元并匹配正式标签，完成后将在这里展示。' : '选择对话模型并开始生产。正文不会被改写，结果无需逐条人工审批。' }}</p></div>
            <article v-for="(unit, index) in units" :key="unit.id" class="unit-card" :class="{ chosen: selectedUnit === index }"><button class="unit-heading" @click="locate(index)"><strong>单元 {{ String(index + 1).padStart(2, '0') }}</strong><span>原文块 {{ unit.start_block }}–{{ unit.end_block }} ↗</span></button><p class="unit-chapter">{{ detail.blocks[unit.start_block - 1]?.chapter || '正文' }}</p><pre class="unit-excerpt">{{ unitText(unit, detail.blocks) }}</pre><div class="tag-options"><t-checkbox v-for="tag in detail.dictionary" :key="tag.key" class="semantic-tag" :class="{ checked: unit.tags.includes(tag.key) }" :title="tag.definition" :checked="unit.tags.includes(tag.key)" :disabled="!canEdit || saving" @change="toggleTag(unit, tag.key)">{{ tag.key }} <small>{{ tag.name }}</small></t-checkbox></div><p v-if="!unit.tags.length" class="unmatched">未匹配正式标签，内容已保留</p><p v-for="candidate in unit.candidates" :key="candidate.name" class="candidate-note">候选：{{ candidate.name }} · {{ candidate.reason }}</p><div v-if="canEdit" class="unit-actions"><button v-if="index < units.length - 1" :disabled="saving" @click="replaceUnits(mergeUnits(units, index))">与下一单元合并</button><template v-if="unit.end_block > unit.start_block"><button :disabled="saving" @click="locate(index)">选择拆分位置</button><template v-if="selectedUnit === index"><select v-model="splitAfter" aria-label="拆分位置"><option v-for="block in detail.blocks.slice(unit.start_block - 1, unit.end_block - 1)" :key="block.id" :value="block.id">块 {{ block.id }} 之后</option></select><button :disabled="saving" @click="replaceUnits(splitUnit(units, index, splitAfter))">拆分</button></template></template></div></article>
          </div>
        </div><div class="detail-footnote">单元可跨段组合，与检索分块不同。生产完成不表示知识已发布；本版不自动写入 Wiki。</div>
      </section>
      <section v-else class="empty welcome"><div class="empty-symbol"><t-icon name="file" size="40px" /></div><h2>让清洗后的资料进入生产</h2><p>导入 Markdown 或文本，补充来源与业务上下文。<br />模型将识别内容单元，并添加可追溯的语义标签。</p><t-button v-if="canEdit" theme="primary" @click="importDialog?.showModal()">导入第一份资料</t-button></section>
    </div>
    <section v-else-if="tab === 'dictionary'" class="module-panel"><div class="module-heading"><div><h2>正式语义标签</h2><p>标签描述内容性质，多选且平级。业务领域与场景另行保存。</p></div><span>{{ activeTags.length }} 个正式标签</span></div><div class="tag-grid"><article v-for="tag in activeTags" :key="tag.id" class="dictionary-card"><span class="tag-key">{{ tag.key }}</span><h3>{{ tag.name }}</h3><button v-if="canReview" class="text-link" @click="openDictionary(tag)">维护标签定义</button><p>{{ tag.definition }}</p><div v-for="(item, index) in tag.good_cases" :key="tag.id + '-' + index" class="positive-example"><small>正向示例 {{ index + 1 }} · {{ item.source_title }}<template v-if="item.source_section"> / {{ item.source_section }}</template><a v-if="item.source_url" :href="item.source_url" target="_blank" rel="noopener noreferrer" class="source-link">来源 ↗</a></small><p>{{ item.text }}</p><p class="goodcase-why">判定理由：{{ item.why }}</p></div><div v-if="!tag.good_cases?.length" class="positive-example"><small>正向示例</small><p>{{ tag.example }}</p></div></article></div><p class="detail-footnote">初始三项定义与正向示例来自飞书知识库“01-业务运营 / 3）自由市场 / 业务介绍”，每条示例保留原文、来源与判定理由；待确认和规划中内容暂不纳入。每次生产固定使用当时的正式字典快照；候选批准不会改变旧成果。</p></section>
    <section v-else-if="tab === 'candidates'" class="module-panel"><div class="module-heading"><div><h2>标签扩展候选</h2><p>只决定标签能否进入正式字典，与知识发布审核分开。空间管理员可处理。</p></div><span>{{ candidates.length }} 项待处理</span></div><div v-if="!candidates.length" class="empty compact"><h3>暂无标签扩展候选</h3><p>模型遇到正式字典无法覆盖的属性时，会在这里提出建议。</p></div><article v-for="tag in tags.filter(t => t.status !== 'active')" :key="tag.id" class="candidate-row"><div><h3>{{ tag.name }} <span v-if="tag.status === 'merged'" class="status succeeded">已归并</span><span v-if="tag.status === 'rejected'" class="status failed">已退回</span></h3><p>{{ tag.definition }}</p><p class="muted">提出原因：{{ tag.reason }}</p><details v-if="tag.evidence" class="candidate-evidence"><summary>查看原文依据 · {{ tag.source_title }}</summary><pre>{{ tag.evidence }}</pre></details><small>依据单元：{{ tag.unit_id }} · {{ date(tag.created_at) }}</small><p v-if="tag.review_note">审核说明：{{ tag.review_note }}</p></div><button v-if="canReview && tag.status === 'candidate'" class="button" @click="openReview(tag)">处理候选</button></article></section>
    <section v-else class="module-panel"><div class="module-heading"><div><h2>生产处理记录</h2><p>选择资料查看处理批次、模型、字典快照及标注修订。失败可重新生产，不覆盖旧成果。</p></div></div><label class="record-select">来源资料 <select :value="selectedId" @change="selectDocument(($event.target as HTMLSelectElement).value, 'tasks')"><option value="" disabled>请选择资料</option><option v-for="d in documents" :key="d.id" :value="d.id">{{ d.title }}</option></select></label><div class="table-wrap"><table><thead><tr><th>创建时间</th><th>状态</th><th>模型</th><th>字典快照</th><th>标注修订</th><th>操作</th></tr></thead><tbody><tr v-for="r in detail?.runs || []" :key="r.id"><td>{{ date(r.created_at) }}</td><td><span class="status" :class="r.status">{{ stateLabel[r.status] }}</span><p v-if="r.error" class="run-error">{{ productionFailureMessage(r.error) }}</p></td><td>{{ models.find(m => m.id === r.model_id)?.display_name || models.find(m => m.id === r.model_id)?.name || r.model_id }}</td><td><code :title="r.dictionary_hash">{{ r.dictionary_hash.slice(0, 10) }}</code></td><td>{{ r.revision }}</td><td><button class="text-link" @click="action(async () => { if (!mayLeave()) return; await loadDetail(selectedId, r.id); setTab('sources') })">查看结果</button></td></tr></tbody></table></div><div v-if="!detail?.runs.length" class="empty compact">暂无生产记录</div><div v-if="detail?.edits.length" class="edit-history"><h3>当前成果的标注调整历史</h3><details v-for="edit in detail.edits" :key="edit.id" class="candidate-evidence"><summary>修订 {{ edit.revision }} · {{ date(edit.created_at) }} · 操作人 {{ edit.actor }}</summary><pre>{{ edit.units_json }}</pre></details></div></section>

    <dialog ref="importDialog" class="workbench-dialog"><form @submit.prevent="importDocument"><div class="dialog-heading"><div><h2>导入清洗资料</h2><p>保存原文及来源快照，不在这里重复清洗。</p></div><button type="button" aria-label="关闭导入" @click="importDialog?.close()">×</button></div><div class="dialog-body"><label class="upload-zone">选择 Markdown／文本文件 <input type="file" accept=".md,.markdown,.txt" @change="readFile" /><small>UTF-8 · 最大 120 KB，也可以直接粘贴正文</small></label><label>资料标题 *<input v-model="form.title" required maxlength="100" placeholder="例如：商业化业务讨论纪要" /></label><div class="form-grid"><label>资料类型 *<select v-model="form.document_type"><option v-for="type in ['会议纪要', '业务沟通记录', '复盘', '双周报', 'BRD', 'PRD', '其他']" :key="type">{{ type }}</option></select></label><label>业务领域 *<input v-model="form.domain" required placeholder="按已有业务目录填写" /></label><label>来源目录 *<input v-model="form.source_path" required placeholder="04-会议纪要 / 商业化" /></label><label>业务场景<input v-model="form.scenario" placeholder="沿用已有场景，可选" /></label><label>资料时间或范围<input v-model="form.document_time" placeholder="例如：2026-11-02，或双周报时间范围" /></label><label>来源链接<input v-model="form.source_url" type="url" placeholder="https://…" /></label><label>来源文档标识<input v-model="form.source_id" placeholder="可选，保留来源身份" /></label><label>来源版本<input v-model="form.source_version" placeholder="可选" /></label></div><label>原文正文 *<textarea v-model="form.body" required rows="10" placeholder="粘贴清洗后的结构化原文，保留章节、表格、条件及附录。" /></label><div v-if="error" class="banner danger" role="alert">{{ error }}</div></div><div class="dialog-footer"><button type="button" class="button" @click="importDialog?.close()">取消</button><button class="button primary" type="submit" :disabled="saving">{{ saving ? '正在保存…' : '保存资料' }}</button></div></form></dialog>
    <dialog ref="dictionaryDialog" class="workbench-dialog review-dialog"><form @submit.prevent="updateDictionary"><div class="dialog-heading"><h2>维护正式标签 · {{ dictionaryForm.key }}</h2><button type="button" aria-label="关闭标签维护" @click="dictionaryDialog?.close()">×</button></div><div class="dialog-body"><p class="muted">稳定标识保持不变。新定义仅用于后续生产任务。</p><label>标签名称 *<input v-model="dictionaryForm.name" required maxlength="40" /></label><label>标签定义 *<textarea v-model="dictionaryForm.definition" required rows="4" maxlength="650" /></label><div class="goodcase-editors"><fieldset v-for="(item, index) in dictionaryForm.goodCases" :key="index" class="goodcase-editor"><legend>正向示例 {{ index + 1 }}</legend><label>原文片段 *<textarea v-model="item.text" required rows="3" maxlength="650" /></label><div class="form-grid"><label>来源文档 *<input v-model="item.source_title" required maxlength="120" /></label><label>章节<input v-model="item.source_section" maxlength="120" /></label></div><label>来源链接<input v-model="item.source_url" type="url" maxlength="500" placeholder="https://…" /></label><label>判定理由 *<textarea v-model="item.why" required rows="2" maxlength="300" /></label><button v-if="dictionaryForm.goodCases.length > 1" type="button" class="text-link" @click="removeGoodCase(index)">删除这条示例</button></fieldset></div><button v-if="dictionaryForm.goodCases.length < 3" type="button" class="button small" @click="addGoodCase">＋ 添加 GoodCase（最多 3 条）</button><div v-if="error" class="banner danger" role="alert">{{ error }}</div></div><div class="dialog-footer"><button type="button" class="button" @click="dictionaryDialog?.close()">取消</button><button type="submit" class="button primary" :disabled="saving">保存定义</button></div></form></dialog>
    <dialog ref="reviewDialog" class="workbench-dialog review-dialog"><form @submit.prevent="review('active')"><div class="dialog-heading"><h2>处理标签候选：{{ reviewing?.name }}</h2><button type="button" aria-label="关闭候选处理" @click="reviewDialog?.close()">×</button></div><div class="dialog-body"><p>{{ reviewing?.definition }}</p><p class="muted">{{ reviewing?.reason }}</p><details v-if="reviewing?.evidence" class="candidate-evidence"><summary>原文依据 · {{ reviewing.source_title }}</summary><pre>{{ reviewing.evidence }}</pre></details><label>正式标签标识<input v-model="reviewForm.key" placeholder="例如：Process，批准时必填" pattern="[A-Za-z0-9_-]+" maxlength="64" /></label><label>或选择已有标签归并<select v-model="reviewForm.key"><option value="">请选择已有正式标签</option><option v-for="tag in activeTags" :key="tag.key" :value="tag.key">{{ tag.key }} · {{ tag.name }}</option></select></label><label>正向示例<textarea v-model="reviewForm.example" rows="3" placeholder="批准时需补充一个正向示例" /></label><label>审核说明 *<textarea v-model="reviewForm.note" required rows="3" placeholder="批准或退回均须填写原因" /></label><div v-if="error" class="banner danger" role="alert">{{ error }}</div></div><div class="dialog-footer"><button type="button" class="button" :disabled="saving" @click="review('rejected')">退回并记录原因</button><button type="button" class="button" :disabled="saving || !activeTags.some(t => t.key === reviewForm.key)" @click="review('merged')">归并已有标签</button><button type="submit" class="button primary" :disabled="saving">批准加入字典</button></div></form></dialog>
  </main>
</template>

<style scoped>
.production-workbench{--accent:var(--td-brand-color);--ink:var(--td-text-color-primary);--muted:var(--td-text-color-secondary);--line:var(--td-component-stroke);--paper:var(--td-bg-color-container);color:var(--ink);height:100%;overflow:auto;background:transparent;padding:20px 28px 24px;font-size:var(--app-text-base)}
*{box-sizing:border-box}h1,h2,h3,p{margin:0}button,input,select,textarea{font:inherit}button{cursor:pointer}button:disabled{cursor:not-allowed;opacity:.5}button:focus-visible,input:focus-visible,select:focus-visible,textarea:focus-visible,a:focus-visible{outline:2px solid var(--accent);outline-offset:3px}input,select,textarea{border:1px solid #d6e0d9;border-radius:7px;background:white;color:var(--ink);padding:9px 11px;max-width:100%}textarea{resize:vertical;line-height:1.65}select{min-width:140px}a{color:var(--accent)}.page-header{display:flex;justify-content:space-between;align-items:center;gap:20px;margin-bottom:24px}.eyebrow{font-size:10px;color:var(--accent);letter-spacing:2px;font-weight:700;margin-bottom:9px}h1{font-size:27px;letter-spacing:-.5px;font-weight:650}h1 span{font-size:11px;vertical-align:middle;border:1px solid #cde1d4;color:var(--accent);border-radius:4px;padding:3px 7px;margin-left:9px;font-weight:500}.page-header p{margin-top:9px;color:var(--muted);font-size:13px}.header-actions,.run-toolbar,.run-status{display:flex;align-items:center;gap:10px}.button{border:1px solid #d6e0d9;border-radius:7px;padding:9px 15px;white-space:nowrap;background:white;color:#344c40;font-weight:500}.button.primary{background:var(--accent);border-color:var(--accent);color:white}.button.small{padding:5px 10px}.button:hover:not(:disabled){filter:brightness(.97)}.pipeline{display:flex;align-items:center;gap:20px;border-top:1px solid var(--line);border-bottom:1px solid var(--line);padding:17px 0;color:var(--accent);font-size:11px}.pipeline b{font-weight:500;color:#40554b;font-size:13px;margin-left:6px}.pipeline i{color:#a9bcb0;font-style:normal}.pipeline small{color:var(--muted);margin-left:auto;font-size:11px}.tabs{display:flex;gap:24px;align-items:center;margin:19px 0 0;border-bottom:1px solid var(--line)}.tabs>button{border:0;background:none;padding:14px 0;color:var(--muted);border-bottom:2px solid transparent;white-space:nowrap}.tabs>button.active{color:var(--accent);border-color:var(--accent);font-weight:600}.count{margin-left:6px;padding:1px 6px;background:#e6eee8;border-radius:10px;font-size:11px}.scope-note{margin-left:auto;font-size:11px;color:var(--muted)}.source-layout{display:grid;grid-template-columns:245px minmax(0,1fr);min-height:650px;background:white;border:1px solid var(--line);border-top:0;border-radius:0 0 10px 10px;overflow:hidden}.source-list{padding:18px 0;border-right:1px solid var(--line);background:#fbfcfa}.search-label{display:block;padding:0 14px}.search-label input{width:100%;font-size:12px}.list-caption{display:flex;justify-content:space-between;padding:18px 16px 10px;font-size:11px;color:var(--muted)}.list-caption span{font-size:10px}.source-item{display:flex;width:100%;padding:16px 14px;gap:10px;text-align:left;border:0;border-left:3px solid transparent;background:none;color:var(--ink)}.source-item.selected{border-left-color:var(--accent);background:#edf4ef}.source-item:hover{background:#f0f5f1}.source-item>span:last-child{min-width:0}.document-icon{border:1px solid #d7e5dc;background:white;color:var(--accent);font-size:11px;padding:5px;border-radius:4px;align-self:flex-start}.source-item strong{display:block;font-size:13px;font-weight:550;line-height:1.6;overflow-wrap:anywhere}.source-item small{display:block;color:var(--muted);font-size:11px;margin-top:6px}.source-item .path{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.production-detail{min-width:0;padding:24px}.document-header{display:flex;justify-content:space-between;align-items:flex-start;gap:16px}.document-header h2{font-size:20px;line-height:1.5}.document-header p{font-size:11px;color:var(--muted);margin-top:6px;overflow-wrap:anywhere}.document-header p span{color:#9aa69f}.text-link{color:var(--accent);background:none;border:0;padding:0;text-decoration:none;font-size:12px;white-space:nowrap}.metadata{display:flex;gap:17px;flex-wrap:wrap;font-size:10px;color:var(--muted);margin:15px 0 22px}.run-toolbar{flex-wrap:wrap}.run-toolbar select{max-width:230px}.toolbar-spacer{flex:1}.run-status{font-size:11px;margin:18px 0 12px;flex-wrap:wrap}.run-status label{display:flex;gap:8px;align-items:center}.run-status select{font-size:11px;padding:6px 8px;min-width:0;max-width:280px}.status{display:inline-block;font-size:11px;border-radius:5px;padding:4px 7px;white-space:nowrap;background:#edf0ed;color:#748077}.status.succeeded{background:#e6f3eb;color:#137951}.status.failed{background:#fcf0ed;color:#b25c48}.status.running{background:#eaf0fc;color:#486eb1}.status.queued{background:#fcf4e3;color:#97753b}.unsaved{color:#9a6b28;font-size:11px}.progress-track{height:3px;background:#edf2ed;margin-top:12px;overflow:hidden}.progress-track>div{height:100%;background:var(--accent);transition:width .4s}.comparison-header{display:grid;grid-template-columns:1fr 1fr;margin-top:21px;border:1px solid var(--line);border-radius:7px 7px 0 0;background:#f8faf7}.comparison-header h3{padding:13px 14px;font-size:12px;font-weight:550}.comparison-header h3+ h3{border-left:1px solid var(--line)}.comparison-header small{font-size:10px;font-weight:400;color:var(--muted);margin-left:7px}.comparison{display:grid;grid-template-columns:1fr 1fr;border:1px solid var(--line);border-top:0;min-height:390px;border-radius:0 0 7px 7px}.original-pane,.units-pane{min-width:0;max-height:650px;overflow:auto;padding:14px}.original-pane{border-right:1px solid var(--line);background:#fcfdfb}.source-block{display:flex;gap:10px;padding:7px 5px;border-left:2px solid transparent;scroll-margin-top:15px}.source-block.highlighted{background:#ecf5ee;border-left-color:#7aaa8a}.block-number{font-size:9px;color:#9ba99f;line-height:23px;user-select:none;min-width:16px}pre{font:12px/1.9 'Microsoft YaHei',sans-serif;white-space:pre-wrap;overflow-wrap:anywhere;margin:0;color:#42564a;min-width:0}.unit-card{border:1px solid var(--line);border-radius:7px;padding:14px;margin-bottom:12px;background:white}.unit-card.chosen{border-color:#a0c4ac;box-shadow:0 0 0 1px #eaf3ed}.unit-heading{display:flex;justify-content:space-between;gap:8px;width:100%;border:0;padding:0;background:none;color:var(--ink);text-align:left}.unit-heading strong{font-size:12px;font-weight:600}.unit-heading span{color:var(--accent);font-size:10px}.unit-chapter{color:var(--muted);font-size:10px;margin-top:8px}.unit-excerpt{font-size:11px;line-height:1.8;margin:11px 0;max-height:150px;overflow:auto}.tag-options{display:flex;gap:5px;flex-wrap:wrap}.semantic-tag{display:inline-flex;align-items:center;gap:4px;border:1px solid #e1e7e2;border-radius:4px;padding:4px 6px;font-size:10px;color:#8c9990;cursor:pointer}.semantic-tag.checked{background:#edf5ef;border-color:#b9d4c1;color:var(--accent)}.semantic-tag input{width:11px;height:11px;accent-color:var(--accent);margin:0}.semantic-tag small{font-size:9px}.unit-actions{display:flex;align-items:center;flex-wrap:wrap;gap:10px;border-top:1px solid #eef1ee;margin-top:13px;padding-top:10px}.unit-actions button{font-size:10px;border:0;padding:0;background:none;color:var(--muted)}.unit-actions select{font-size:10px;padding:3px 5px;min-width:0}.candidate-note,.unmatched{font-size:10px;line-height:1.7;color:#947448;margin-top:10px}.detail-footnote{font-size:11px;color:var(--muted);line-height:1.8;margin-top:16px}.empty{text-align:center;padding:80px 25px;color:var(--muted)}.empty h2{font-size:21px;color:var(--ink);margin-bottom:16px}.empty h3{font-size:14px;color:var(--ink);font-weight:500}.empty p{font-size:12px;line-height:1.9;margin:13px 0 22px}.empty-symbol{font-size:45px;color:#8bb39b;margin-bottom:18px}.empty.compact{padding:65px 20px}.welcome{align-self:center}.aside-empty{font-size:12px;line-height:1.8;padding:22px;color:var(--muted)}.banner{display:flex;gap:12px;align-items:center;justify-content:space-between;font-size:12px;line-height:1.8;border-radius:6px;padding:11px 14px;margin:14px 0;overflow-wrap:anywhere}.banner button{border:0;background:none;font-size:18px;color:inherit;flex-shrink:0}.banner.danger{background:#fff2ee;color:#a34d39}.banner.success{background:#e9f3ec;color:#287549}.inline-warning{color:#a4752d;font-size:12px;margin-top:12px}.module-panel{padding:30px 24px;background:white;min-height:600px;border:1px solid var(--line);border-top:0;border-radius:0 0 10px 10px}.module-heading{display:flex;justify-content:space-between;align-items:center;gap:20px;margin-bottom:26px}.module-heading h2{font-size:19px}.module-heading p{font-size:12px;color:var(--muted);margin-top:9px;line-height:1.8}.module-heading>span{color:var(--muted);font-size:12px;white-space:nowrap}.tag-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:18px}.dictionary-card{border:1px solid var(--line);padding:23px;border-radius:8px}.tag-key{font-size:11px;letter-spacing:.5px;color:var(--accent)}.dictionary-card h3{margin:11px 0 16px;font-size:18px}.dictionary-card>p{color:#647569;font-size:12px;line-height:1.9;min-height:92px}.positive-example{margin-top:20px;border-top:1px solid var(--line);padding-top:15px;font-size:12px;line-height:1.8;color:#718078}.positive-example small{display:block;font-size:10px;color:#94a097;margin-bottom:7px}.candidate-row{display:flex;align-items:center;justify-content:space-between;gap:25px;padding:22px 0;border-top:1px solid var(--line)}.candidate-row>div{min-width:0;overflow-wrap:anywhere}.candidate-row h3{font-size:15px;margin-bottom:10px}.candidate-row p{font-size:12px;line-height:1.8;margin:8px 0}.candidate-row small{font-size:10px;color:#98a39b}.muted{color:var(--muted)}.record-select{display:flex;align-items:center;gap:14px;margin-bottom:25px;font-size:12px}.table-wrap{overflow:auto}table{border-collapse:collapse;width:100%;text-align:left;font-size:12px}th{color:var(--muted);font-weight:500;background:#f7f9f6}th,td{padding:15px 12px;border-bottom:1px solid var(--line)}.run-error{max-width:290px;line-height:1.7;margin-top:8px;color:#ad6a57;font-size:11px}.edit-history{margin-top:30px;color:var(--muted);font-size:12px;line-height:2}.edit-history h3{font-size:13px;color:var(--ink);margin-bottom:10px}.workbench-dialog{width:min(780px,94vw);max-height:90vh;padding:0;border:1px solid #d9e2da;border-radius:12px;color:var(--ink);box-shadow:0 25px 100px #163e2d30}.workbench-dialog::backdrop{background:#172b255c}.dialog-heading{padding:24px 26px 20px;display:flex;justify-content:space-between;gap:18px;border-bottom:1px solid var(--line)}.dialog-heading h2{font-size:20px}.dialog-heading p{font-size:12px;color:var(--muted);margin-top:9px}.dialog-heading>button{align-self:flex-start;border:0;background:none;color:var(--muted);font-size:23px}.dialog-body{padding:22px 26px;max-height:65vh;overflow:auto}.dialog-body label{display:flex;flex-direction:column;gap:8px;font-size:12px;margin-bottom:17px}.dialog-body input,.dialog-body textarea,.dialog-body select{width:100%;font-size:13px}.dialog-body>p{font-size:13px;line-height:1.8;margin-bottom:14px}.upload-zone{border:1px dashed #b9cfc0;padding:18px;background:#f7faf7;border-radius:7px;color:var(--accent)}.upload-zone small{font-size:10px;color:var(--muted)}.upload-zone input{padding:0;border:0;background:none}.form-grid{display:grid;grid-template-columns:1fr 1fr;gap:0 18px}.dialog-footer{display:flex;justify-content:flex-end;gap:10px;padding:17px 26px;border-top:1px solid var(--line);background:#fafcf9}.review-dialog{width:min(580px,94vw)}.candidate-evidence{margin:12px 0;font-size:11px;color:var(--muted)}.candidate-evidence summary{cursor:pointer;color:var(--accent);margin-bottom:10px}.candidate-evidence pre{max-height:220px;overflow:auto;background:var(--paper);padding:12px;border-radius:5px}.dictionary-card>.text-link{margin-bottom:14px}.sr-only{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
.source-link{margin-left:8px;color:var(--accent);text-decoration:none;font-size:10px}.goodcase-why{margin-top:8px!important;color:var(--muted);font-size:11px}.goodcase-editors{margin:6px 0 16px}.goodcase-editor{border:1px solid var(--line);border-radius:7px;padding:14px;margin-bottom:14px;background:var(--paper)}.goodcase-editor legend{padding:0 6px;color:var(--accent);font-size:11px}.goodcase-editor label{margin-bottom:12px}.goodcase-editor .form-grid{gap:0 12px}
@media(min-width:1600px){.production-workbench{padding:35px 45px}.source-layout{grid-template-columns:285px minmax(0,1fr)}.production-detail{padding:28px 30px}.original-pane,.units-pane{max-height:740px}pre{font-size:13px}.unit-excerpt{font-size:12px}.semantic-tag{font-size:11px}}
@media(max-width:1100px){.production-workbench{padding:24px 18px}.source-layout{grid-template-columns:195px minmax(0,1fr)}.production-detail{padding:18px}.pipeline{gap:10px}.pipeline small,.scope-note{display:none}.comparison,.comparison-header{grid-template-columns:1fr}.comparison-header h3:first-child{display:none}.comparison-header h3+h3{border-left:0}.original-pane{max-height:300px;border-right:0;border-bottom:1px solid var(--line)}.units-pane{max-height:500px}.tag-grid{grid-template-columns:1fr}.dictionary-card>p{min-height:0}}
@media(max-width:1000px){.source-layout{grid-template-columns:1fr}.source-list{max-height:240px;overflow:auto;border-right:0;border-bottom:1px solid var(--line)}.page-header{align-items:flex-start;flex-direction:column}.run-status select{max-width:100%}.run-status label{min-width:0;flex-wrap:wrap}}
@media(max-width:700px){.page-header{align-items:flex-start;flex-direction:column}.source-layout{grid-template-columns:1fr}.source-list{max-height:240px;overflow:auto;border-right:0;border-bottom:1px solid var(--line)}.source-item{padding:10px 14px}.list-caption{padding-top:12px}.tabs{gap:18px;overflow:auto}.pipeline{gap:7px;flex-wrap:wrap}.pipeline b{font-size:11px}.form-grid{grid-template-columns:1fr}.production-detail{padding:15px}.document-header{flex-direction:column}.module-panel{padding:22px 16px}.module-heading{align-items:flex-start}.candidate-row{align-items:flex-start;flex-direction:column}.metadata{gap:8px}.run-toolbar{gap:7px}.toolbar-spacer{display:none}.run-toolbar .button{font-size:11px;padding:8px 10px}.dialog-heading,.dialog-body,.dialog-footer{padding:18px}.record-select{align-items:flex-start;flex-direction:column}h1{font-size:24px}}
@media(prefers-reduced-motion:reduce){.progress-track>div{transition:none}*{scroll-behavior:auto!important}}
</style>

<style scoped lang="less">
/* Align the workbench with the shared knowledge-base visual language. */
.page-header {
  align-items: flex-start;
}

.page-title {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.breadcrumb {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.breadcrumb-sep {
  color: var(--td-text-color-placeholder);
  font-size: 16px;
}

.breadcrumb-current {
  color: var(--td-text-color-primary);
  overflow-wrap: anywhere;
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

h1 {
  margin: 0;
  color: var(--td-text-color-primary);
  font-size: var(--app-text-3xl);
  font-weight: 600;
  letter-spacing: 0;
}

.page-header p {
  margin-top: 4px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 22px;
}

.header-actions {
  gap: 8px;
  flex-wrap: wrap;
}

.button {
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
}

.button.primary {
  background: var(--td-brand-color);
  border-color: var(--td-brand-color);
}

.pipeline {
  gap: 12px;
  padding: 12px 0;
  color: var(--td-brand-color);
  font-size: var(--app-text-xs);
}

.pipeline b {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-sm);
}

.pipeline i {
  color: var(--td-text-color-placeholder);
}

.pipeline small {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.tabs {
  gap: 16px;
  margin-top: 12px;
}

.tabs > button {
  min-height: 36px;
  padding: 10px 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.tabs > button.active {
  color: var(--td-brand-color);
  border-color: var(--td-brand-color);
}

.count {
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
}

.scope-note {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.source-layout {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.source-list {
  background: var(--td-bg-color-page);
}

.source-item.selected {
  background: var(--td-brand-color-light);
}

.source-item:hover {
  background: var(--td-bg-color-container-hover);
}

.document-icon {
  border-color: var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: var(--td-brand-color);
  border-radius: var(--app-radius-sm);
}

.source-item strong {
  font-weight: 600;
  font-size: var(--app-text-sm);
}

.source-item small {
  font-size: var(--app-text-xs);
}

.document-header h2 {
  font-size: var(--app-text-2xl);
  font-weight: 600;
}

.document-header p {
  font-size: var(--app-text-sm);
}

.document-header p span {
  color: var(--td-text-color-placeholder);
}

.text-link {
  font-size: var(--app-text-sm);
}

.metadata {
  gap: 12px;
  font-size: var(--app-text-xs);
}

.run-model {
  width: 230px;
}

.run-select {
  width: 280px;
}

.run-status {
  gap: 8px;
  margin: 14px 0 12px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.unsaved {
  color: var(--td-warning-color);
  font-size: var(--app-text-xs);
}

.status {
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-secondary);
}

.status.succeeded {
  background: color-mix(in srgb, var(--td-success-color) 12%, transparent);
  color: var(--td-success-color);
}

.status.failed {
  background: color-mix(in srgb, var(--td-error-color) 12%, transparent);
  color: var(--td-error-color);
}

.status.running {
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
}

.status.queued {
  background: color-mix(in srgb, var(--td-warning-color) 12%, transparent);
  color: var(--td-warning-color);
}

.progress-track {
  background: var(--td-bg-color-secondarycontainer);
}

.comparison-header {
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-md) var(--app-radius-md) 0 0;
  background: var(--td-bg-color-page);
}

.comparison-header h3 {
  font-size: var(--app-text-sm);
}

.comparison-header small {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.comparison {
  border-color: var(--td-component-stroke);
  border-radius: 0 0 var(--app-radius-md) var(--app-radius-md);
}

.original-pane {
  background: var(--td-bg-color-page);
}

.source-block.highlighted {
  background: var(--td-brand-color-light);
  border-left-color: var(--td-brand-color);
}

.block-number {
  color: var(--td-text-color-placeholder);
}

pre {
  color: var(--td-text-color-primary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-sm);
}

.unit-card {
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.unit-card.chosen {
  border-color: var(--td-brand-color);
  box-shadow: 0 0 0 1px var(--td-brand-color-light);
}

.unit-heading strong {
  font-size: var(--app-text-sm);
}

.unit-heading span,
.unit-chapter {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.unit-excerpt {
  font-size: var(--app-text-sm);
}

.tag-options {
  gap: 6px;
}

.semantic-tag {
  padding: 3px 8px;
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.semantic-tag.checked {
  border-color: var(--td-brand-color);
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
}

.semantic-tag small {
  font-size: var(--app-text-2xs);
}

.unit-actions {
  border-top-color: var(--td-component-stroke);
}

.unit-actions button {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.unit-actions button:hover {
  color: var(--td-brand-color);
}

.unit-actions select {
  font-size: var(--app-text-xs);
}

.candidate-note,
.unmatched {
  color: var(--td-warning-color);
  font-size: var(--app-text-xs);
}

.detail-footnote {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
}

.empty-symbol {
  color: var(--td-brand-color);
}

.banner.danger {
  background: color-mix(in srgb, var(--td-error-color) 10%, transparent);
  color: var(--td-error-color);
}

.banner.success {
  background: color-mix(in srgb, var(--td-success-color) 10%, transparent);
  color: var(--td-success-color);
}

.inline-warning {
  color: var(--td-warning-color);
  font-size: var(--app-text-sm);
}

.module-panel {
  background: var(--td-bg-color-container);
  border-radius: 0 0 var(--app-radius-lg) var(--app-radius-lg);
}

.module-heading h2 {
  font-size: var(--app-text-2xl);
}

.module-heading p,
.module-heading > span {
  font-size: var(--app-text-sm);
}

.tag-grid {
  gap: 16px;
}

.dictionary-card {
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.dictionary-card > p {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.positive-example {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.positive-example small {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.source-link {
  color: var(--td-brand-color);
  font-size: var(--app-text-2xs);
}

.goodcase-why {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.candidate-row h3 {
  font-size: var(--app-text-lg);
}

.candidate-row p {
  font-size: var(--app-text-sm);
}

.candidate-row small {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.record-select {
  font-size: var(--app-text-sm);
}

.table-wrap {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

table {
  font-size: var(--app-text-sm);
}

th {
  background: var(--td-bg-color-page);
}

th,
td {
  border-bottom-color: var(--td-component-stroke);
}

.run-error {
  color: var(--td-error-color);
  font-size: var(--app-text-xs);
}

.edit-history {
  font-size: var(--app-text-sm);
}

.workbench-dialog {
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-xl);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);
  box-shadow: 0 12px 48px color-mix(in srgb, var(--td-text-color-primary) 18%, transparent);
}

.workbench-dialog::backdrop {
  background: color-mix(in srgb, var(--td-text-color-primary) 32%, transparent);
}

.dialog-heading {
  border-bottom-color: var(--td-component-stroke);
}

.dialog-heading h2 {
  font-size: var(--app-text-xl);
}

.dialog-heading p {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.dialog-body label {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.dialog-footer {
  border-top-color: var(--td-component-stroke);
  background: var(--td-bg-color-page);
}

.upload-zone {
  border-color: var(--td-brand-color);
  background: var(--td-brand-color-light);
  border-radius: var(--app-radius-sm);
}

.upload-zone small {
  color: var(--td-text-color-secondary);
}

.goodcase-editor {
  border-color: var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-page);
}
</style>
