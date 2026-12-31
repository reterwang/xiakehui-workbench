<template>
  <div class="eval-pg">
    <aside class="eval-pg__controls">
      <div class="eval-pg__controls-head">
        <div class="eval-seg" role="tablist" :aria-label="t('aiEvaluation.playground.modeAria')">
          <button
            type="button"
            class="eval-seg__btn"
            :class="{ 'is-active': mode === 'single' }"
            @click="mode = 'single'"
          >
            {{ t('aiEvaluation.playground.singleMode') }}
          </button>
          <button
            type="button"
            class="eval-seg__btn"
            :class="{ 'is-active': mode === 'replay' }"
            @click="mode = 'replay'"
          >
            {{ t('aiEvaluation.playground.replayMode') }}
          </button>
        </div>
      </div>

      <div class="eval-pg__controls-body">
        <template v-if="mode === 'single'">
          <div class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.agent') }}</label>
            <t-select v-model="selectedAgentId" :placeholder="t('aiEvaluation.playground.selectAgent')" filterable>
              <t-option
                v-for="ag in agents"
                :key="ag.id"
                :value="ag.id"
                :label="ag.name"
              >
                <span class="eval-opt">
                  <span>{{ ag.name }}</span>
                  <span class="eval-opt__mode">{{ ag.config?.agent_mode || 'smart-reasoning' }}</span>
                </span>
              </t-option>
            </t-select>
          </div>

          <div class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.chatModel') }}</label>
            <t-select v-model="overrideModelId" :placeholder="t('aiEvaluation.playground.overrideModelPlaceholder')" clearable filterable>
              <t-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="formatModelLabel(m)" />
            </t-select>
          </div>

          <div v-if="knowledgeBases?.length" class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.overrideKb') }}</label>
            <t-select v-model="overrideKbIds" multiple clearable filterable :placeholder="t('aiEvaluation.playground.overrideKbPlaceholder')">
              <t-option v-for="kb in knowledgeBases" :key="kb.id" :value="kb.id" :label="kb.name" />
            </t-select>
          </div>

          <div class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.query') }}</label>
            <t-textarea
              v-model="query"
              :autosize="{ minRows: 3, maxRows: 7 }"
              :placeholder="t('aiEvaluation.playground.queryPlaceholder')"
            />
          </div>

          <div class="eval-fold" :class="{ 'is-open': showGroundTruth }">
            <button
              type="button"
              class="eval-fold__trigger"
              :aria-expanded="showGroundTruth"
              @click="showGroundTruth = !showGroundTruth"
            >
              <t-icon :name="showGroundTruth ? 'chevron-down' : 'chevron-right'" size="15px" />
              <span>{{ t('aiEvaluation.playground.groundTruth') }}</span>
              <span v-if="hasGroundTruth" class="eval-fold__badge" aria-hidden="true" />
              <span class="eval-fold__hint">{{ t('aiEvaluation.playground.groundTruthHint') }}</span>
            </button>
            <div v-if="showGroundTruth" class="eval-fold__body">
              <div class="eval-field">
                <label class="eval-field__label">{{ t('aiEvaluation.playground.expectedAnswer') }}</label>
                <t-textarea
                  v-model="expectedAnswer"
                  :autosize="{ minRows: 2, maxRows: 4 }"
                  :placeholder="t('aiEvaluation.playground.expectedAnswerPlaceholder')"
                />
              </div>
              <div class="eval-field">
                <label class="eval-field__label">{{ t('aiEvaluation.playground.expectedSources') }}</label>
                <t-input v-model="expectedSourcesText" :placeholder="t('aiEvaluation.playground.expectedSourcesPlaceholder')" />
              </div>
              <div class="eval-field">
                <label class="eval-field__label">{{ t('aiEvaluation.playground.expectedTools') }}</label>
                <t-input v-model="expectedToolsText" :placeholder="t('aiEvaluation.playground.expectedToolsPlaceholder')" />
              </div>
            </div>
          </div>

          <div class="eval-judge-box">
            <div class="eval-switch-row">
              <span>{{ t('aiEvaluation.playground.aiJudge') }}</span>
              <t-switch v-model="judgeEnabled" size="small" />
            </div>
            <div v-if="judgeEnabled" class="eval-field">
              <label class="eval-field__label">{{ t('aiEvaluation.playground.judgeModel') }}</label>
              <t-select v-model="judgeModelId" :placeholder="t('aiEvaluation.playground.defaultChatModel')" clearable filterable>
                <t-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="formatModelLabel(m)" />
              </t-select>
            </div>
          </div>
        </template>

        <template v-else>
          <div v-if="canViewMcpReplay" class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.replaySource') }}</label>
            <div class="eval-seg" role="tablist" :aria-label="t('aiEvaluation.playground.replaySource')">
              <button
                type="button"
                class="eval-seg__btn"
                :class="{ 'is-active': replaySource === 'web' }"
                @click="onSelectReplaySource('web')"
              >
                {{ t('aiEvaluation.playground.replaySourceWeb') }}
              </button>
              <button
                type="button"
                class="eval-seg__btn"
                :class="{ 'is-active': replaySource === 'mcp' }"
                @click="onSelectReplaySource('mcp')"
              >
                {{ t('aiEvaluation.playground.replaySourceMcp') }}
              </button>
            </div>
          </div>

          <div v-if="canViewMcpReplay && replaySource === 'mcp'" class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.mcpEndpoint') }}</label>
            <t-select
              v-model="replayEndpointId"
              :placeholder="t('aiEvaluation.playground.allMcpEndpoints')"
              filterable
              clearable
              @change="onSelectReplayEndpoint"
            >
              <t-option v-for="ep in mcpEndpoints || []" :key="ep.id" :value="ep.id" :label="ep.name" />
            </t-select>
          </div>

          <div class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.recentSession') }}</label>
            <t-select
              v-model="replaySessionId"
              :placeholder="replaySource === 'mcp' && !recentSessions.length && !loadingSessions
                ? t('aiEvaluation.playground.emptySessionsMcp')
                : t('aiEvaluation.playground.selectSessionPlaceholder')"
              filterable
              clearable
              :loading="loadingSessions"
              @change="onSelectReplaySession"
            >
              <t-option v-for="s in recentSessions" :key="s.id" :value="s.id" :label="s.title || s.id" />
            </t-select>
          </div>

          <div class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.assistantReply') }}</label>
            <t-select
              v-model="replayMessageId"
              :placeholder="t('aiEvaluation.playground.selectReplyPlaceholder')"
              filterable
              clearable
              :loading="loadingMessages"
              :disabled="!replaySessionId"
            >
              <t-option
                v-for="m in assistantMessages"
                :key="m.id"
                :value="m.id"
                :label="m.label"
              />
            </t-select>
          </div>

          <div class="eval-fold" :class="{ 'is-open': showManualReplayIds }">
            <button
              type="button"
              class="eval-fold__trigger"
              :aria-expanded="showManualReplayIds"
              @click="showManualReplayIds = !showManualReplayIds"
            >
              <t-icon :name="showManualReplayIds ? 'chevron-down' : 'chevron-right'" size="15px" />
              <span>{{ t('aiEvaluation.playground.manualIds') }}</span>
            </button>
            <div v-if="showManualReplayIds" class="eval-fold__body">
              <div class="eval-field">
                <label class="eval-field__label">{{ t('aiEvaluation.playground.sessionId') }}</label>
                <t-input v-model="replaySessionId" :placeholder="t('aiEvaluation.playground.sessionIdPlaceholder')" />
              </div>
              <div class="eval-field">
                <label class="eval-field__label">{{ t('aiEvaluation.playground.messageId') }}</label>
                <t-input v-model="replayMessageId" :placeholder="t('aiEvaluation.playground.messageIdPlaceholder')" />
              </div>
            </div>
          </div>

          <div class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.replayOverrideAgent') }}</label>
            <t-select v-model="replayOverrideAgentId" :placeholder="t('aiEvaluation.playground.replayOverrideAgentPlaceholder')" clearable filterable>
              <t-option v-for="ag in agents" :key="ag.id" :value="ag.id" :label="ag.name" />
            </t-select>
          </div>

          <div v-if="knowledgeBases?.length" class="eval-field">
            <label class="eval-field__label">{{ t('aiEvaluation.playground.replayOverrideKb') }}</label>
            <t-select v-model="replayOverrideKbIds" multiple clearable filterable :placeholder="t('aiEvaluation.playground.replayOverrideKbPlaceholder')">
              <t-option v-for="kb in knowledgeBases" :key="kb.id" :value="kb.id" :label="kb.name" />
            </t-select>
          </div>

          <div class="eval-judge-box">
            <div class="eval-switch-row">
              <span>{{ t('aiEvaluation.playground.aiJudge') }}</span>
              <t-switch v-model="replayJudgeEnabled" size="small" />
            </div>
            <div v-if="replayJudgeEnabled" class="eval-field">
              <label class="eval-field__label">{{ t('aiEvaluation.playground.judgeModel') }}</label>
              <t-select v-model="judgeModelId" :placeholder="t('aiEvaluation.playground.defaultChatModel')" clearable filterable>
                <t-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="formatModelLabel(m)" />
              </t-select>
            </div>
          </div>
        </template>
      </div>

      <div class="eval-pg__controls-footer">
        <div v-if="mode === 'single'" class="eval-pg__actions">
          <t-button
            theme="primary"
            block
            :loading="running"
            :disabled="!canEdit"
            @click="handleRunSingle"
          >
            {{ running ? t('aiEvaluation.playground.running') : t('aiEvaluation.playground.runEval') }}
          </t-button>
          <t-button v-if="running" variant="outline" @click="stopRun">{{ t('aiEvaluation.playground.stop') }}</t-button>
        </div>
        <div v-else class="eval-pg__actions eval-pg__actions--stack">
          <t-button theme="primary" block :loading="running" :disabled="!canEdit" @click="handleReplay(false)">
            {{ t('aiEvaluation.playground.loadHistorySummary') }}
          </t-button>
          <t-button variant="outline" block :loading="running" :disabled="!canEdit" @click="handleReplay(true)">
            {{ t('aiEvaluation.playground.rerunFullDiagnosis') }}
          </t-button>
        </div>
      </div>
    </aside>

    <section class="eval-pg__stage">
      <div class="eval-stage-card" :class="{ 'is-empty': !running && !currentResult }">
        <header class="eval-stage-card__header">
          <div class="eval-stage-card__title-group">
            <div class="eval-stage-card__kicker">
              <span
                class="eval-stage-card__dot"
                :class="{
                  'is-running': running,
                  'is-done': !running && currentResult && currentResult.status !== 'failed',
                  'is-failed': !running && currentResult?.status === 'failed',
                }"
              />
              <span class="eval-stage-card__status-text">
                {{
                  running
                    ? t('aiEvaluation.playground.liveExecuting')
                    : currentResult
                      ? t('aiEvaluation.playground.diagnosisResult')
                      : t('aiEvaluation.playground.traceDiagnosis')
                }}
              </span>
              <template v-if="activeStageSubtitle">
                <span class="eval-stage-card__sep">/</span>
                <span class="eval-stage-card__query" :title="activeStageSubtitle">{{ activeStageSubtitle }}</span>
              </template>
            </div>
          </div>
          <div class="eval-stage-card__meta">
            <span v-if="running" class="eval-stage-card__pill">{{ liveSpans.length }} spans</span>
            <span v-else-if="currentResult" class="eval-stage-card__pill" :class="{ 'is-warn': currentResult.trace_completeness !== 'full' }">
              {{
                currentResult.trace_completeness === 'full'
                  ? t('aiEvaluation.playground.fullTrace')
                  : t('aiEvaluation.playground.historySummary')
              }}
            </span>
          </div>
        </header>

        <div class="eval-stage-card__body" :class="{ 'is-empty': !running && !currentResult }">
          <div v-if="running" class="eval-live">
            <div class="eval-live__head">
              <t-loading size="small" />
              <span class="eval-live__title">{{ t('aiEvaluation.playground.capturingSpans') }}</span>
              <span class="eval-live__count">{{ liveSpans.length }} spans</span>
            </div>
            <div v-if="liveSpans.length" class="eval-live__terminal">
              <div v-for="(sp, idx) in liveSpans.slice(-10)" :key="`${sp.span_id}-${idx}`" class="eval-live__row">
                <span class="eval-live__idx">{{ String(idx + 1).padStart(2, '0') }}</span>
                <span class="eval-live__dot" :class="{ 'is-llm': sp.obs_type === 'generation' }" />
                <span class="eval-live__name">{{ sp.name }}</span>
                <span class="eval-live__dur">{{ formatDuration(sp.duration_ms) }}</span>
              </div>
            </div>
            <div v-if="liveAnswer" class="eval-live__answer-card">
              <div class="eval-live__answer-head">OUTPUT STREAM</div>
              <pre class="eval-live__answer">{{ liveAnswer }}</pre>
            </div>
          </div>

          <EvalTraceInspector
            v-if="currentResult"
            :result="currentResult"
            :preset-tags="presetTags"
            :chat-models="chatModels"
            :default-chat-model-id="defaultChatModelId"
            :can-edit="canEdit"
            :show-save-case="datasets.length > 0"
            @updated="(r) => { currentResult = r }"
            @rerun="handleRerunFromResult"
            @save-case="openSaveCaseModal"
          />

          <div v-else-if="!running" class="eval-stage-empty">
            <div class="eval-stage-empty__icon" aria-hidden="true">
              <t-icon name="chart-analytics" size="22px" />
            </div>
            <div class="eval-stage-empty__title">{{ t('aiEvaluation.playground.readyTitle') }}</div>
            <div class="eval-stage-empty__grid">
              <div class="eval-stage-empty__step">
                <span class="eval-stage-empty__num">01</span>
                <span class="eval-stage-empty__text">{{ t('aiEvaluation.playground.readyStep1') }}</span>
              </div>
              <div class="eval-stage-empty__step">
                <span class="eval-stage-empty__num">02</span>
                <span class="eval-stage-empty__text">{{ t('aiEvaluation.playground.readyStep2') }}</span>
              </div>
              <div class="eval-stage-empty__step">
                <span class="eval-stage-empty__num">03</span>
                <span class="eval-stage-empty__text">{{ t('aiEvaluation.playground.readyStep3') }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <t-dialog v-model:visible="saveCaseVisible" attach="body" placement="center" :header="t('aiEvaluation.playground.saveAsCase')" @confirm="confirmSaveCase">
      <div class="eval-field">
        <label class="eval-field__label">{{ t('aiEvaluation.playground.targetDataset') }}</label>
        <t-select v-model="saveTargetDatasetId" :placeholder="t('aiEvaluation.playground.selectDatasetPlaceholder')">
          <t-option v-for="ds in datasets" :key="ds.id" :value="ds.id" :label="`${ds.name} (${ds.case_count})`" />
        </t-select>
      </div>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  createEvalCase,
  listEvalReplayMessages,
  listEvalReplaySessions,
  replayEvalMessage,
  runEvalPlaygroundStream,
  type AIEvalDataset,
  type AIEvalResult,
  type RecordedSpan,
} from '@/api/aiEvaluation'
import { MessagePlugin } from 'tdesign-vue-next'
import { formatDuration, splitListField } from './evalUtils'
import EvalTraceInspector from './components/EvalTraceInspector.vue'

