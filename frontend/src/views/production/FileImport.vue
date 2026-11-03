<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { productionAPI } from '@/api/production'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{ libraryId: string; disabled?: boolean }>()
const emit = defineEmits<{ imported: []; busy: [value: boolean] }>()
const auth = useAuthStore(), dialog = ref<HTMLDialogElement>(), fileInput = ref<HTMLInputElement>(), busy = ref(false)
type Row = { filename: string; title: string; body?: string; status: string; error: string }
const rows = ref<Row[]>([]), message = ref('')
const metadata = reactive({ document_type: '', domain: '', source_path: '' })
const pending = computed(() => rows.value.filter(r => r.body !== undefined && r.status !== '已导入'))
let disposed = false
watch(busy, value => emit('busy', value), { flush: 'sync' })
onBeforeUnmount(() => { disposed = true })
function failure(e: unknown) {
  const err = e as { response?: { data?: { message?: string } }; message?: string }
  return err.response?.data?.message || err.message || '操作失败'
}
async function choose(event: Event) {
  const input = event.target as HTMLInputElement, files = Array.from(input.files || [])
  input.value = ''
  if (!files.length) return
  const tenant = auth.effectiveTenantId
  rows.value = []; message.value = ''; busy.value = true; dialog.value?.showModal()
  try {
    for (const file of files) {
      if (disposed || tenant !== auth.effectiveTenantId) return
      const row: Row = { filename: file.name, title: file.name.replace(/\.[^.]+$/, ''), status: '待导入', error: '' }
      try {
        if (!/\.(md|markdown|txt)$/i.test(file.name)) throw new Error('仅支持 Markdown／TXT')
        if (!row.title.trim() || new TextEncoder().encode(row.title).length > 300) throw new Error('标题为空或超过 300 字节')
        if (file.size > 120000) throw new Error('超过 120 KB')
        const body = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
        if (!body.trim()) throw new Error('正文为空')
        row.body = body
      } catch (e) { row.status = '已跳过'; row.error = failure(e) }
      rows.value.push(row)
    }
  } finally { busy.value = false }
}
async function run() {
  const tenant = auth.effectiveTenantId, libraryId = props.libraryId
  const context = { document_type: metadata.document_type.trim(), domain: metadata.domain.trim(), source_path: metadata.source_path.trim() }
  if (!context.document_type || !context.domain || !context.source_path) { message.value = '请填写资料类型、业务领域和来源目录。'; return }
  busy.value = true; message.value = ''
  try {
    for (const row of [...pending.value]) {
      if (disposed || tenant !== auth.effectiveTenantId) return
      try {
        await productionAPI.import({ ...context, library_id: libraryId, title: row.title, body: row.body })
        row.status = '已导入'; row.body = undefined; row.error = ''
      } catch (e) { row.status = '失败'; row.error = failure(e) }
    }
    if (disposed || tenant !== auth.effectiveTenantId) return
    message.value = `已导入 ${rows.value.filter(r => r.status === '已导入').length} 份，失败 ${rows.value.filter(r => r.status === '失败').length} 份，跳过 ${rows.value.filter(r => r.status === '已跳过').length} 份。`
    emit('imported')
  } finally { busy.value = false }
}
</script>

<template>
  <t-button variant="outline" :disabled="disabled || busy" @click="fileInput?.click()">＋ 添加文档</t-button>
  <input ref="fileInput" class="hidden-input" type="file" accept=".md,.markdown,.txt" multiple :disabled="disabled || busy" @change="choose" />
  <dialog ref="dialog" @cancel="busy && $event.preventDefault()">
    <form @submit.prevent="run">
      <h2>导入文档</h2><p>本批文件使用相同的业务信息；不同类型或业务的资料可分批添加。支持 UTF-8 Markdown／TXT，每份最大 120 KB。</p>
      <div class="fields"><label>资料类型 *<input v-model="metadata.document_type" required :disabled="busy" placeholder="例如：会议纪要" /></label><label>业务领域 *<input v-model="metadata.domain" required :disabled="busy" placeholder="按已有业务目录填写" /></label><label>来源目录 *<input v-model="metadata.source_path" required :disabled="busy" placeholder="例如：04-会议纪要/商业化" /></label></div>
      <div class="preview"><table><thead><tr><th>文件</th><th>状态</th></tr></thead><tbody><tr v-for="(row, index) in rows" :key="index"><td>{{ row.filename }}</td><td>{{ row.status }}<span v-if="row.error">：{{ row.error }}</span></td></tr></tbody></table></div>
      <p role="status">{{ busy ? '正在处理，请稍候…' : message }}</p>
      <footer><t-button variant="outline" :disabled="busy" @click="dialog?.close()">关闭</t-button><t-button theme="primary" type="submit" :disabled="busy || !pending.length">确认导入 {{ pending.length }} 份</t-button></footer>
    </form>
  </dialog>
</template>

<style scoped>
.hidden-input{display:none}
dialog{width:min(720px,90vw);max-height:90vh;overflow:auto;box-sizing:border-box;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-xl);padding:24px;background:var(--td-bg-color-container);color:var(--td-text-color-primary);box-shadow:0 12px 48px color-mix(in srgb,var(--td-text-color-primary) 18%,transparent)}
dialog::backdrop{background:color-mix(in srgb,var(--td-text-color-primary) 32%,transparent)}
h2{font-size:var(--app-text-xl);font-weight:600;margin:0 0 12px}
p{margin:0;color:var(--td-text-color-secondary);font-size:var(--app-text-sm);line-height:20px}
.fields{display:flex;flex-direction:column;gap:14px;margin:20px 0}
.fields label{display:flex;flex-direction:column;gap:6px;color:var(--td-text-color-secondary);font-size:var(--app-text-sm)}
input{box-sizing:border-box;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-sm);padding:8px 11px;background:var(--td-bg-color-container);color:var(--td-text-color-primary);font:inherit;font-size:var(--app-text-sm)}
.preview{max-height:35vh;overflow:auto;margin-top:12px;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-md)}
table{width:100%;border-collapse:collapse;font-size:var(--app-text-sm);text-align:left}
th{background:var(--td-bg-color-page);color:var(--td-text-color-secondary);font-weight:500}
td,th{padding:10px 12px;border-bottom:1px solid var(--td-component-stroke);overflow-wrap:anywhere}
footer{display:flex;justify-content:flex-end;gap:8px;margin-top:18px}
</style>
