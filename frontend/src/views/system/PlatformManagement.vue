<template>
  <div class="platform-management">
    <div class="section-header">
      <h2>平台管理</h2>
      <p>统一管理各空间的资源和成员，查看用户会话。点击「切换」进入知识库所属空间，以管理员权限打开该知识库。</p>
    </div>
    <t-tabs v-model="tab" @change="resetList">
      <t-tab-panel value="knowledge-bases" label="知识库与文档" />
      <t-tab-panel value="agents" label="智能体" />
      <t-tab-panel value="members" label="空间成员" />
      <t-tab-panel value="sessions" label="用户会话" />
      <t-tab-panel value="models" label="全局模型" />
      <t-tab-panel value="defaults" label="默认模型" />
      <t-tab-panel value="builtin-agents" label="内置智能体" />
    </t-tabs>
    <ModelSettings v-if="tab === 'models'" />
    <DefaultSettings v-else-if="tab === 'defaults'" />
    <PlatformBuiltinAgents v-else-if="tab === 'builtin-agents'" />
    <template v-else>
      <div class="platform-toolbar">
        <t-select v-model="tenant" placeholder="全部空间" clearable filterable :options="tenantOptions" :loading="tenantLoading" @change="resetList" />
        <t-input v-model="search" clearable placeholder="搜索名称或标题" @enter="resetList" @clear="resetList" />
        <t-input v-if="tab === 'sessions'" v-model="user" clearable placeholder="用户 ID（精确筛选）" @enter="resetList" @clear="resetList" />
        <t-button theme="default" variant="outline" @click="resetList">查询</t-button>
        <t-button v-if="tenant && tab !== 'sessions'" @click="createResource">{{ tab === 'members' ? '管理成员' : '新建' }}</t-button>
      </div>
      <t-alert v-if="error" theme="error" :message="error" close @close="error = ''" />
      <t-table :data="rows" :columns="columns" row-key="platformRowKey" :loading="loading" :pagination="{ current: page, pageSize: 20, total, showJumper: true, showPageSize: false }" @page-change="changePage">
        <template #tenant="{ row }">
          <span>{{ tenantName(row.tenant_id) }}</span><div class="muted">ID: {{ row.tenant_id }}</div>
          <t-button v-if="tab === 'knowledge-bases'" variant="text" theme="primary" size="small" @click="openOwnershipTransfer(row)">空间交接</t-button>
        </template>
        <template #name="{ row }">{{ row.name || row.title || '未命名会话' }}<div v-if="row.email" class="muted">{{ row.email }}</div></template>
        <template #ownership="{ row }">
          <div class="ownership-info">
            <div><span class="ownership-label">当前所有者：</span><span>{{ workspaceOwnerNames(row) }}</span></div>
            <div><span class="ownership-label">知识库创建者：</span><span>{{ row.creator === undefined ? '暂无法获取' : ownershipUserName(row.creator) }}</span></div>
            <t-tooltip v-if="row.last_ownership_transfer" :content="ownershipTransferDescription(row.last_ownership_transfer)">
              <div class="ownership-transfer"><t-tag theme="primary" variant="light" size="small">已交接</t-tag><span>{{ ownershipUserName(row.last_ownership_transfer.previous_owner) }} → {{ ownershipUserName(row.last_ownership_transfer.successor) }}</span></div>
            </t-tooltip>
            <div v-else class="muted">{{ row.last_ownership_transfer === undefined ? '交接记录暂无法获取' : '暂无交接记录' }}</div>
          </div>
        </template>
        <template #owner="{ row }">{{ row.user_id || '未知归属' }}<div class="muted">{{ row.kind || '普通／渠道会话' }}{{ row.parent_session_id ? ' · 子会话' : '' }}</div></template>
        <template #role="{ row }">{{ roleNames[row.role] || row.role }}</template>
        <template #updated="{ row }">
          {{ tab === 'sessions' ? formatSessionTime(row.updated_at) : (row.updated_at ? new Date(row.updated_at).toLocaleString() : '—') }}
        </template>
        <template #operation="{ row }">
          <t-button v-if="tab === 'knowledge-bases'" variant="text" theme="primary" :loading="switching === row.platformRowKey" :disabled="!!switching" @click="switchToKnowledgeBase(row)">切换</t-button>
          <t-button v-else variant="text" theme="primary" @click="openResource(row)">{{ tab === 'sessions' ? '只读查看' : '管理' }}</t-button>
          <t-popconfirm v-if="tab === 'knowledge-bases' || tab === 'agents'" :content="`确定删除「${row.name}」？所属空间：${tenantName(row.tenant_id)}`" @confirm="removeResource(row)">
            <t-button variant="text" theme="danger">删除</t-button>
          </t-popconfirm>
        </template>
      </t-table>
    </template>

    <WorkspaceOwnershipDialog v-if="ownershipVisible" v-model:visible="ownershipVisible" :tenant-id="ownershipTenant" :tenant-name="tenantName(ownershipTenant)" @success="ownershipTransferred" />
    <KnowledgeBaseEditorModal v-if="kbEditor" v-model:visible="kbEditor" :mode="editing ? 'edit' : 'create'" :kb-id="editing?.id" @success="load" />
    <AgentEditorModal v-if="agentEditor" v-model:visible="agentEditor" :mode="editing ? 'edit' : 'create'" :agent="editing" @success="load" />
    <t-drawer v-model:visible="membersVisible" :header="`成员管理 · ${tenantName(target)}`" size="85%" :footer="false" destroy-on-close>
      <TenantMembers v-if="membersVisible" :platform-tenant-id="target" />
    </t-drawer>
    <t-drawer v-model:visible="sessionVisible" :header="`只读会话 · ${selectedSession?.title || '未命名'} · ${tenantName(selectedSession?.tenant_id)}`" size="75%" :footer="false" destroy-on-close>
      <t-alert theme="info" message="仅查看已有记录。此页面不会发送消息或执行任务；附件与产物仍按关联权限访问。消息时间为北京时间。" />
      <t-loading :loading="messageLoading">
        <article v-for="message in messages" :key="message.id" class="history-message">
          <div class="message-heading">{{ message.role === 'user' ? '用户' : message.role === 'assistant' ? '助手' : message.role }}<span>{{ formatSessionTime(message.created_at) }}</span></div>
          <ReadonlyMessageContent :content="message.content" :role="message.role" :tenant-id="String(selectedSession.tenant_id)" :knowledge-references="message.knowledge_references" />
          <details v-if="message.agent_steps?.length"><summary>工具与执行步骤（历史记录）</summary><div v-for="(step, index) in message.agent_steps" :key="index" class="history-step"><strong>{{ step.tool_name || step.type || '步骤' }}</strong><pre>{{ JSON.stringify(step, null, 2) }}</pre></div></details>
          <details v-if="message.knowledge_references?.length"><summary>引用来源</summary><p v-for="(ref, index) in message.knowledge_references" :key="index">{{ ref.title || ref.knowledge_title || ref.knowledge_id || '引用' }}<t-button v-if="ref.knowledge_id" variant="text" @click="previewReference(ref)">查看原文</t-button></p></details>
          <p v-for="attachment in message.attachments || []" :key="attachment.id || attachment.name">{{ attachment.name || attachment.file_name || '附件' }}<t-button v-if="attachment.id" variant="text" @click="downloadAttachment(attachment)">下载附件</t-button></p>
          <t-button v-if="message.role === 'assistant'" variant="text" @click="loadArtifacts(message)">查看产物</t-button>
          <p v-for="artifact in message.platformArtifacts || []" :key="artifact.index">{{ artifact.file_name }}<t-button variant="text" @click="downloadFile(`${sessionBase()}/messages/${encodeURIComponent(message.id)}/artifacts/${artifact.index}/download`, artifact.file_name)">下载</t-button></p>
        </article>
        <t-button v-if="hasMoreMessages" theme="default" variant="outline" :loading="messageLoading" @click="loadMessages">加载更早消息</t-button>
        <t-empty v-if="!messageLoading && !messages.length" description="暂无历史消息" />
      </t-loading>
    </t-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { get, del, getDown } from '@/utils/request'