const props = defineProps<{
  agents: Array<{ id: string; name: string; config?: { agent_mode?: string } }>
  chatModels: Array<{ id: string; name: string; is_default?: boolean }>
  knowledgeBases?: Array<{ id: string; name: string }>
  mcpEndpoints?: Array<{ id: string; name: string }>
  canViewMcpReplay?: boolean
  defaultChatModelId?: string
  datasets: AIEvalDataset[]
  presetTags: string[]
  canEdit: boolean
}>()

const emit = defineEmits<{
  (e: 'refresh-datasets'): void
  (e: 'refresh-runs'): void
}>()

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

function formatModelLabel(m: { name: string; is_default?: boolean }) {
  return m.is_default ? `${m.name}${t('aiEvaluation.defaultSuffix')}` : m.name
}

const mode = ref<'single' | 'replay'>('single')
const selectedAgentId = ref('')
const overrideModelId = ref('')
const overrideKbIds = ref<string[]>([])
const query = ref('')
const showGroundTruth = ref(false)
const expectedAnswer = ref('')
const expectedSourcesText = ref('')
const expectedToolsText = ref('')
const judgeEnabled = ref(true)
const replayJudgeEnabled = ref(false)
const judgeModelId = ref('')

const replaySource = ref<'web' | 'mcp'>('web')
const replayEndpointId = ref('')
const replaySessionId = ref('')
const replayMessageId = ref('')
const replayOverrideAgentId = ref('')
const replayOverrideKbIds = ref<string[]>([])
const showManualReplayIds = ref(false)
const recentSessions = ref<Array<{ id: string; title: string }>>([])
const assistantMessages = ref<Array<{ id: string; label: string }>>([])
const loadingSessions = ref(false)
const loadingMessages = ref(false)
const lastAutoReplayedKey = ref('')

