<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { productionAPI, type ProductionDocument } from '@/api/production'
import { useAuthStore } from '@/stores/auth'
import { folderMetadata } from './folder'

const props = defineProps<{ libraryId: string; disabled?: boolean }>()
const emit = defineEmits<{ imported: []; busy: [value: boolean] }>()
const auth = useAuthStore()
const dialog = ref<HTMLDialogElement>()
type Row = { path: string; document?: Partial<ProductionDocument>; type?: string; domain?: string; status: string; error: string }
const rows = ref<Row[]>([]), busy = ref(false)
let disposed = false
watch(busy, value => emit('busy', value), { flush: 'sync' })
onBeforeUnmount(() => { disposed = true })
const pending = computed(() => rows.value.filter(r => r.document && r.status === '待导入'))
const message = ref('')
const failure = (e: unknown) => {
  const err = e as { response?: { data?: { message?: string } }; message?: string }
  return err.response?.data?.message || err.message || '操作失败'
}
async function choose(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  const tenant = auth.effectiveTenantId
  input.value = ''
  rows.value = []; message.value = ''; busy.value = true
  try {
    for (const file of files.sort((a, b) => a.webkitRelativePath.localeCompare(b.webkitRelativePath))) {
      if (disposed || tenant !== auth.effectiveTenantId) return
      const row: Row = { path: file.webkitRelativePath, status: '待导入', error: '' }
      try {
        const metadata = folderMetadata(row.path)
        row.type = metadata.document_type; row.domain = metadata.domain
        if (file.size > 120000) throw new Error('超过 120 KB')
        const body = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
        if (!body.trim()) throw new Error('正文为空')
        row.document = { ...metadata, body }
      } catch (e) { row.status = '已跳过'; row.error = failure(e) }
      rows.value.push(row)
    }
    if (!files.length) message.value = '未读取到文件，请重新选择文件夹。'
  } finally { busy.value = false }
}
async function run() {
  const tenant = auth.effectiveTenantId, libraryId = props.libraryId
  busy.value = true; message.value = ''
  try {
    for (const row of pending.value) {
      if (disposed || tenant !== auth.effectiveTenantId) return
      try { await productionAPI.import({ ...row.document!, library_id: libraryId }); row.status = '已导入'; row.document = undefined }
      catch (e) { row.status = '失败'; row.error = failure(e) }
    }
    if (disposed || tenant !== auth.effectiveTenantId) return
    message.value = `已导入 ${rows.value.filter(r => r.status === '已导入').length} 份，失败 ${rows.value.filter(r => r.status === '失败').length} 份，跳过 ${rows.value.filter(r => r.status === '已跳过').length} 份。`
    emit('imported')
  } finally { busy.value = false }
}
function retry() {
  rows.value.filter(r => r.status === '失败').forEach(r => { r.status = '待导入'; r.error = '' })
  run()
}
</script>

<template>
  <t-button variant="outline" :disabled="disabled || busy" @click="dialog?.showModal()">导入文件夹</t-button>
  <dialog ref="dialog" @cancel="busy && $event.preventDefault()">
    <h2>导入文件夹</h2>
    <p>请选择资料类型文件夹，例如“04-会议纪要”。自动读取所有子目录中的文件，以第二层目录作为业务领域，保留完整来源目录。</p>
    <p>仅支持 UTF-8 Markdown／文本，每份最大 120 KB。此操作读取本次选择的文件，不会持续监听本地目录；再次选择会重新导入。</p>
    <input aria-label="选择资料类型文件夹" type="file" webkitdirectory multiple :disabled="busy" @change="choose" />
    <p v-if="rows.length">共 {{ rows.length }} 个文件，{{ pending.length }} 个待导入。请核对识别结果。</p>
    <div class="preview"><table v-if="rows.length"><thead><tr><th>文件路径</th><th>资料类型</th><th>业务领域</th><th>状态</th></tr></thead><tbody><tr v-for="row in rows" :key="row.path"><td>{{ row.path }}</td><td>{{ row.type }}</td><td>{{ row.domain }}</td><td>{{ row.status }}<span v-if="row.error">：{{ row.error }}</span></td></tr></tbody></table></div>
    <p role="status">{{ busy ? '正在处理，请稍候…' : message }}</p>
    <footer><t-button variant="outline" :disabled="busy" @click="dialog?.close()">关闭</t-button><t-button v-if="rows.some(r => r.status === '失败')" variant="outline" :disabled="busy" @click="retry">重试失败项</t-button><t-button theme="primary" :disabled="busy || !pending.length" @click="run">确认导入 {{ pending.length }} 份</t-button></footer>
  </dialog>
</template>

<style scoped>
dialog{width:min(960px,94vw);max-height:90vh;overflow:auto;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-xl);padding:24px;background:var(--td-bg-color-container);color:var(--td-text-color-primary);box-shadow:0 12px 48px color-mix(in srgb,var(--td-text-color-primary) 18%,transparent)}
dialog::backdrop{background:color-mix(in srgb,var(--td-text-color-primary) 32%,transparent)}
h2{font-size:var(--app-text-xl);font-weight:600;margin:0 0 12px}
p{margin:12px 0;color:var(--td-text-color-secondary);font-size:var(--app-text-sm);line-height:20px}
input{box-sizing:border-box;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-sm);padding:8px 11px;background:var(--td-bg-color-container);color:var(--td-text-color-primary);font:inherit;font-size:var(--app-text-sm)}
.preview{max-height:45vh;overflow:auto;margin-top:12px;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-md)}
table{width:100%;border-collapse:collapse;font-size:var(--app-text-sm);text-align:left}
th{background:var(--td-bg-color-page);color:var(--td-text-color-secondary);font-weight:500}
td,th{padding:10px 12px;border-bottom:1px solid var(--td-component-stroke);overflow-wrap:anywhere}
td:first-child{max-width:380px}
footer{display:flex;justify-content:flex-end;gap:8px;margin-top:18px}
</style>
