<template>
  <t-dialog :visible="true" :header="copy('title')" :footer="false" :z-index="2600" width="min(720px, 95vw)"
    :close-btn="!importing" :close-on-overlay-click="!importing" :close-on-esc-keydown="!importing" @close="close">
    <div class="skill-import" :aria-busy="loading || importing">
      <p>{{ copy('description') }}</p>
      <template v-if="connectionError">
        <p role="status">{{ copy('authRequired') }}</p>
        <div class="skill-import__actions">
          <span class="skill-import__spacer"></span>
          <t-button variant="outline" @click="close">{{ t('common.cancel') }}</t-button>
          <t-button @click="connect">{{ t('zloopConnection.connect') }}</t-button>
        </div>
      </template>
      <template v-else>
        <p v-if="!loading && !error" class="skill-import__policy">{{ t('zloopConnection.history.connected') }}</p>
        <form class="skill-import__actions" @submit.prevent="search">
          <t-input v-model="keyword" :maxlength="100" :disabled="loading || importing" clearable
            :placeholder="copy('search')" :aria-label="copy('search')" />
          <t-button variant="outline" type="submit" :disabled="loading || importing">{{ t('menu.search') }}</t-button>
        </form>
        <t-loading v-if="loading" size="small" :text="copy('loading')" />
        <p v-else-if="error" role="alert">
          {{ errorText(error) }}
          <t-button variant="text" @click="load(requestedPage)">{{ t('common.retry') }}</t-button>
        </p>
        <div v-else class="skill-import__list">
          <table :aria-label="copy('title')">
            <thead><tr>
              <th scope="col" :aria-label="copy('columnSkill')"></th>
              <th scope="col">{{ copy('columnSkill') }}</th>
              <th scope="col">{{ copy('columnVersion') }}</th>
              <th scope="col">{{ copy('columnStatus') }}</th>
            </tr></thead>
            <tbody>
              <tr v-for="item in items" :key="item.key" :class="{ blocked: status(item) !== 'available', selected: selected.has(item.key) }"
                :aria-disabled="status(item) !== 'available'" @click="toggle(item)">
                <td><input type="checkbox" :aria-label="copy('pick', { name: item.name })"
                  :disabled="disabled(item)" :checked="selected.has(item.key) && status(item) === 'available'"
                  @click.stop @change="toggle(item)" /></td>
                <td>
                  <strong>{{ item.name }}</strong>
                  <small>{{ copy(item.source || 'mine') }}</small>
                  <small v-if="item.description">{{ item.description }}</small>
                </td>
                <td>v{{ item.version }}</td>
                <td>{{ copy(status(item) === 'available' && isReference(item) ? 'addReference' : status(item)) }}</td>
              </tr>
              <tr v-if="items.length === 0"><td colspan="4">{{ copy('empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="!loading && !error && (page > 1 || nextPage)" class="skill-import__actions">
          <t-button size="small" variant="outline" :disabled="page === 1 || importing" @click="load(page - 1)">
            {{ t('zloopConnection.history.previous') }}
          </t-button>
          <span>{{ t('zloopConnection.history.page', { page }) }}</span>
          <t-button size="small" variant="outline" :disabled="!nextPage || importing" @click="load(nextPage)">
            {{ t('zloopConnection.history.next') }}
          </t-button>
        </div>
        <p v-if="results.length" aria-live="polite">{{ copy('summary', totals) }}</p>
        <ul v-if="failures.length" class="skill-import__errors">
          <li v-for="result in failures" :key="result.item.key">{{ result.item.name }}：{{ errorText(result.code) }}</li>
        </ul>
        <div v-if="failures.length" class="skill-import__actions">
          <t-button v-if="failures.some(row => needsConnection(row.code))" variant="outline" :disabled="importing" @click="connect">
            {{ t('zloopConnection.connect') }}
          </t-button>
          <t-button variant="text" :disabled="loading || importing" @click="reload">{{ copy('refreshList') }}</t-button>
        </div>
        <p class="skill-import__policy">{{ copy('policy') }}</p>
        <div class="skill-import__actions">
          <span aria-live="polite">{{ importing ? copy('progress', progress) : copy('count', { count: selected.size, limit }) }}</span>
          <t-button v-if="selected.size && !importing" size="small" variant="text" @click="selected.clear()">
            {{ t('zloopConnection.history.clear') }}
          </t-button>
          <span class="skill-import__spacer"></span>
          <t-button variant="outline" :disabled="importing" @click="close">{{ t('common.cancel') }}</t-button>
          <t-button :loading="importing" :disabled="importing || !selected.size || loading || !!error" @click="run">
            {{ hasSelectedReference ? copy('confirmSelection') : t('zloopConnection.history.confirm') }}
          </t-button>
        </div>
      </template>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { importZloopSkill, listZloopSkills, type ZloopSkillItem } from '@/api/zloop'
import { toolboxLocation } from '@/config/toolbox'

const emit = defineEmits<{ close: []; imported: [] }>()
const { t } = useI18n()
const router = useRouter()
const copy = (key: string, values: Record<string, string | number> = {}) => t(`zloopConnection.skillImport.${key}`, values)
const limit = 10
const lifecycle = new AbortController()
const items = ref<ZloopSkillItem[]>([])
const selected = ref(new Map<string, ZloopSkillItem>())
const settled = ref(new Map<string, ZloopSkillItem['status']>())
const keyword = ref('')
const filter = ref('')
const page = ref(1)
const requestedPage = ref(1)
const nextPage = ref(0)
const loading = ref(false)
const importing = ref(false)
const error = ref('')
const progress = ref({ current: 0, total: 0 })
const results = ref<Array<{ item: ZloopSkillItem; state: 'success' | 'skipped' | 'failed'; code?: string }>>([])
const failures = computed(() => results.value.filter(result => result.state === 'failed'))
const totals = computed(() => ({
  success: results.value.filter(result => result.state === 'success').length,
  skipped: results.value.filter(result => result.state === 'skipped').length,
  failed: failures.value.length,
}))

const status = (item: ZloopSkillItem) => settled.value.get(item.key) ?? item.status
const isReference = (item: ZloopSkillItem) => item.source === 'shared' || item.source === 'plaza'
const hasSelectedReference = computed(() => [...selected.value.values()].some(isReference))
const disabled = (item: ZloopSkillItem) => importing.value || status(item) !== 'available' || !item.handle
  || (!selected.value.has(item.key) && selected.value.size >= limit)
const needsConnection = (code?: string) => ['AUTH_REQUIRED', 'REAUTH_REQUIRED', 'IDENTITY_MISMATCH', 'STALE_BINDING', 'BINDING_REVOKED']
  .includes(code ?? '')
const connectionError = computed(() => needsConnection(error.value))
const codeOf = (cause: unknown) => (cause as { error?: { code?: string } } | undefined)?.error?.code || 'IMPORT_FAILED'

function errorText(code = 'IMPORT_FAILED') {
  if (needsConnection(code)) return copy('authRequired')
  if (code === 'INVALID_HANDLE') return copy('expired')
  if (code === 'SKILL_NAME_CONFLICT') return copy('conflict')
  if (code === 'SKILL_FORBIDDEN') return copy('skillForbidden')
  if (code === 'SKILL_BUNDLE_INVALID') return copy('bundleInvalid')
  if (code === 'SKILL_IMPORT_UNAVAILABLE' || code === 'WORKSPACE_DISABLED') return copy('unavailable')
  return copy('error', { code })
}

function toggle(item: ZloopSkillItem) {
  if (disabled(item)) return
  if (!selected.value.delete(item.key)) selected.value.set(item.key, item)
}

async function load(targetPage: number) {
  if (loading.value || importing.value) return
  loading.value = true
  requestedPage.value = targetPage
  error.value = ''
  try {
    const reply = await listZloopSkills(targetPage, filter.value, lifecycle.signal)
    if (lifecycle.signal.aborted) return
    if (!reply.data || !Array.isArray(reply.data.items)) throw reply
    items.value = reply.data.items
    page.value = targetPage
    nextPage.value = reply.data.next_page
    for (const item of items.value) {
      settled.value.delete(item.key)
      const picked = selected.value.get(item.key)
      if (picked && (item.status !== 'available' || !item.handle || item.version !== picked.version)) {
        selected.value.delete(item.key)
      }
    }
  } catch (cause) {
    if (!lifecycle.signal.aborted) error.value = codeOf(cause)
  } finally {
    loading.value = false
  }
}

function search() {
  filter.value = keyword.value.trim()
  void load(1)
}

function reload() {
  selected.value.clear()
  settled.value.clear()
  results.value = []
  search()
}

async function run() {
  if (loading.value || importing.value || error.value || !selected.value.size) return
  const queue = [...selected.value.values()]
  importing.value = true
  results.value = []
  progress.value = { current: 0, total: queue.length }
  try {
    let bindingError = ''
    for (const item of queue) {
      if (lifecycle.signal.aborted) return
      progress.value.current++
      try {
        if (bindingError || !item.handle) throw { error: { code: bindingError || 'INVALID_HANDLE' } }
        const reply = await importZloopSkill(item.handle, lifecycle.signal)
        if (lifecycle.signal.aborted) return
        const state = reply.data?.status
        if (state !== 'success' && state !== 'skipped') throw reply
        settled.value.set(item.key, 'imported')
        selected.value.delete(item.key)
        results.value.push({ item, state })
      } catch (cause) {
        if (lifecycle.signal.aborted) return
        const code = codeOf(cause)
        if (needsConnection(code)) bindingError = code
        if (code === 'SKILL_NAME_CONFLICT') settled.value.set(item.key, 'name_conflict')
        if (['INVALID_HANDLE', 'SKILL_NAME_CONFLICT', 'SKILL_BUNDLE_INVALID', 'SKILL_FORBIDDEN'].includes(code)) {
          selected.value.delete(item.key)
        }
        results.value.push({ item, state: 'failed', code })
      }
    }
    if (totals.value.success || totals.value.skipped) emit('imported')
    if (!failures.value.length) {
      MessagePlugin.success(copy('summary', totals.value))
      emit('close')
    }
  } finally {
    importing.value = false
  }
}

function close() { if (!importing.value) emit('close') }
function connect() { void router.push(toolboxLocation('zloop')); close() }
onMounted(() => { void load(1) })
onBeforeUnmount(() => lifecycle.abort())
</script>

<style scoped>
.skill-import { display: grid; gap: 12px; }
.skill-import p { margin: 0; }
.skill-import__actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.skill-import__actions :deep(.t-input__wrap) { flex: 1 1 220px; }
.skill-import__spacer { flex: 1; }
.skill-import__list { max-height: min(360px, 46vh); overflow: auto; border: 1px solid var(--td-component-stroke); border-radius: var(--td-radius-default); }
.skill-import table { width: 100%; border-collapse: collapse; text-align: left; }
.skill-import th, .skill-import td { padding: 8px; border-bottom: 1px solid var(--td-component-stroke); }
.skill-import :is(th, td):nth-last-child(-n+2) { white-space: nowrap; }
.skill-import tr:last-child td { border-bottom: 0; }
.skill-import th { background: var(--td-bg-color-secondarycontainer); }
.skill-import tr:not(.blocked) input { accent-color: var(--td-brand-color); }
.skill-import tr:not(.blocked):has(input:enabled) { cursor: pointer; }
.skill-import tr.selected { background: var(--td-brand-color-light); }
.skill-import tr.blocked { background: var(--td-bg-color-secondarycontainer); color: var(--td-text-color-disabled); cursor: not-allowed; }
.skill-import small { display: block; font-size: var(--app-text-xs); overflow-wrap: anywhere; }
.skill-import strong { overflow-wrap: anywhere; }
.skill-import__policy { color: var(--td-text-color-secondary); font-size: var(--app-text-sm); }
.skill-import__errors { margin: 0; padding-left: 20px; color: var(--td-error-color); }
</style>