const running = ref(false)
const liveSpans = ref<RecordedSpan[]>([])
const liveAnswer = ref('')
const currentResult = ref<AIEvalResult | null>(null)
let abortController: AbortController | null = null
let sessionsRequestSeq = 0
let messagesRequestSeq = 0
let replayRequestSeq = 0

const saveCaseVisible = ref(false)
const saveTargetDatasetId = ref('')

const activeStageSubtitle = computed(() => {
  if (currentResult.value?.query) return currentResult.value.query
  if (running.value && query.value.trim()) return query.value.trim()
  return ''
})

const hasGroundTruth = computed(() =>
  Boolean(expectedAnswer.value.trim() || expectedSourcesText.value.trim() || expectedToolsText.value.trim()),
)

watch(
  () => props.agents,
  (list) => {
    if (!selectedAgentId.value && list.length) {
      selectedAgentId.value = list[0].id
    }
  },
  { immediate: true },
)

watch(
  () => props.defaultChatModelId,
  (id) => {
    if (!id) return
    if (!judgeModelId.value) judgeModelId.value = id
  },
  { immediate: true },
)

watch(mode, (val) => {
  if (val === 'replay' && !recentSessions.value.length) {
    void loadRecentSessions()
  }
})

function onSelectReplaySource(source: 'web' | 'mcp') {
  if (replaySource.value === source) return
  replaySource.value = source
  replayEndpointId.value = ''
  replaySessionId.value = ''
  replayMessageId.value = ''
  assistantMessages.value = []
  void loadRecentSessions()
}

