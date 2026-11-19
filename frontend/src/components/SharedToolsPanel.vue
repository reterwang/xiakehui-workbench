<template>
  <div class="shared-tools-panel">
    <h2>{{ $t(kind === 'skill' ? 'toolShare.skills' : 'toolShare.mcp') }}</h2>
    <p>{{ $t('toolShare.hint') }}</p>
    <p>{{ $t(kind === 'mcp' ? 'toolShare.mcpHint' : 'toolShare.skillHint') }}</p>
    <t-loading :loading="loading">
      <t-empty v-if="!loading && items.length === 0" :description="$t('toolShare.empty')" />
      <article v-for="item in items" :key="item.id" class="shared-tool">
        <div class="shared-tool__header">
          <strong>{{ item.name }}</strong>
          <t-tag :theme="item.available ? 'success' : 'default'">{{ $t(item.available ? 'toolShare.available' : 'toolShare.unavailable') }}</t-tag>
          <t-popconfirm v-if="item.can_remove" :content="$t('toolShare.removeConfirm')" @confirm="remove(item)">
            <t-button variant="text" :disabled="busy">{{ $t('toolShare.remove') }}</t-button>
          </t-popconfirm>
        </div>
        <p>{{ item.description }}</p>
        <small>{{ $t('toolShare.source') }}：{{ item.source_tenant_name }}</small>
      </article>
    </t-loading>
    <div v-if="canShare" class="shared-tool">
      <t-select v-model="selected" :placeholder="$t('toolShare.select')" :options="candidates" filterable clearable />
      <t-button theme="primary" :disabled="!selected || busy" @click="add">{{ $t('toolShare.add') }}</t-button>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useAuthStore } from '@/stores/auth'
import { listSkillCatalog } from '@/api/skill'
import { listMCPServices } from '@/api/mcp-service'
import { listToolShares, shareTool, removeToolShare, type SharedTool, type SharedToolKind } from '@/api/tool-share'
const props = defineProps<{ organizationId: string; kind: SharedToolKind; canContribute: boolean }>()
const emit = defineEmits<{ count: [value: number] }>()
const { t } = useI18n()
const auth = useAuthStore()
const canShare = computed(() => props.canContribute && auth.hasRole('admin'))
const items = ref<SharedTool[]>([])
const candidates = ref<{label: string; value: string}[]>([])
const selected = ref('')
const busy = ref(false)
const loading = ref(false)
let loadVersion = 0
async function load() {
  const version = ++loadVersion
  const organizationId = props.organizationId
  const kind = props.kind
  const tenantId = auth.effectiveTenantId
  loading.value = true
  items.value = []
  candidates.value = []
  selected.value = ''
  try {
    const response = await listToolShares(organizationId)
    if (version !== loadVersion) return
    items.value = response.data.filter(row => row.resource_type === kind)
    emit('count', items.value.length)
    if (canShare.value && tenantId) {
      const resources = kind === 'skill'
        ? (await listSkillCatalog()).data.filter(item => item.source_tenant_id === tenantId)
        : (await listMCPServices()).filter(item => item.tenant_id === tenantId && !item.platform_provided && !item.is_builtin)
      if (version !== loadVersion) return
      const sharedIds = new Set(items.value.map(row => row.resource_id))
      candidates.value = resources
        .filter(item => item.can_manage && item.resource_group !== 'builtin' && !sharedIds.has(item.id))
        .map(item => ({ label: item.name, value: item.id }))
    }
  } catch {
    if (version === loadVersion) { items.value = []; emit('count', 0); MessagePlugin.error(t('toolShare.failed')) }
  } finally { if (version === loadVersion) loading.value = false }
}
async function add() {
  if (busy.value || !canShare.value || !candidates.value.some(item => item.value === selected.value)) return
  busy.value = true
  try { await shareTool(props.organizationId, props.kind, selected.value); selected.value = ''; await load(); MessagePlugin.success(t('toolShare.saved')) }
  catch { MessagePlugin.error(t('toolShare.failed')) } finally { busy.value = false }
}
async function remove(item: SharedTool) {
  busy.value = true
  try { await removeToolShare(props.organizationId, item.id); await load(); MessagePlugin.success(t('toolShare.saved')) }
  catch { MessagePlugin.error(t('toolShare.failed')) } finally { busy.value = false }
}
watch(() => [props.organizationId, props.kind, canShare.value, auth.effectiveTenantId, auth.user?.id], load, { immediate: true })
</script>
<style scoped>
.shared-tools-panel > p { color: var(--td-text-color-secondary); margin: 12px 0; }
.shared-tool { border: 1px solid var(--td-component-border); border-radius: var(--td-radius-large); padding: 16px; margin: 16px 0; }
.shared-tool__header { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
.shared-tool p { white-space: pre-wrap; overflow-wrap: anywhere; margin: 12px 0; }
.shared-tool small { color: var(--td-text-color-secondary); }
.shared-tool > .t-button { margin-top: 12px; }
</style>
