<template>
  <SettingDrawer class="mcp-tools-viewer-drawer" :visible="visible" :title="service?.name || t('mcpMetadata.tools')"
    :description="t('mcpToolViewer.viewTools')" icon="view-list" width="720px"
    storage-key="mcp-tools-viewer:width" hide-footer @update:visible="emit('update:visible', $event)">
    <template #header-actions>
      <t-button variant="text" shape="square" :aria-label="t('common.close')" :title="t('common.close')"
        @click="emit('update:visible', false)">
        <template #icon><t-icon name="close" /></template>
      </t-button>
    </template>
    <div class="mcp-tools-viewer">
      <div v-if="loading" class="mcp-tools-viewer__loading" role="status">
        <t-loading size="small" :text="t('common.loading')" />
      </div>
      <t-alert v-else-if="error" theme="error" :message="t('mcpMetadata.failed')">
        <template #operation>
          <t-button variant="text" size="small" @click="loadDirectory">{{ t('mcpMetadata.retry') }}</t-button>
        </template>
      </t-alert>
      <template v-else-if="snapshot">
        <p class="mcp-tools-viewer__count">{{ t('mcpMetadata.toolCount', { count: snapshot.tools.length }) }}</p>
        <t-alert v-if="snapshot.stale" theme="warning" :message="t('mcpMetadata.stale')" />
        <McpToolsList :key="service?.id" :tools="snapshot.tools" />
      </template>
      <t-empty v-else :description="t('mcpToolViewer.notSynced')" />
    </div>
  </SettingDrawer>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getMCPMetadata, type MCPMetadata, type MCPService } from '@/api/mcp-service'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import McpToolsList from './McpToolsList.vue'

const props = defineProps<{ visible: boolean; service: Pick<MCPService, 'id' | 'name'> | null }>()
const emit = defineEmits<{ (e: 'update:visible', value: boolean): void }>()
const { t } = useI18n()
const loading = ref(false)
const error = ref(false)
const snapshot = ref<MCPMetadata | null>(null)
let generation = 0

async function loadDirectory() {
  const current = ++generation
  snapshot.value = null
  error.value = false
  const id = props.service?.id
  if (!props.visible || !id) { loading.value = false; return }
  loading.value = true
  try {
    const saved = await getMCPMetadata(id)
    if (current === generation) snapshot.value = saved
  } catch {
    if (current === generation) error.value = true
  } finally {
    if (current === generation) loading.value = false
  }
}

watch(() => [props.visible, props.service?.id], loadDirectory, { immediate: true })
onBeforeUnmount(() => { generation++ })
</script>

<style scoped lang="less">
.mcp-tools-viewer {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}
.mcp-tools-viewer__loading {
  display: flex;
  justify-content: center;
  padding: 32px 0;
}
.mcp-tools-viewer__count {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}
</style>

<style lang="less">
.mcp-tools-viewer-drawer .t-drawer__content-wrapper {
  max-width: 100%;
}
</style>
