<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { applyDocumentAssets, previewDocumentAssets, type AssetReport, type AssetRequest } from '@/api/documentAssets'

const props = defineProps<{ visible: boolean; kbId: string }>()
const emit = defineEmits<{ 'update:visible': [boolean] }>()
const { locale } = useI18n()
const zh = computed(() => String(locale.value).startsWith('zh'))
const text = (cn: string, en: string) => zh.value ? cn : en
const busy = ref(false)
const clean = ref(false)
const cursor = ref('')
const keyword = ref('')
const report = ref<AssetReport | null>(null)
const selectedDocument = ref('')
const selectedFile = ref('')
const assignments = ref<Record<string, string[]>>({})
let previewRequest: AssetRequest | null = null
let generation = 0
const documentOptions = computed(() => report.value?.documents.map(id => ({ label: report.value?.names[id] || id, value: id })) || [])
const fileOptions = computed(() => report.value?.unassigned.map(file => ({ label: `${file.title} (${file.folder})`, value: file.id })) || [])
const reason = (value: string) => ({
  reference_unresolved: text('引用未找到对应文件', 'Referenced file not found'),
  reference_ambiguous: text('存在多个同名文件，需要确认', 'Multiple matching files require confirmation'),
  resource_missing: text('原始文件不可用', 'Source file unavailable'),
  source_unavailable: text('正文暂不可读，原有关联已保留', 'Source unavailable; existing relationships retained'),
  source_attachment_missing: text('来源附件尚未入库，请检查同步结果', 'Source attachment was not imported; check the sync result'),
}[value] || value)
const basis = (value: string) => ({ source: text('来源关系', 'Source relationship'), reference: text('正文引用', 'Document reference'),
  embedded: text('文档内嵌', 'Embedded file'), package: text('清洗目录', 'Confirmed directory'), manual: text('人工确认', 'Confirmed assignment') }[value] || value)

async function preview(next = false) {
  const ticket = ++generation
  if (next) cursor.value = report.value?.next_cursor || ''
  const request: AssetRequest = { cursor: cursor.value, limit: 20, clean_structure: clean.value,
    asset_keyword: keyword.value, assignments: Object.fromEntries(Object.entries(assignments.value).map(([id, files]) => [id, [...files]])) }
  busy.value = true
  try {
    const response: any = await previewDocumentAssets(props.kbId, request)
    if (ticket !== generation) return
    report.value = response.data
    previewRequest = request
  } catch { if (ticket === generation) { report.value = null; previewRequest = null } }
  finally { if (ticket === generation) busy.value = false }
}

async function apply() {
  if (!report.value || !previewRequest) return
  const ticket = ++generation
  busy.value = true
  try {
    const response: any = await applyDocumentAssets(props.kbId, previewRequest, report.value.token)
    if (ticket !== generation) return
    report.value = response.data
    MessagePlugin.success(text('关联已保存，文件和原文保持不变', 'Relationships saved; source files preserved'))
  } finally { if (ticket === generation) busy.value = false }
}

function assign() {
  if (!selectedDocument.value || !selectedFile.value) return
  const list = assignments.value[selectedDocument.value] || []
  assignments.value[selectedDocument.value] = [...new Set([...list, selectedFile.value])]
  void preview()
}

watch(() => [props.visible, props.kbId], () => {
  generation++
  busy.value = false
  report.value = null
  previewRequest = null
  cursor.value = ''
  assignments.value = {}
  selectedDocument.value = ''
  selectedFile.value = ''
  if (props.visible) void preview()
}, { immediate: true })
</script>

<template>
  <t-dialog :visible="visible" :header="text('文档、图片与附件关联', 'Document and file relationships')" width="920px"
    :footer="false" @close="emit('update:visible', false)">
    <div class="asset-controls">
      <t-checkbox v-model="clean" @change="report = null; previewRequest = null">
        {{ text('本批目录已清洗：每目录一篇主文档，资源放在“图片和附件”内', 'Confirmed structure: one main document per folder, files in 图片和附件') }}
      </t-checkbox>
      <p>{{ text('先预览再保存。仅更新归属关系，不删除文件、不改写原文、不调用图片模型。', 'Preview before saving. Updates relationships without deleting files, rewriting content or calling an image model.') }}</p>
      <t-button :loading="busy" @click="preview()">{{ text('重新预览', 'Preview again') }}</t-button>
    </div>
    <template v-if="report">
      <p>{{ text('本批', 'This page') }}：{{ report.documents.length }} {{ text('篇文档', 'documents') }}，{{ report.links.length }} {{ text('条关联', 'relationships') }}，{{ report.issues.length }} {{ text('项待确认', 'unresolved references') }}</p>
      <div class="asset-table">
        <table>
          <thead><tr><th>{{ text('主文档', 'Main document') }}</th><th>{{ text('图片或附件', 'Image or attachment') }}</th><th>{{ text('依据', 'Evidence') }}</th></tr></thead>
          <tbody><tr v-for="link in report.links" :key="`${link.document_id}:${link.resource_id}`">
            <td>{{ report.names[link.document_id] }}</td>
            <td>{{ report.names[link.child_knowledge_id || ''] || text('文档内嵌资源', 'Embedded resource') }}</td><td>{{ basis(link.basis) }}</td>
          </tr></tbody>
        </table>
        <p v-for="(issue, i) in report.issues" :key="i">{{ report.names[issue.document_id] }}：{{ reason(issue.reason) }} {{ issue.reference }}</p>
      </div>
      <details>
        <summary>{{ text('确认未关联文件的归属', 'Assign an unresolved file') }}</summary>
        <p>{{ text('未关联文件每次显示最多100项，可按文件名搜索；不能仅凭文件名相似确认归属。', 'Shows up to 100 unassigned files. Search by filename; verify the actual source before assigning.') }}</p>
        <div class="asset-controls">
          <t-input v-model="keyword" :placeholder="text('搜索未关联文件名', 'Search unassigned filenames')" />
          <t-button :disabled="busy" @click="preview()">{{ text('搜索', 'Search') }}</t-button>
          <t-select v-model="selectedDocument" :options="documentOptions" :placeholder="text('所属主文档', 'Main document')" filterable />
          <t-select v-model="selectedFile" :options="fileOptions" :placeholder="text('待关联文件', 'File to assign')" filterable />
          <t-button :disabled="busy || !selectedDocument || !selectedFile" @click="assign">{{ text('加入预览', 'Add to preview') }}</t-button>
        </div>
      </details>
      <div class="asset-controls">
        <t-button :loading="busy" :disabled="report.applied" @click="apply">{{ text('保存本批关联', 'Save this page') }}</t-button>
        <t-button v-if="report.next_cursor" variant="outline" :disabled="busy" @click="preview(true)">{{ text('下一批文档', 'Next documents') }}</t-button>
      </div>
    </template>
  </t-dialog>
</template>

<style scoped>
.asset-controls { display: flex; flex-wrap: wrap; gap: 12px; margin: 16px 0; }
.asset-controls p { width: 100%; color: var(--td-text-color-secondary); }
.asset-controls :deep(.t-select__wrap), .asset-controls :deep(.t-input__wrap) { max-width: 280px; }
.asset-table { max-height: 360px; overflow: auto; overflow-wrap: anywhere; }
table { width: 100%; border-collapse: collapse; }
th, td { padding: 10px; text-align: left; border-bottom: 1px solid var(--td-component-border); }
</style>