function onSelectReplayEndpoint() {
  replaySessionId.value = ''
  replayMessageId.value = ''
  assistantMessages.value = []
  void loadRecentSessions()
}

async function loadRecentSessions() {
  const reqSeq = ++sessionsRequestSeq
  loadingSessions.value = true
  try {
    const items = await listEvalReplaySessions({
      source: replaySource.value,
      endpoint_id: replaySource.value === 'mcp' ? replayEndpointId.value || undefined : undefined,
      limit: 30,
    })
    if (reqSeq !== sessionsRequestSeq) return
    recentSessions.value = (Array.isArray(items) ? items : []).map((s) => {
      const baseTitle = s.title || s.id
      const title = s.source === 'mcp' && s.mcp_endpoint_name
        ? `[${s.mcp_endpoint_name}] ${baseTitle}`
        : baseTitle
      return { id: s.id, title }
    })
  } catch {
    if (reqSeq !== sessionsRequestSeq) return
    recentSessions.value = []
  } finally {
    if (reqSeq === sessionsRequestSeq) {
      loadingSessions.value = false
    }
  }
}

async function onSelectReplaySession(val: unknown) {
  const reqSeq = ++messagesRequestSeq
  const sid = typeof val === 'string' ? val : ''
  replayMessageId.value = ''
  assistantMessages.value = []
  if (!sid) {
    loadingMessages.value = false
    return
  }
  loadingMessages.value = true
  try {
    const items = await listEvalReplayMessages(sid, 50)
    if (reqSeq !== messagesRequestSeq) return
    assistantMessages.value = (Array.isArray(items) ? items : [])
      .filter((m) => !!m.id)
      .map((m) => {
        const ans = (m.content || t('aiEvaluation.playground.emptyReply')).replace(/\s+/g, ' ').slice(0, 48)
        const q = (m.query || '').replace(/\s+/g, ' ').slice(0, 28)
        return {
          id: m.id,
          label: q ? `${q} → ${ans}` : ans,
        }
      })
  } catch {
    if (reqSeq !== messagesRequestSeq) return
    assistantMessages.value = []
  } finally {
    if (reqSeq === messagesRequestSeq) {
      loadingMessages.value = false
    }
  }
}