import { getApiBaseUrl } from '@/utils/api-base'
import { useAuthStore } from '@/stores/auth'
import { useUIStore } from '@/stores/ui'
import { useRoleLabel } from '@/composables/useRoleLabel'
import { navigateAfterTenantSwitch, persistLastActiveTenantPreference, stashTenantSwitchToast } from '@/utils/tenantSwitch'
import ModelSettings from '../settings/ModelSettings.vue'
import DefaultSettings from '../settings/DefaultSettings.vue'
import PlatformBuiltinAgents from './PlatformBuiltinAgents.vue'
import TenantMembers from '../settings/TenantMembers.vue'
import KnowledgeBaseEditorModal from '../knowledge/KnowledgeBaseEditorModal.vue'
import AgentEditorModal from '../agent/AgentEditorModal.vue'
import WorkspaceOwnershipDialog from './WorkspaceOwnershipDialog.vue'
import ReadonlyMessageContent from './ReadonlyMessageContent.vue'


const base = '/api/v1/system/admin/platform'
const route = useRoute(), router = useRouter()
const authStore = useAuthStore(), uiStore = useUIStore()
const { formatRole } = useRoleLabel()
const switching = ref('')
const ownershipVisible = ref(false), ownershipTenant = ref('')
const tab = ref('knowledge-bases'), tenant = ref(''), user = ref(''), search = ref('')
const tenants = ref<any[]>([]), rows = ref<any[]>([]), page = ref(1), total = ref(0)
const loading = ref(false), tenantLoading = ref(false), error = ref('')
const target = ref(''), editing = ref<any>(null), kbEditor = ref(false), agentEditor = ref(false), membersVisible = ref(false)
const sessionVisible = ref(false), selectedSession = ref<any>(null), messages = ref<any[]>([]), messageLoading = ref(false), hasMoreMessages = ref(false)
const roleNames: Record<string, string> = { owner: '所有者', admin: '管理员', contributor: '编辑', viewer: '访客' }
const sessionTimeFormatter = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
})

