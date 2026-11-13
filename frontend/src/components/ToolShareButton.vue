<template>
  <t-button variant="text" size="small" @click="open">{{ $t('toolShare.share') }}</t-button>
  <t-dialog v-model:visible="visible" :header="`${$t('toolShare.share')} · ${name}`"
    :confirm-btn="null" :cancel-btn="null" :z-index="3100" destroy-on-close>
    <p>{{ $t('toolShare.hint') }}</p>
    <p>{{ $t(kind === 'mcp' ? 'toolShare.mcpHint' : 'toolShare.skillHint') }}</p>
    <t-loading :loading="loading">
      <p v-if="organizations.length === 0">{{ $t('toolShare.noOrgs') }}</p>
      <div v-for="org in organizations" :key="org.id" class="tool-share-row">
        <span>{{ org.name }}</span>
        <t-popconfirm v-if="shared.get(org.id)" :content="$t('toolShare.removeConfirm')"
          @confirm="change(org.id, shared.get(org.id))">
          <t-button variant="text" :disabled="busy">{{ $t('toolShare.remove') }}</t-button>
        </t-popconfirm>
        <t-button v-else variant="outline" :disabled="busy" @click="change(org.id)">{{ $t('toolShare.share') }}</t-button>
      </div>
    </t-loading>
  </t-dialog>
</template>
<script setup lang="ts">
import { ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { listMyOrganizations, type Organization } from '@/api/organization'
import { listToolShares, shareTool, removeToolShare, type SharedToolKind } from '@/api/tool-share'
const props = defineProps<{ kind: SharedToolKind; resourceId: string; name: string }>()
const { t } = useI18n()
const visible = ref(false)
const loading = ref(false)
const busy = ref(false)
const organizations = ref<Organization[]>([])
const shared = ref(new Map<string, string>())
async function load() {
  const response = await listMyOrganizations()
  organizations.value = (response.data?.organizations || []).filter(org => org.is_owner || org.my_role === 'admin' || org.my_role === 'editor')
  const entries = await Promise.all(organizations.value.map(async org => {
    const res = await listToolShares(org.id)
    const row = res.data.find(item => item.resource_type === props.kind && item.resource_id === props.resourceId)
    return [org.id, row?.id] as const
  }))
  shared.value = new Map(entries.filter((entry): entry is readonly [string, string] => !!entry[1]))
}
async function open() {
  visible.value = true; loading.value = true
  try { await load() } catch { MessagePlugin.error(t('toolShare.failed')) } finally { loading.value = false }
}
async function change(orgId: string, shareId?: string) {
  busy.value = true
  try {
    if (shareId) await removeToolShare(orgId, shareId)
    else await shareTool(orgId, props.kind, props.resourceId)
    await load(); MessagePlugin.success(t('toolShare.saved'))
  } catch { MessagePlugin.error(t('toolShare.failed')) } finally { busy.value = false }
}
</script>
<style scoped>
.tool-share-row { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 12px 0; border-bottom: 1px solid var(--td-component-border); }
</style>