function syncFromRouteQuery() {
  const qAgent = typeof route.query.agentId === 'string' ? route.query.agentId : ''
  if (qAgent) selectedAgentId.value = qAgent
  if (
    route.query.mode === 'replay' &&
    typeof route.query.sessionId === 'string' &&
    typeof route.query.messageId === 'string'
  ) {
    const sid = route.query.sessionId
    const mid = route.query.messageId
    const key = `${sid}:${mid}`
    mode.value = 'replay'
    replaySessionId.value = sid
    replayMessageId.value = mid
    void loadRecentSessions()
    if (props.canEdit && lastAutoReplayedKey.value !== key) {
      lastAutoReplayedKey.value = key
      void router.replace({ path: '/platform/evaluation/playground' })
      void handleReplay(false)
    }
  }
}

watch(
  () => [route.query.agentId, route.query.mode, route.query.sessionId, route.query.messageId, props.canEdit] as const,
  () => {
    syncFromRouteQuery()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  sessionsRequestSeq++
  messagesRequestSeq++
  replayRequestSeq++
  abortController?.abort()
})

function stopRun() {
  replayRequestSeq++
  abortController?.abort()
  running.value = false
}

async function handleRunSingle() {
  if (!selectedAgentId.value) {
    MessagePlugin.warning(t('aiEvaluation.playground.warnSelectAgent'))
    return
  }
  if (!query.value.trim()) {
    MessagePlugin.warning(t('aiEvaluation.playground.warnEnterQuery'))
    return
  }
  replayRequestSeq++
  abortController?.abort()
  running.value = true
  liveSpans.value = []
  liveAnswer.value = ''
  currentResult.value = null
  const controller = new AbortController()
  abortController = controller
  try {
    await runEvalPlaygroundStream(
      {
        agent_id: selectedAgentId.value,
        model_id: overrideModelId.value || undefined,
        knowledge_base_ids: overrideKbIds.value.length ? overrideKbIds.value : undefined,
        query: query.value.trim(),
        expected_answer: expectedAnswer.value.trim() || undefined,
        expected_sources: splitListField(expectedSourcesText.value),
        expected_tools: splitListField(expectedToolsText.value),
        judge_enabled: judgeEnabled.value,
        judge_model_id: judgeModelId.value || undefined,
      },
      (evt) => {
        if (controller.signal.aborted) return
        if (evt.type === 'span' && evt.data) {
          const sp = evt.data as RecordedSpan
          const idx = liveSpans.value.findIndex((s) => s.span_id === sp.span_id)
          if (idx >= 0) liveSpans.value[idx] = sp
          else liveSpans.value.push(sp)
        } else if (evt.type === 'answer_chunk' && evt.data) {
          const chunk = evt.data as { content?: string; replace?: boolean }
          if (chunk.replace) {
            liveAnswer.value = chunk.content || ''
          } else if (chunk.content) {
            liveAnswer.value += chunk.content
          }
        } else if (evt.type === 'judge' && evt.data) {
          const judgeEvt = evt.data as { judge_status?: string; error?: string }
          if (judgeEvt.judge_status === 'failed') {
            MessagePlugin.warning(evt.message || judgeEvt.error || t('aiEvaluation.judge.judgeFailed'))
          }
        } else if (evt.type === 'complete' && evt.data) {
          currentResult.value = evt.data as AIEvalResult
          emit('refresh-runs')
        } else if (evt.type === 'error') {
          MessagePlugin.error(evt.message || t('aiEvaluation.playground.runFailed'))
        }
      },
      controller.signal,
    )
  } catch (err: unknown) {
    if (!controller.signal.aborted && (err as { name?: string })?.name !== 'AbortError') {
      MessagePlugin.error(err instanceof Error && err.message ? err.message : t('aiEvaluation.playground.runFailed'))
    }
  } finally {
    if (abortController === controller) {
      running.value = false
      abortController = null
    }
  }
}

