<template>
  <SettingDrawer v-model:visible="visible" title="知识修订" icon="history" width="640px" hide-footer>
    <div class="wiki-changes-toolbar">
      <t-select v-model="state" :options="states" @change="load(1)" />
      <t-button variant="outline" :loading="loading" @click="load(page)">刷新</t-button>
    </div>
    <p class="wiki-changes-hint">已有知识的修订经审核后发布，待审期间继续使用已发布版本。</p>
    <t-loading :loading="loading" style="width:100%">
      <div v-for="item in items" :key="item.id" class="wiki-changes-item">
        <div class="wiki-changes-title">{{ item.title }}</div>
        <div class="wiki-changes-meta">
          <t-tag size="small" :theme="item.review_state === 'pending' ? 'warning' : 'default'">{{ stateLabel(item.review_state) }}</t-tag>
          <span>已发布 v{{ item.version }} · 修订 v{{ item.review_version }}</span>
        </div>
        <t-button size="small" variant="text" @click="emit('select', item)">查看差异与审核</t-button>
      </div>
      <t-empty v-if="!loading && items.length === 0" description="暂无符合条件的修订" />
    </t-loading>
    <t-pagination v-if="total > 0" v-model="page" :total="total" :page-size="30" :show-page-size="false" @current-change="load" />
  </SettingDrawer>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import { listWikiChanges, type WikiPage } from '@/api/wiki'
const props = defineProps<{ visible: boolean; kbId: string }>()
const emit = defineEmits<{ (e: 'update:visible', value: boolean): void; (e: 'select', page: WikiPage): void }>()
const visible = computed({ get: () => props.visible, set: value => emit('update:visible', value) })
const state = ref('pending')
const page = ref(1)
const total = ref(0)
const items = ref<WikiPage[]>([])
const loading = ref(false)
const states = [{ label: '待审核', value: 'pending' }, { label: '已退回', value: 'rejected' }, { label: '已发布', value: 'approved' }, { label: '全部修订', value: '' }]
function stateLabel(value?: string) { return states.find(s => s.value === value)?.label || value }
let seq = 0
async function load(current = 1) {
  const request = ++seq
  page.value = current
  loading.value = true
  try {
    const res: any = await listWikiChanges(props.kbId, state.value, 30, (current - 1) * 30)
    if (request !== seq) return
    const data = res.data || res
    items.value = data.pages || []
    total.value = data.total || 0
  } catch (e: any) { if (request === seq) MessagePlugin.error(e?.message || '修订列表加载失败') }
  finally { if (request === seq) loading.value = false }
}
watch(() => [props.visible, props.kbId], () => { seq++; items.value = []; if (props.visible) void load(1) }, { immediate: true })
</script>

<style scoped lang="less">
.wiki-changes-toolbar { display: flex; gap: 12px; .t-select__wrap { flex: 1; } }
.wiki-changes-hint { color: var(--td-text-color-secondary); font-size: 12px; margin: 16px 0; }
.wiki-changes-item { padding: 16px 0; border-bottom: 1px solid var(--td-component-stroke); }
.wiki-changes-title { font-weight: 500; color: var(--td-text-color-primary); }
.wiki-changes-meta { display: flex; align-items: center; gap: 8px; margin: 8px 0; font-size: 12px; color: var(--td-text-color-secondary); }
.t-pagination { margin-top: 20px; }
</style>
