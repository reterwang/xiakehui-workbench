<template>
  <main class="eval-workspace">
    <header class="eval-topbar">
      <div class="eval-topbar__left">
        <h1 class="eval-topbar__title">{{ $t('aiEvaluation.title') }}</h1>
        <span class="eval-topbar__divider" aria-hidden="true" />
        <nav class="eval-nav" :aria-label="t('aiEvaluation.navAria')">
          <button
            v-for="item in navItems"
            :key="item.value"
            type="button"
            class="eval-nav__item"
            :class="{ 'is-active': activeTab === item.value }"
            @click="onTabChange(item.value)"
          >
            {{ item.label }}
            <span v-if="item.count !== undefined" class="eval-nav__count">{{ item.count }}</span>
          </button>
        </nav>
      </div>

      <div class="eval-topbar__right">
        <a
          v-if="capabilities.langfuse_enabled && capabilities.langfuse_ui_base_url"
          class="eval-conn is-live"
          :href="capabilities.langfuse_ui_base_url"
          target="_blank"
          rel="noopener noreferrer"
        >
          <span class="eval-conn__dot" aria-hidden="true" />
          <span>{{ t('aiEvaluation.langfuseConnected') }}</span>
          <span class="eval-conn__arrow" aria-hidden="true">↗</span>
        </a>
        <span v-else class="eval-conn">
          <span class="eval-conn__dot" aria-hidden="true" />
          <span>{{ t('aiEvaluation.localMode') }}</span>
        </span>
      </div>
    </header>

    <section class="eval-body">
      <PlaygroundTab
        v-if="activeTab === 'playground'"
        :agents="agents"
        :chat-models="chatModels"
        :knowledge-bases="knowledgeBases"
        :mcp-endpoints="mcpEndpoints"
        :can-view-mcp-replay="canViewMcpReplay"
        :default-chat-model-id="defaultChatModelId"
        :datasets="datasets"
        :preset-tags="capabilities.attribution_tags"
        :can-edit="canEdit"
        @refresh-datasets="loadDatasets"
        @refresh-runs="() => loadRuns(runsPage, runsPageSize, runsTypeFilter, runsKeyword)"
      />
      <DatasetsTab
        v-else-if="activeTab === 'datasets'"
        :datasets="datasets"
        :agents="agents"
        :chat-models="chatModels"
        :knowledge-bases="knowledgeBases"
        :default-chat-model-id="defaultChatModelId"
        :can-edit="canEdit"
        @refresh="loadDatasets"
        @batch-started="onBatchStarted"
      />
      <RunsTab
        v-else
        :runs="runs"
        :total="runsTotal"
        :page="runsPage"
        :page-size="runsPageSize"
        :run-type="runsTypeFilter"
        :keyword="runsKeyword"
        :datasets="datasets"
        :chat-models="chatModels"
        :default-chat-model-id="defaultChatModelId"
        :preset-tags="capabilities.attribution_tags"
        :can-edit="canEdit"
        :can-view-mcp-capture="canViewMcpReplay"
        :focus-run-id="focusRunId"
        @refresh="() => loadRuns(runsPage, runsPageSize, runsTypeFilter, runsKeyword)"
        @page-change="onRunsPageChange"
        @type-change="onRunsTypeChange"
        @keyword-change="onRunsKeywordChange"
      />
    </section>
  </main>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { listAgents } from '@/api/agent'
import { listKnowledgeBases } from '@/api/knowledge-base'
import { listMcpEndpoints } from '@/api/mcp-endpoint'
import { listModels } from '@/api/model'
import {
  getEvalCapabilities,
  listEvalDatasets,
  listEvalRuns,
  type AIEvalCapabilities,
  type AIEvalDataset,
  type AIEvalRun,
} from '@/api/aiEvaluation'
import { useAuthStore } from '@/stores/auth'
import PlaygroundTab from './PlaygroundTab.vue'
import DatasetsTab from './DatasetsTab.vue'
import RunsTab from './RunsTab.vue'
import './eval-theme.less'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const activeTab = ref<'playground' | 'datasets' | 'runs'>('playground')
const focusRunId = ref('')
const capabilities = ref<AIEvalCapabilities>({
  langfuse_enabled: false,
  attribution_tags: [],
})
const agents = ref<Array<{ id: string; name: string; config?: { agent_mode?: string } }>>([])
const knowledgeBases = ref<Array<{ id: string; name: string }>>([])
const mcpEndpoints = ref<Array<{ id: string; name: string }>>([])
const chatModels = ref<Array<{ id: string; name: string; is_default?: boolean }>>([])
const defaultChatModelId = computed(() => {
  const def = chatModels.value.find((m) => m.is_default)
  return def?.id || chatModels.value[0]?.id || ''
})
const datasets = ref<AIEvalDataset[]>([])
const runs = ref<AIEvalRun[]>([])
const runsTotal = ref(0)
const runsPage = ref(1)
const runsPageSize = ref(10)
const runsTypeFilter = ref('')
const runsKeyword = ref('')

