<template>
  <section class="tool-resource-section" :data-group="group">
    <button type="button" class="tool-section-header" :aria-expanded="expanded" :aria-controls="contentId"
      @click="expanded = !expanded">
      <t-icon :name="icons[group]" size="14px" aria-hidden="true" />
      <span>{{ title }}</span>
      <span class="tool-section-count">{{ count }}</span>
      <t-icon class="tool-section-toggle" :name="expanded ? 'chevron-down' : 'chevron-right'" size="14px"
        aria-hidden="true" />
    </button>
    <div v-show="expanded" :id="contentId" class="tool-section-content">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref, useId } from 'vue'
import type { ToolResourceGroup } from '@/utils/toolResourceGroups'

defineProps<{ group: ToolResourceGroup; title: string; count: number }>()

const icons: Record<ToolResourceGroup, string> = { builtin: 'app', mine: 'user', shared: 'usergroup-add' }
const expanded = ref(true)
const contentId = `tool-section-${useId()}`
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.tool-resource-section {
  margin-bottom: 28px;
}

.tool-section-header {
  .resource-section-header();
  width: 100%;
  border: 0;
  background: transparent;
  font-family: inherit;
  text-align: left;
}

.tool-section-content {
  margin-top: 12px;
}
</style>