function formatSessionTime(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isFinite(date.getTime()) ? sessionTimeFormatter.format(date) : '—'
}

const tenantOptions = computed(() => tenants.value.map(t => ({ label: `${t.name}（${t.id}）`, value: String(t.id) })))
const tenantName = (id: unknown) => tenants.value.find(t => String(t.id) === String(id))?.name || `空间 ${id ?? ''}`
const columns = computed(() => [
  { colKey: 'tenant', title: '所属空间', width: 170 },
  { colKey: 'name', title: tab.value === 'sessions' ? '会话标题' : '名称', ellipsis: true },
  ...(tab.value === 'knowledge-bases' ? [{ colKey: 'ownership', title: '归属信息', width: 300 }] : []),
  ...(tab.value === 'sessions' ? [{ colKey: 'owner', title: '所属用户／类型', width: 220 }] : []),
  ...(tab.value === 'members' ? [{ colKey: 'role', title: '角色', width: 100 }] : [
    { colKey: 'updated', title: tab.value === 'sessions' ? '更新时间（北京时间）' : '更新时间', width: 180 },
  ]),
  { colKey: 'operation', title: '操作', width: tab.value === 'knowledge-bases' ? 200 : 150 },
])
type OwnershipUser = { id?: string; username?: string; display_name?: string }
type OwnershipTransfer = { created_at?: string; previous_owner: OwnershipUser; successor: OwnershipUser }
function ownershipUserName(user?: OwnershipUser | null) {
  return user?.display_name || user?.username || user?.id || '未记录'
}
function workspaceOwnerNames(row: { workspace_owners?: OwnershipUser[] }) {
  if (!Array.isArray(row.workspace_owners)) return '暂无法获取'
  return row.workspace_owners.map(ownershipUserName).join('、') || '暂无有效所有者'
}
function ownershipTransferDescription(transfer: OwnershipTransfer) {
  const date = transfer.created_at ? new Date(transfer.created_at) : null
  const time = date && Number.isFinite(date.getTime()) ? date.toLocaleString() : '时间未记录'
  return `最近一次空间交接：${ownershipUserName(transfer.previous_owner)} → ${ownershipUserName(transfer.successor)}；${time}。当前归属以当前所有者为准。`
}
let listRequest = 0, messageRequest = 0
async function load() {
  if (['models', 'defaults', 'builtin-agents'].includes(tab.value)) { ++listRequest; loading.value = false; return }
  const request = ++listRequest
  loading.value = true; error.value = ''
  try {
    const query = new URLSearchParams({ page: String(page.value), page_size: '20', q: search.value })
    if (tenant.value) query.set('tenant_id', tenant.value)
    if (tab.value === 'sessions' && user.value) query.set('user_id', user.value)
    const result = await get(`${base}/${tab.value === 'sessions' ? 'sessions' : `resources/${tab.value}`}?${query}`)
    if (request === listRequest) { rows.value = (result.data || []).map((row: any) => ({ ...row, platformRowKey: `${row.tenant_id}:${row.id}` })); total.value = result.total || 0 }
  } catch { if (request === listRequest) error.value = '加载失败，请重试' }
  finally { if (request === listRequest) loading.value = false }
}
function resetList() { page.value = 1; void load() }
function changePage(value: { current: number }) { page.value = value.current; void load() }
function openOwnershipTransfer(row: any) {
  if (!authStore.isSystemAdmin) return
  ownershipTenant.value = String(row.tenant_id)
  ownershipVisible.value = true
}
async function ownershipTransferred() {
  await authStore.refreshFromAuthMe()
  await load()
}
async function setTarget(id: unknown) {
  target.value = String(id)
  await router.replace({ query: { ...route.query, target_tenant: target.value } })
}
async function createResource() {
  await setTarget(tenant.value); editing.value = null
  if (tab.value === 'knowledge-bases') kbEditor.value = true
  if (tab.value === 'agents') agentEditor.value = true
  if (tab.value === 'members') membersVisible.value = true
}
async function openResource(row: any) {
  if (tab.value === 'sessions') {
    selectedSession.value = row; messages.value = []; hasMoreMessages.value = true; sessionVisible.value = true
    ++messageRequest; await loadMessages(); return
  }
  await setTarget(row.tenant_id)
  if (tab.value === 'knowledge-bases') { editing.value = row; kbEditor.value = true }
  if (tab.value === 'members') membersVisible.value = true
  if (tab.value === 'agents') {
    try { const response = await get(`/api/v1/agents/${encodeURIComponent(row.id)}`); editing.value = response.data || response; agentEditor.value = true }
    catch { MessagePlugin.error('读取智能体失败') }
  }
}
async function switchToKnowledgeBase(row: any) {
  if (switching.value) return
  const tenantId = Number(row.tenant_id), kbId = String(row.id || '')
  if (!authStore.isSystemAdmin || !Number.isSafeInteger(tenantId) || tenantId <= 0 || !kbId) return
  switching.value = row.platformRowKey || `${tenantId}:${kbId}`
  try {
    // 先确认目标知识库仍存在且属于该空间；失败时保留当前空间与设置页面。
    const result = await get(`${base}/tenants/${tenantId}/knowledge-bases/${encodeURIComponent(kbId)}`)
    if (result.data?.id !== kbId || Number(result.data?.tenant_id) !== tenantId) throw new Error('知识库已变更')
    authStore.setSelectedTenant(tenantId, tenantName(tenantId))
    const home = Number(authStore.user?.tenant_id)
    await Promise.race([
      persistLastActiveTenantPreference(tenantId === home ? null : tenantId),
      new Promise(resolve => setTimeout(resolve, 500)),
    ])
    stashTenantSwitchToast({ name: tenantName(tenantId), role: formatRole(authStore.currentTenantRole), roleEnum: authStore.currentTenantRole })
    uiStore.closeSettings()
    navigateAfterTenantSwitch(kbId)
  } catch {
    MessagePlugin.error('切换失败，请刷新列表后重试')
  } finally {
    switching.value = ''
  }
}
async function removeResource(row: any) {
  try { await del(`${base}/tenants/${row.tenant_id}/${tab.value}/${encodeURIComponent(row.id)}`); await load() }
  catch { MessagePlugin.error('删除失败，请检查引用和资源状态') }
}
async function loadMessages() {
  const session = selectedSession.value; if (!session) return
  const request = ++messageRequest; messageLoading.value = true
  try {
    const query = new URLSearchParams({ limit: '20' })
    if (messages.value.length) query.set('before_time', messages.value[0].created_at)
    const result = await get(`${base}/tenants/${session.tenant_id}/sessions/${encodeURIComponent(session.id)}/messages?${query}`)
    if (request !== messageRequest) return
    const incoming = result.data || []
    messages.value = [...incoming, ...messages.value].filter((m, i, list) => list.findIndex(v => v.id === m.id) === i).sort((a, b) => new Date(a.created_at).getTime() - new Date(b.created_at).getTime())
    hasMoreMessages.value = incoming.length >= 20
  } catch { if (request === messageRequest) MessagePlugin.error('读取历史消息失败') }
  finally { if (request === messageRequest) messageLoading.value = false }
}
async function downloadFile(url: string, name: string) {
  try {
    const blob = await getDown(url)
    const objectURL = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = objectURL; link.download = name || '文件'; link.click()
    setTimeout(() => URL.revokeObjectURL(objectURL), 1000)
  } catch { MessagePlugin.error('无法下载，请检查文件状态与访问权限') }
}
function sessionBase() {
  const session = selectedSession.value
  return `${base}/tenants/${session.tenant_id}/sessions/${encodeURIComponent(session.id)}`
}
function previewReference(ref: any) {
  if (ref.knowledge_id) void downloadFile(`${window.location.origin}${getApiBaseUrl()}/api/v1/knowledge/${encodeURIComponent(ref.knowledge_id)}/download`, ref.title || ref.knowledge_title || '引用原文')
}
function downloadAttachment(attachment: any) {
  void downloadFile(`${sessionBase()}/attachments/${encodeURIComponent(attachment.id)}/preview`, attachment.name || attachment.file_name)
}
async function loadArtifacts(message: any) {
  try {
    const result = await get(`${sessionBase()}/messages/${encodeURIComponent(message.id)}/artifacts`)
    message.platformArtifacts = result.data || []
    if (!message.platformArtifacts.length) MessagePlugin.info('此消息暂无可下载产物')
  } catch { MessagePlugin.error('读取产物失败') }
}
onMounted(async () => {
  tenantLoading.value = true
  try {
    let p = 1, count = 0
    do { const result = await get(`${base}/tenants?page=${p++}&page_size=100`); tenants.value.push(...(result.data || [])); count = result.total || 0 } while (tenants.value.length < count)
  } catch { error.value = '空间列表加载失败' }
  finally { tenantLoading.value = false }
  await load()
})
</script>