const canEdit = computed(() => authStore.hasRole('contributor'))
const canViewMcpReplay = computed(() => authStore.hasRole('admin'))

const navItems = computed(() => [
  { value: 'playground' as const, label: t('aiEvaluation.navPlayground') },
  { value: 'runs' as const, label: t('aiEvaluation.navRuns'), count: runsTotal.value || runs.value.length || undefined },
  { value: 'datasets' as const, label: t('aiEvaluation.navDatasets'), count: datasets.value.length || undefined },
])

let datasetsRequestSeq = 0
let datasetsAbortController: AbortController | null = null
let runsRequestSeq = 0
let runsAbortController: AbortController | null = null
let initialMounted = false

function syncTabFromRoute(paramTab: unknown, queryRunId: unknown) {
  if (typeof queryRunId === 'string' && queryRunId.trim()) {
    focusRunId.value = queryRunId.trim()
    activeTab.value = 'runs'
    return
  }
  focusRunId.value = ''
  if (paramTab === 'datasets' || paramTab === 'runs' || paramTab === 'playground') {
    activeTab.value = paramTab
  } else {
    activeTab.value = 'playground'
  }
}

watch(
  () => [route.params.tab, route.query.runId] as const,
  ([paramTab, queryRunId]) => {
    const prevTab = activeTab.value
    syncTabFromRoute(paramTab, queryRunId)
    if (!initialMounted) return
    if (activeTab.value === 'datasets' && prevTab !== 'datasets') void loadDatasets()
    if (activeTab.value === 'runs' && prevTab !== 'runs') void loadRuns(runsPage.value, runsPageSize.value, runsTypeFilter.value, runsKeyword.value)
  },
  { immediate: true },
)

function onTabChange(tab: 'playground' | 'datasets' | 'runs') {
  activeTab.value = tab
  focusRunId.value = ''
  // Drop one-shot replay/agent query params so switching tabs never re-triggers replay writes.
  void router.replace({ path: `/platform/evaluation/${tab}` })
  if (tab === 'datasets') void loadDatasets()
  if (tab === 'runs') void loadRuns(runsPage.value, runsPageSize.value, runsTypeFilter.value, runsKeyword.value)
}

async function loadDatasets() {
  datasetsAbortController?.abort()
  const controller = new AbortController()
  datasetsAbortController = controller
  const reqSeq = ++datasetsRequestSeq
  try {
    const items = await listEvalDatasets(controller.signal)
    if (reqSeq !== datasetsRequestSeq) return
    datasets.value = items
  } catch (err) {
    if (controller.signal.aborted || reqSeq !== datasetsRequestSeq) return
    if ((err as { name?: string })?.name === 'CanceledError') return
    datasets.value = []
  }
}

async function loadRuns(
  page = 1,
  pageSize = runsPageSize.value,
  runType = runsTypeFilter.value,
  keyword = runsKeyword.value,
) {
  runsAbortController?.abort()
  const controller = new AbortController()
  runsAbortController = controller
  const reqSeq = ++runsRequestSeq
  runsPage.value = page
  runsPageSize.value = pageSize
  runsTypeFilter.value = runType
  runsKeyword.value = keyword
  const trimmedKeyword = keyword.trim()
  try {
    const res = await listEvalRuns(
      {
        run_type: runType || undefined,
        keyword: trimmedKeyword || undefined,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      },
      controller.signal,
    )
    if (reqSeq !== runsRequestSeq) return
    const items = res.items || []
    const total = res.total ?? items.length
    if (items.length === 0 && page > 1 && total > 0) {
      const lastValidPage = Math.max(1, Math.ceil(total / pageSize))
      if (lastValidPage < page) {
        void loadRuns(lastValidPage, pageSize, runType, keyword)
        return
      }
    }
    runs.value = items
    runsTotal.value = total
  } catch (err) {
    if (controller.signal.aborted || reqSeq !== runsRequestSeq) return
    if ((err as { name?: string })?.name === 'CanceledError') return
    runs.value = []
    runsTotal.value = 0
  }
}

function onRunsPageChange(page: number, pageSize: number) {
  void loadRuns(page, pageSize, runsTypeFilter.value, runsKeyword.value)
}

function onRunsTypeChange(runType: string) {
  void loadRuns(1, runsPageSize.value, runType, runsKeyword.value)
}

function onRunsKeywordChange(keyword: string) {
  void loadRuns(1, runsPageSize.value, runsTypeFilter.value, keyword)
}