async function handleReplay(rerun: boolean) {
  if (!replaySessionId.value.trim() || !replayMessageId.value.trim()) {
    MessagePlugin.warning(t('aiEvaluation.playground.warnFillSessionMessage'))
    return
  }
  abortController?.abort()
  abortController = null
  const reqSeq = ++replayRequestSeq
  running.value = true
  try {
    const { result } = await replayEvalMessage({
      session_id: replaySessionId.value.trim(),
      message_id: replayMessageId.value.trim(),
      rerun,
      agent_id: rerun ? replayOverrideAgentId.value || undefined : undefined,
      knowledge_base_ids: rerun && replayOverrideKbIds.value.length ? replayOverrideKbIds.value : undefined,
      judge_enabled: replayJudgeEnabled.value,
      judge_model_id: judgeModelId.value || undefined,
    })
    if (reqSeq !== replayRequestSeq) return
    currentResult.value = result
    emit('refresh-runs')
    MessagePlugin.success(
      rerun ? t('aiEvaluation.playground.fullDiagnosisReady') : t('aiEvaluation.playground.historySummaryLoaded'),
    )
  } catch (err: unknown) {
    if (reqSeq !== replayRequestSeq) return
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.playground.replayFailed'))
  } finally {
    if (reqSeq === replayRequestSeq) {
      running.value = false
    }
  }
}

