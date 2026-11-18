<template>
  <t-dialog :visible="visible" :header="copyToRoot ? '复制到 root' : '空间交接'" width="min(560px, calc(100vw - 32px))" placement="center" dialog-class-name="workspace-ownership-dialog" :close-on-overlay-click="false" :close-on-esc-keydown="!submitting || !!copyTaskId" :close-btn="!submitting || !!copyTaskId" :confirm-btn="{ content: copyToRoot ? '确认复制到 root' : '确认交接', loading: submitting, disabled: !canSubmit }" :cancel-btn="{ content: copyTaskId ? '关闭' : '取消', disabled: submitting && !copyTaskId }" @confirm="submit" @close="close">
    <div class="ownership-dialog">
      <p class="workspace-name">{{ tenantName }} <span>（ID: {{ tenantId }}）</span></p>
      <t-alert theme="warning" :message="copyToRoot ? '将可交接的空间资料复制到 root 的个人空间，原空间成员权限保持原样。' : '将可交接的空间资料复制到接替人的个人空间，并交接整个原空间。'" />
      <t-loading :loading="loading">
        <t-form label-align="top" class="ownership-form" :prevent-submit-default="true">
          <t-form-item label="当前所有者">
            <t-select v-model="previousOwner" :options="ownerOptions" placeholder="选择需要交接的所有者" :disabled="loading || submitting" />
          </t-form-item>
          <t-form-item label="接替人">
            <t-select v-model="successorId" :options="successorOptions" filterable clearable :filter="filterSuccessor" placeholder="选择接替人，可搜索姓名或邮箱" empty="暂无可选接替人" :loading="loading" :disabled="loading || submitting" />
          </t-form-item>
        </t-form>
      </t-loading>
      <p v-if="copyToRoot" class="ownership-description">root 已是当前所有者时，也可以在两栏都选择 root，补复制到其个人空间。</p>
      <p v-else class="ownership-description">交接后，接替人成为所有者；原所有者保留为只读成员，可以查看资料，不能编辑或管理。其他成员角色、空间名称和历史创建人记录保持原样。</p>
      <p class="ownership-description">复制范围包括知识库及文档、空间自建助手和技能、空间业务会话的文本记录。账号私有会话、运行环境和连接凭证保留在原处。</p>
      <t-alert v-if="copyProgress" theme="info" :message="copyProgress" />
      <t-alert v-if="error" theme="error" :message="error" />
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { get, post } from '@/utils/request'
import { listAllUsers, type SystemAdminUser } from '@/api/system'
import { makeSteerClientId } from '@/utils/steerId'

const props = defineProps<{ visible: boolean; tenantId: string; tenantName: string }>()
const emit = defineEmits<{ 'update:visible': [value: boolean]; success: [] }>()
type Member = { user_id: string; username?: string; email?: string; role: string; status: string }
const members = ref<Member[]>([]), users = ref<SystemAdminUser[]>([])
const owners = computed(() => members.value.filter(member => member.role === 'owner' && member.status === 'active'))
const previousOwner = ref(''), successorId = ref('')
const loading = ref(false), submitting = ref(false), error = ref('')
const copyTaskId = ref(''), copyProgress = ref('')
let pollTimer: ReturnType<typeof setTimeout> | undefined
const isRoot = (user: SystemAdminUser) => user.username === 'root' && user.is_system_admin
const copyToRoot = computed(() => users.value.some(user => user.id === successorId.value && isRoot(user)))
const ownerOptions = computed(() => owners.value.map(owner => ({
  value: owner.user_id, label: owner.email ? `${owner.username || owner.user_id}（${owner.email}）` : owner.username || owner.user_id,
})))
const successors = computed(() => users.value.filter(user => user.is_active && user.email && (isRoot(user)
  || (user.id !== previousOwner.value && !members.value.some(member => member.user_id === user.id && member.status !== 'active')))))
const successorOptions = computed(() => successors.value.map(user => ({
  value: user.id, label: `${user.username || user.id}（${user.email}）`,
})))
const canSubmit = computed(() => !loading.value && !submitting.value && owners.value.some(owner => owner.user_id === previousOwner.value)
  && successors.value.some(user => user.id === successorId.value))