function onBatchStarted(run: AIEvalRun) {
  focusRunId.value = run.id
  activeTab.value = 'runs'
  void loadRuns(1, runsPageSize.value, '', '')
  void router.replace({ path: '/platform/evaluation/runs', query: { runId: run.id } })
}

onBeforeUnmount(() => {
  datasetsRequestSeq++
  runsRequestSeq++
  datasetsAbortController?.abort()
  runsAbortController?.abort()
})

onMounted(async () => {
  initialMounted = true

  try {
    capabilities.value = await getEvalCapabilities()
  } catch {
    // Keep defaults when capabilities endpoint fails.
  }

  try {
    const agentRes = await listAgents()
    const list = (agentRes as { data?: Array<{ id: string; name: string; config?: { agent_mode?: string } }> })?.data || []
    agents.value = Array.isArray(list) ? list : []
  } catch {
    agents.value = []
  }

  try {
    const models = await listModels('KnowledgeQA')
    const mapped = (models || [])
      .filter((m) => !!m.id)
      .map((m) => ({
        id: m.id!,
        name: m.name || m.id!,
        is_default: Boolean(m.is_default),
      }))
    mapped.sort((a, b) => Number(b.is_default) - Number(a.is_default))
    chatModels.value = mapped
  } catch {
    chatModels.value = []
  }

  try {
    const kbRes = await listKnowledgeBases()
    const rawList = (kbRes as { data?: Array<{ id?: string; name?: string }> })?.data || []
    knowledgeBases.value = Array.isArray(rawList)
      ? rawList.filter((k) => !!k.id).map((k) => ({ id: k.id!, name: k.name || k.id! }))
      : []
  } catch {
    knowledgeBases.value = []
  }

  const extraLoads: Array<Promise<unknown>> = [loadDatasets(), loadRuns(1, runsPageSize.value)]
  if (canViewMcpReplay.value) {
    extraLoads.push(
      listMcpEndpoints()
        .then((res) => {
          const list = res?.data || []
          mcpEndpoints.value = Array.isArray(list)
            ? list.filter((ep) => !!ep.id).map((ep) => ({ id: ep.id, name: ep.name || ep.id }))
            : []
        })
        .catch(() => {
          mcpEndpoints.value = []
        }),
    )
  }
  await Promise.all(extraLoads)
})
</script>

<style scoped lang="less">
.eval-workspace {
  flex: 1;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--eval-canvas);
  color: var(--td-text-color-primary);
}

.eval-topbar {
  height: 56px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-4);
  padding: 0 var(--app-space-6);
  background: var(--eval-surface);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-topbar__left {
  display: flex;
  align-items: center;
  gap: var(--app-space-5);
  min-width: 0;
  height: 100%;
}

.eval-topbar__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 600;
  letter-spacing: -0.02em;
  line-height: 1;
  white-space: nowrap;
  color: var(--td-text-color-primary);
}

.eval-topbar__divider {
  width: 1px;
  height: 18px;
  flex-shrink: 0;
  background: var(--eval-hairline-strong);
}

.eval-nav {
  display: flex;
  align-items: stretch;
  gap: var(--app-space-5);
  height: 100%;
}

.eval-nav__item {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: 0 var(--app-space-1);
  border: 0;
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-base);
  font-weight: 400;
  white-space: nowrap;
  cursor: pointer;
  transition: color var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-text-color-primary);
  }

  &.is-active {
    color: var(--td-text-color-primary);
    font-weight: 500;

    &::after {
      content: '';
      position: absolute;
      left: 0;
      right: 0;
      bottom: 0;
      height: 2px;
      background: var(--td-text-color-primary);
      border-radius: var(--app-radius-pill);
    }

    .eval-nav__count {
      color: var(--td-text-color-primary);
      border-color: var(--eval-hairline-strong);
    }
  }
}

.eval-nav__count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 20px;
  height: 18px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  line-height: 1;
  color: var(--td-text-color-placeholder);
  transition: color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;
}

.eval-topbar__right {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.eval-conn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 28px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-pill);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  text-decoration: none;
  white-space: nowrap;
  transition: border-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease, background-color var(--app-motion-fast) ease;

  &.is-live {
    color: var(--td-text-color-secondary);

    &:hover {
      color: var(--td-text-color-primary);
      border-color: var(--eval-hairline-strong);
      background: var(--eval-surface-hover);
    }

    .eval-conn__dot {
      background: var(--td-success-color);
      box-shadow: 0 0 0 3px color-mix(in srgb, var(--td-success-color) 18%, transparent);
    }
  }
}

.eval-conn__arrow {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-conn__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--td-gray-color-5);
}

.eval-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
</style>