<style scoped lang="less">
.platform-management { color: var(--td-text-color-primary); }
.section-header { margin-bottom: 24px; h2 { margin: 0 0 12px; font-size: 22px; font-weight: 600; } p { color: var(--td-text-color-secondary); font-size: var(--app-text-base); line-height: 1.6; } }
.platform-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; margin: 24px 0 20px; :deep(.t-select__wrap), :deep(.t-input__wrap) { width: 220px; } }
.muted { color: var(--td-text-color-secondary); font-size: var(--app-text-sm); margin-top: 4px; }
.ownership-info { display: flex; flex-direction: column; gap: 6px; overflow-wrap: anywhere; }
.ownership-label { color: var(--td-text-color-secondary); }
.ownership-transfer { display: flex; align-items: center; gap: 6px; }
.history-message { padding: 24px 0; border-bottom: 1px solid var(--td-component-border); }
.message-heading { display: flex; justify-content: space-between; gap: 16px; font-weight: 600; margin-bottom: 12px; span { font-size: var(--app-text-sm); color: var(--td-text-color-secondary); font-weight: 400; } }
details { margin-top: 16px; summary { cursor: pointer; color: var(--td-brand-color); } pre { white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--app-text-sm); background: var(--td-bg-color-secondarycontainer); padding: 12px; border-radius: 6px; } }
</style>
