<template>
  <section class="platform-builtins">
    <t-alert theme="info" message="四个内置智能体由平台统一配置，保存后覆盖各空间的内置配置。用户复制的智能体保持独立；知识库及其他资源仍按实际使用者的权限访问。" />
    <t-alert v-if="error" theme="error" :message="error">
      <template #operation><t-button variant="text" @click="load">重试</t-button></template>
    </t-alert>
    <t-table :data="agents" :columns="columns" row-key="id" :loading="loading">
      <template #agent="{ row }"><strong>{{ row.name }}</strong><p class="description">{{ row.description }}</p></template>
      <template #status="{ row }">{{ row.config.model_id ? '已配置对话模型' : '待配置对话模型' }}</template>
      <template #operation="{ row }"><t-button variant="text" :disabled="loading || opening" @click="edit(row)">全局编辑</t-button></template>
    </t-table>
    <AgentEditorModal v-model:visible="visible" mode="edit" :agent="editing" platform-builtin @success="saved" />
  </section>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '@/utils/request'
import { useChatResourcesStore } from '@/stores/chatResources'
import type { CustomAgent } from '@/api/agent'
import AgentEditorModal from '../agent/AgentEditorModal.vue'

const route = useRoute(), router = useRouter()
const resources = useChatResourcesStore()
const agents = ref<CustomAgent[]>([]), editing = ref<CustomAgent | null>(null)
const visible = ref(false), loading = ref(false), opening = ref(false), error = ref('')
const configTenantID = ref<number>(0)
const columns = [
  { colKey: 'agent', title: '内置智能体' },
  { colKey: 'status', title: '模型配置', width: 200 },
  { colKey: 'operation', title: '操作', width: 120 },
]
let request = 0
async function load() {
  const current = ++request
  loading.value = true; error.value = ''
  agents.value = []; configTenantID.value = 0
  try {
    const result = await get('/api/v1/system/admin/platform/builtin-agents')
    if (current !== request) return
    agents.value = result.data || []
    configTenantID.value = Number(result.config_tenant_id)
  } catch { if (current === request) error.value = '读取全局内置智能体失败，请重试' }
  finally { if (current === request) loading.value = false }
}
async function edit(agent: CustomAgent) {
  if (opening.value || !configTenantID.value) return
  opening.value = true
  const current = request
  try {
    // The existing editor loads selectable resources in the configuration
    // workspace. This never changes the signed-in user's active workspace.
    await router.replace({ query: { ...route.query, target_tenant: String(configTenantID.value) } })
    if (current !== request) return
    editing.value = JSON.parse(JSON.stringify(agent)); visible.value = true
  } catch { error.value = '打开编辑器失败，请重试' }
  finally { opening.value = false }
}
async function saved() {
  resources.invalidate('agents')
  void load()
  try {
    // Refresh chat resources only after leaving the editor's target scope.
    const { target_tenant: _target, ...query } = route.query
    await router.replace({ query })
    await resources.ensureAgents(true)
  } catch { error.value = '全局配置已保存，当前页面的智能体列表刷新失败，请刷新页面' }
}
onMounted(load)
onUnmounted(() => { ++request })
</script>

<style scoped>
.platform-builtins { padding-top: 24px; }
.platform-builtins :deep(.t-alert) { margin-bottom: 20px; }
.description { margin: 8px 0 0; color: var(--td-text-color-secondary); }
</style>
