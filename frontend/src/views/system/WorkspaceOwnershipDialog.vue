<template>
  <t-dialog :visible="visible" header="空间交接" width="min(560px, calc(100vw - 32px))" placement="center" dialog-class-name="workspace-ownership-dialog" :close-on-overlay-click="false" :close-on-esc-keydown="!submitting" :close-btn="!submitting" :confirm-btn="{ content: '确认交接', loading: submitting, disabled: !canSubmit }" :cancel-btn="{ content: '取消', disabled: submitting }" @confirm="submit" @close="close">
    <div class="ownership-dialog">
      <p class="workspace-name">{{ tenantName }} <span>（ID: {{ tenantId }}）</span></p>
      <t-alert theme="warning" message="本操作交接整个空间，影响其中全部知识库、文档和其他空间资源，并非仅当前一行知识库。" />
      <t-loading :loading="loading">
        <t-form label-align="top" class="ownership-form" :prevent-submit-default="true">
          <t-form-item label="原所有者">
            <t-select v-model="previousOwner" :options="ownerOptions" placeholder="选择需要交接的所有者" :disabled="loading || submitting" />
          </t-form-item>
          <t-form-item label="接替账号邮箱">
            <t-input v-model="successorEmail" placeholder="填写已注册的平台账号邮箱" :disabled="submitting" />
          </t-form-item>
        </t-form>
      </t-loading>
      <p class="ownership-description">交接后，接替人成为所有者；原所有者保留为只读成员，可以查看资料，不能编辑或管理。其他成员角色、空间名称和历史创建人记录保持原样。</p>
      <p class="ownership-description">平台管理员权限、跨空间权限及 API Key 不随本次交接撤销。</p>
      <t-alert v-if="error" theme="error" :message="error" />
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { get, post } from '@/utils/request'

const props = defineProps<{ visible: boolean; tenantId: string; tenantName: string }>()
const emit = defineEmits<{ 'update:visible': [value: boolean]; success: [] }>()
type Owner = { user_id: string; username?: string; email?: string }
const owners = ref<Owner[]>([]), previousOwner = ref(''), successorEmail = ref('')
const loading = ref(false), submitting = ref(false), error = ref('')
const ownerOptions = computed(() => owners.value.map(owner => ({
  value: owner.user_id, label: owner.email ? `${owner.username || owner.user_id}（${owner.email}）` : owner.username || owner.user_id,
})))
const canSubmit = computed(() => !loading.value && !submitting.value && owners.value.some(owner => owner.user_id === previousOwner.value)
  && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(successorEmail.value.trim()))
let request = 0
watch(() => [props.visible, props.tenantId], async () => {
  const current = ++request
  if (!props.visible) return
  owners.value = []; previousOwner.value = ''; successorEmail.value = ''; error.value = ''; loading.value = true
  try {
    const result: Owner[] = []
    let page = 1, count = 0, total = 0
    do {
      const response = await get(`/api/v1/system/admin/platform/tenants/${props.tenantId}/members?page=${page++}&page_size=100`)
      if (current !== request) return
      const members = response.data?.members || []
      total = response.data?.total || 0
      if (!members.length && count < total) throw new Error('成员列表不完整')
      count += members.length
      result.push(...members.filter((member: any) => member.role === 'owner' && member.status === 'active'))
    } while (count < total)
    owners.value = result
    if (result.length === 1) previousOwner.value = result[0]!.user_id
    if (!result.length) error.value = '该空间暂无可交接的所有者，请先检查空间成员。'
  } catch {
    if (current === request) error.value = '读取所有者失败，请关闭后重新打开。'
  } finally {
    if (current === request) loading.value = false
  }
}, { immediate: true })

function close() {
  if (!submitting.value) emit('update:visible', false)
}
async function submit() {
  if (!canSubmit.value) return
  const email = successorEmail.value.trim()
  if (owners.value.find(owner => owner.user_id === previousOwner.value)?.email?.toLowerCase() === email.toLowerCase()) {
    error.value = '接替账号不能是原所有者本人。'
    return
  }
  submitting.value = true; error.value = ''
  try {
    await post(`/api/v1/system/admin/platform/tenants/${props.tenantId}/ownership-transfer`, {
      previous_owner_id: previousOwner.value, successor_email: email,
    })
    MessagePlugin.success('空间交接成功，原所有者已降为只读成员')
    emit('update:visible', false)
    emit('success')
  } catch (err: any) {
    error.value = err?.response?.data?.error?.message || err?.response?.data?.message || '交接失败，请检查接替账号是否可用，并刷新成员状态后重试。'
  } finally {
    submitting.value = false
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