function handleRerunFromResult(r: AIEvalResult) {
  replaySessionId.value = r.source_session_id
  replayMessageId.value = r.source_message_id
  mode.value = 'replay'
  void handleReplay(true)
}

function openSaveCaseModal() {
  if (!props.datasets.length) return
  if (!saveTargetDatasetId.value) saveTargetDatasetId.value = props.datasets[0].id
  saveCaseVisible.value = true
}

async function confirmSaveCase() {
  if (!currentResult.value || !saveTargetDatasetId.value) return
  try {
    await createEvalCase(saveTargetDatasetId.value, {
      query: currentResult.value.query,
      expected_answer: currentResult.value.expected_answer || currentResult.value.actual_answer,
      expected_sources: currentResult.value.expected_sources,
      expected_tools: currentResult.value.expected_tools,
      source_session_id: currentResult.value.source_session_id,
      source_message_id: currentResult.value.source_message_id,
    })
    MessagePlugin.success(t('aiEvaluation.playground.addedToDataset'))
    saveCaseVisible.value = false
    emit('refresh-datasets')
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.saveFailed'))
  }
}
</script>

<style scoped lang="less">
.eval-pg {
  flex: 1;
  min-height: 0;
  display: flex;
  overflow: hidden;
  background: var(--eval-canvas);

  @media (max-width: 960px) {
    flex-direction: column;
    overflow-y: auto;
  }
}

.eval-pg__controls {
  width: 340px;
  flex-shrink: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--eval-surface);
  border-right: 1px solid var(--eval-hairline);

  @media (max-width: 960px) {
    width: 100%;
    border-right: 0;
    border-bottom: 1px solid var(--eval-hairline);
  }
}

.eval-pg__controls-head {
  flex-shrink: 0;
  padding: var(--app-space-4) var(--app-space-4) var(--app-space-3);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-pg__controls-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);

  @media (max-width: 960px) {
    overflow-y: visible;
  }
}

.eval-pg__controls-footer {
  flex-shrink: 0;
  padding: var(--app-space-3) var(--app-space-4);
  border-top: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
}

.eval-seg {
  display: grid;
  grid-template-columns: 1fr 1fr;
  padding: 2px;
  border-radius: var(--app-radius-md);
  background: var(--eval-surface-subtle);
  border: 1px solid var(--eval-hairline);
  gap: 2px;
}

.eval-seg__btn {
  height: 30px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-md);
  font-weight: 400;
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease, box-shadow var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-text-color-primary);
  }

  &.is-active {
    background: var(--eval-surface);
    box-shadow: var(--eval-shadow-segment);
    color: var(--td-text-color-primary);
    font-weight: 500;
  }
}

.eval-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.eval-field__label {
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
}

.eval-opt {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  width: 100%;
}

.eval-opt__mode {
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  padding: 1px 5px;
  border-radius: var(--app-radius-xs);
  background: var(--eval-surface-subtle);
}

.eval-fold {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  transition: border-color var(--app-motion-fast) ease;

  &.is-open,
  &:hover {
    border-color: var(--eval-hairline-strong);
  }
}

.eval-fold__trigger {
  width: 100%;
  height: 38px;
  padding: 0 var(--app-space-3);
  border: 0;
  background: transparent;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  color: var(--td-text-color-primary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-sm);
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.eval-fold__badge {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--td-brand-color);
  flex-shrink: 0;
}

.eval-fold__hint {
  margin-left: auto;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--td-text-color-placeholder);
}

