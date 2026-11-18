<template>
  <div class="skill-version-history">
    <t-loading v-if="loading && !rows.length" :text="t('common.loading')" />
    <div v-else-if="failed" class="skill-version-history__empty">
      <p>{{ text('failed') }}</p><t-button variant="outline" @click="load()">{{ text('retry') }}</t-button>
    </div>
    <p v-else-if="!rows.length" class="skill-version-history__empty">{{ text('empty') }}</p>
    <article v-for="row in rows" :key="row.id" class="skill-version-history__row">
      <div class="skill-version-history__heading">
        <strong>{{ row.version || text('noVersion') }}</strong>
        <span>{{ text('revision') }} {{ row.revision }}</span>
        <t-tag v-if="row.revision === currentRevision" theme="success" variant="light" size="small">{{ text('current') }}</t-tag>
      </div>
      <p v-if="row.description" :title="row.description">{{ row.description }}</p>
      <div class="skill-version-history__meta">
        <span>{{ operation(row) }} · {{ new Date(row.published_at || row.created_at).toLocaleString() }}</span>
        <t-button variant="text" size="small" @click="$emit('inspect', row)">
          <template #icon><t-icon name="folder" /></template>{{ text('view') }}
        </t-button>
        <t-button v-if="row.revision !== currentRevision" variant="text" size="small" @click="target = row">
          <template #icon><t-icon name="rollback" /></template>{{ text('rollback') }}
        </t-button>
      </div>
    </article>
    <t-button v-if="hasMore" variant="text" :loading="loading" @click="load(true)">{{ text('more') }}</t-button>
    <t-dialog :visible="!!target" :header="text('confirmRollback')" :z-index="3200"
      :confirm-btn="{ content: text('confirmRollback'), loading: saving, disabled: saving }" :cancel-btn="{ content: t('common.cancel'), disabled: saving }"
      :close-on-overlay-click="!saving" :close-on-esc-keydown="!saving" :close-btn="!saving"
      @close="target = null" @cancel="target = null" @confirm="rollback">
      <p>{{ target?.version || text('noVersion') }} · {{ text('revision') }} {{ target?.revision }}</p>
      <p>{{ text('rollbackHint') }}</p>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { listSkillRevisions, rollbackSkillRevision, type SkillRevision } from '@/api/skill'
import { useSkillVersionText } from '@/i18n/skillVersions'

const props = defineProps<{ catalogId: string; currentRevision: number }>()
const emit = defineEmits<{ inspect: [row: SkillRevision]; changed: [] }>()
const { t } = useI18n()
const text = useSkillVersionText()
const rows = ref<SkillRevision[]>([])
const loading = ref(false), failed = ref(false), hasMore = ref(false), saving = ref(false)
const target = ref<SkillRevision | null>(null)
let request = 0
const operation = (row: SkillRevision) => text(row.operation === 'rollback' ? 'rolledBack' : row.operation === 'update' ? 'updated' : 'initial')

async function load(more = false) {
  const ticket = ++request
  loading.value = true; failed.value = false
  try {
    const result = await listSkillRevisions(props.catalogId, more ? rows.value.at(-1)?.revision : undefined)
    if (ticket !== request) return
    rows.value = more ? [...rows.value, ...result.data] : result.data
    hasMore.value = result.data.length === 100
  } catch { if (ticket === request) failed.value = true }
  finally { if (ticket === request) loading.value = false }
}
async function rollback() {
  if (!target.value || saving.value) return
  saving.value = true
  try {
    await rollbackSkillRevision(props.catalogId, target.value.id, props.currentRevision)
    target.value = null
    MessagePlugin.success(text('rollbackSuccess'))
    emit('changed')
    await load()
  } catch (err: any) { MessagePlugin.error(err?.message || text('rollbackFailed')) }
  finally { saving.value = false }
}
watch(() => props.catalogId, () => { rows.value = []; target.value = null; void load() }, { immediate: true })
</script>

<style scoped lang="less">
.skill-version-history { padding: 16px 20px; overflow-y: auto; min-height: 0; flex: 1; }
.skill-version-history__row { padding: 14px 0; border-bottom: 1px solid var(--td-component-stroke); }
.skill-version-history__heading { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; font-size: var(--app-text-base); }
.skill-version-history__heading > span, .skill-version-history__meta, .skill-version-history__empty { color: var(--td-text-color-secondary); font-size: var(--app-text-sm); }
.skill-version-history__row p { margin: 8px 0; overflow-wrap: anywhere; color: var(--td-text-color-secondary); font-size: var(--app-text-sm); }
.skill-version-history__meta { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.skill-version-history__meta > span { margin-right: auto; }
</style>