function filterSuccessor(search: string, option: { label?: unknown }) {
  return String(option.label || '').toLowerCase().includes(search.trim().toLowerCase())
}
watch(previousOwner, () => {
  if (successorId.value === previousOwner.value && !copyToRoot.value) successorId.value = ''
})
watch([previousOwner, successorId], () => {
  if (!submitting.value) { copyTaskId.value = ''; copyProgress.value = ''; error.value = '' }
})
let request = 0
watch(() => [props.visible, props.tenantId], async (_, __, onCleanup) => {
  const current = ++request
  onCleanup(() => { ++request })
  clearTimeout(pollTimer)
  if (!props.visible) return
  submitting.value = false; copyTaskId.value = ''; copyProgress.value = ''
  members.value = []; users.value = []; previousOwner.value = ''; successorId.value = ''; error.value = ''; loading.value = true
  try {
    const [spaceMembers, platformUsers] = await Promise.all([
      (async () => {
        const result: Member[] = []
        let page = 1, total = 0
        do {
          const response = await get(`/api/v1/system/admin/platform/tenants/${props.tenantId}/members?page=${page++}&page_size=100`)
          if (current !== request) return []
          const rows = response.data?.members || []
          total = response.data?.total || 0
          if (!rows.length && result.length < total) throw new Error('成员列表不完整')
          result.push(...rows)
        } while (result.length < total)
        return result
      })(),
      (async () => {
        const result: SystemAdminUser[] = []
        let hasMore = false
        do {
          const response = await listAllUsers({ offset: result.length, limit: 100 })
          if (current !== request) return []
          if (!response.users.length && response.has_more) throw new Error('账号列表不完整')
          result.push(...response.users)
          hasMore = response.has_more
        } while (hasMore)
        return result
      })(),
    ])
    if (current !== request) return
    members.value = spaceMembers; users.value = platformUsers
    if (owners.value.length === 1) previousOwner.value = owners.value[0]!.user_id
    if (!owners.value.length) error.value = '该空间暂无可交接的所有者，请先检查空间成员。'
  } catch {
    if (current === request) error.value = '读取账号或所有者失败，请关闭后重新打开。'
  } finally {
    if (current === request) loading.value = false
  }
}, { immediate: true })

function close() {
  if (!submitting.value || copyTaskId.value) {
    clearTimeout(pollTimer)
    emit('update:visible', false)
  }
}
onUnmounted(() => clearTimeout(pollTimer))
function copyStorageKey() { return `workspace-root-copy:${props.tenantId}:${previousOwner.value}:${successorId.value}` }
function copyRequestId() {
  try {
    const existing = sessionStorage.getItem(copyStorageKey())
    if (existing) return existing
  } catch { /* Storage may be unavailable. The in-dialog task still resumes. */ }
  const id = copyTaskId.value || makeSteerClientId()
  try { sessionStorage.setItem(copyStorageKey(), id) } catch { /* Optional persistence. */ }
  return id
}
async function pollCopy(current: number) {
  try {
    const response = await get(`/api/v1/system/admin/platform/tenants/${props.tenantId}/ownership-copy/${copyTaskId.value}`)
    if (current !== request || !props.visible) return
    const job = response.data
    copyProgress.value = `复制进度：已完成 ${job.completed}/${response.total} 个知识库。最终确认前还会处理助手、技能及业务会话。关闭窗口后可重新选择同一接替人查看进度。`
    if (job.status === 'completed') {
      try { sessionStorage.removeItem(copyStorageKey()) } catch { /* Optional persistence. */ }
      submitting.value = false
      MessagePlugin.success(copyToRoot.value ? '已复制到 root 个人空间，原用户资料和编辑权限保持原样' : '空间已交接，资料已复制到接替人的个人空间')
      emit('update:visible', false); emit('success')
    } else if (job.status === 'failed') {
      submitting.value = false
      error.value = `${job.error || '复制失败'}。再次确认将继续本次复制。`
    } else {
      pollTimer = setTimeout(() => void pollCopy(current), 1200)
    }
  } catch {
    if (current !== request) return
    submitting.value = false
    error.value = '暂时无法读取复制进度，任务可能仍在继续。再次确认可查看本次任务。'
  }
}
async function submit() {
  if (!canSubmit.value) return
  const successor = successors.value.find(user => user.id === successorId.value)!
  submitting.value = true; error.value = ''
  try {
    const response = await post(`/api/v1/system/admin/platform/tenants/${props.tenantId}/ownership-transfer`, {
      previous_owner_id: previousOwner.value, successor_email: successor.email,
      request_id: copyRequestId(),
    })
    if (response.mode === 'copy_to_root' || response.mode === 'transfer_and_copy') {
      copyTaskId.value = response.data.id
      try { sessionStorage.setItem(copyStorageKey(), response.data.id) } catch { /* Optional persistence. */ }
      copyProgress.value = '复制任务已提交，正在读取进度…'
      await pollCopy(request)
      return
    }
    try { sessionStorage.removeItem(copyStorageKey()) } catch { /* Optional persistence. */ }
    MessagePlugin.success('空间交接成功，原所有者已降为只读成员')
    emit('update:visible', false)
    emit('success')
  } catch (err: any) {
    error.value = err?.response?.data?.error?.message || err?.response?.data?.message || '交接失败，请检查接替账号是否可用，并刷新成员状态后重试。'
  } finally {
    if (!copyTaskId.value || error.value) submitting.value = false
  }
}
</script>

<style scoped lang="less">
:global(.workspace-ownership-dialog) { display: flex; flex-direction: column; max-height: calc(100dvh - 128px); }
:global(.workspace-ownership-dialog .t-dialog__body) { min-height: 0; overflow: auto; }
:global(.workspace-ownership-dialog .t-dialog__header), :global(.workspace-ownership-dialog .t-dialog__footer) { flex-shrink: 0; }
.ownership-dialog { display: flex; flex-direction: column; gap: 16px; }
.workspace-name { margin: 0; font-weight: 600; overflow-wrap: anywhere; span { font-weight: 400; color: var(--td-text-color-secondary); } }
.ownership-form { margin-top: 4px; }
.ownership-description { margin: 0; color: var(--td-text-color-secondary); font-size: 13px; line-height: 1.7; }
</style>