.eval-fold__body {
  padding: var(--app-space-1) var(--app-space-3) var(--app-space-3);
  border-top: 1px solid var(--eval-hairline);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.eval-judge-box {
  padding: var(--app-space-3);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.eval-switch-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.eval-pg__actions {
  display: flex;
  gap: var(--app-space-2);

  &--stack {
    flex-direction: column;
  }
}

.eval-pg__stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  padding: var(--app-space-5) var(--app-space-6);
  display: flex;
  flex-direction: column;

  @media (max-width: 960px) {
    padding: var(--app-space-4);
    overflow-y: visible;
  }
}

.eval-stage-card {
  border-radius: var(--app-radius-lg);
  background: var(--eval-surface);
  box-shadow: var(--eval-shadow-card);
  overflow: hidden;
  display: flex;
  flex-direction: column;

  &.is-empty {
    flex: 1;
    min-height: 400px;
  }
}

.eval-stage-card__header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--app-space-3);
  height: 46px;
  padding: 0 var(--app-space-5);
  background: var(--eval-canvas);
  border-bottom: 1px solid var(--eval-hairline);
  flex-shrink: 0;
}

.eval-stage-card__title-group {
  min-width: 0;
  flex: 1;
}

.eval-stage-card__kicker {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
  min-width: 0;
}

.eval-stage-card__status-text {
  white-space: nowrap;
}

.eval-stage-card__dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--td-gray-color-5);

  &.is-running {
    background: var(--app-accent-blue);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--app-accent-blue) 20%, transparent);
    animation: eval-pulse 1.4s ease-in-out infinite;
  }
  &.is-done {
    background: var(--td-success-color);
  }
  &.is-failed {
    background: var(--td-error-color);
  }
}

.eval-stage-card__sep {
  color: var(--td-text-color-placeholder);
  font-weight: 400;
}

.eval-stage-card__query {
  color: var(--td-text-color-secondary);
  font-weight: 400;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.eval-stage-card__meta {
  flex-shrink: 0;
}

.eval-stage-card__pill {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 var(--app-space-2);
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);

  &.is-warn {
    color: var(--td-warning-color-7);
    border-color: var(--td-warning-color-3);
    background: var(--td-warning-color-1);
  }
}

.eval-stage-card__body {
  padding: var(--app-space-5);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);

  &.is-empty {
    flex: 1;
    justify-content: center;
  }
}

.eval-live {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.eval-live__head {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
}

.eval-live__title {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.eval-live__count {
  margin-left: auto;
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: var(--eval-surface);
  border: 1px solid var(--eval-hairline);
}

.eval-live__terminal {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  overflow: hidden;
}

.eval-live__row {
  height: 32px;
  padding: 0 var(--app-space-3);
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  font-size: var(--app-text-sm);
  border-bottom: 1px solid var(--eval-hairline);

  &:last-child {
    border-bottom: 0;
  }
}

.eval-live__idx {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  width: 20px;
  flex-shrink: 0;
}

.eval-live__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--td-gray-color-5);

  &.is-llm {
    background: var(--td-brand-color);
  }
}

.eval-live__name {
  flex: 1;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.eval-live__dur {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-live__answer-card {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-surface);
  overflow: hidden;
}

.eval-live__answer-head {
  padding: 6px var(--app-space-3);
  border-bottom: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--td-text-color-placeholder);
}

.eval-live__answer {
  margin: 0;
  padding: var(--app-space-3) var(--app-space-4);
  font-family: var(--app-font-family);
  font-size: var(--app-text-md);
  line-height: 1.65;
  white-space: pre-wrap;
  max-height: 220px;
  overflow: auto;
  color: var(--td-text-color-primary);
}

.eval-stage-empty {
  width: 100%;
  max-width: 640px;
  margin: 0 auto;
  padding: var(--app-space-8) var(--app-space-4);
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: var(--app-space-4);
}

.eval-stage-empty__icon {
  width: 44px;
  height: 44px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  color: var(--td-text-color-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  box-shadow: var(--eval-shadow-segment);
}

.eval-stage-empty__title {
  font-size: var(--app-text-xl);
  font-weight: 600;
  letter-spacing: -0.02em;
  color: var(--td-text-color-primary);
}

.eval-stage-empty__grid {
  width: 100%;
  margin-top: var(--app-space-2);
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--app-space-3);
  text-align: left;

  @media (max-width: 720px) {
    grid-template-columns: 1fr;
  }
}

.eval-stage-empty__step {
  padding: var(--app-space-4);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.eval-stage-empty__num {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 20px;
  border-radius: var(--app-radius-xs);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.eval-stage-empty__text {
  font-size: var(--app-text-sm);
  line-height: 1.55;
  color: var(--td-text-color-secondary);
}
</style>
