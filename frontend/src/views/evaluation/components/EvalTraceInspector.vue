<template>
  <div class="eval-inspector" :class="{ 'is-steps-view': viewTab === 'steps' }">
    <div class="eval-metrics-card">
      <div class="eval-metric-grid">
        <div class="eval-metric">
          <span class="eval-metric__label">{{ t('aiEvaluation.inspector.overallScore') }}</span>
          <span class="eval-metric__val" :class="overallScoreClass">
            {{ hasOverallScore ? formatScore(overallScore) : '—' }}
          </span>
        </div>
        <div class="eval-metric">
          <span class="eval-metric__label">{{ t('aiEvaluation.inspector.totalDuration') }}</span>
          <span class="eval-metric__val">{{ formatDuration(result.duration_ms) }}</span>
        </div>
        <div v-if="result.ttft_ms" class="eval-metric">
          <span class="eval-metric__label">{{ t('aiEvaluation.inspector.ttft') }}</span>
          <span class="eval-metric__val">{{ formatDuration(result.ttft_ms) }}</span>
        </div>
        <div class="eval-metric">
          <span class="eval-metric__label">{{ t('aiEvaluation.inspector.tokens') }}</span>
          <span class="eval-metric__val">{{ result.token_usage?.total_tokens ?? result.rule_metrics?.total_tokens ?? 0 }}</span>
        </div>
        <div v-if="result.rule_metrics?.hit_at_k !== null && result.rule_metrics?.hit_at_k !== undefined" class="eval-metric">
          <span class="eval-metric__label">{{ t('aiEvaluation.inspector.sourceHit') }}</span>
          <span class="eval-metric__val">{{ formatPercent(result.rule_metrics.hit_at_k) }}</span>
        </div>
        <div v-if="result.rule_metrics?.rouge_l !== null && result.rule_metrics?.rouge_l !== undefined" class="eval-metric">
          <span class="eval-metric__label">{{ t('aiEvaluation.inspector.rougeL') }}</span>
          <span class="eval-metric__val">{{ formatPercent(result.rule_metrics.rouge_l) }}</span>
        </div>
      </div>

      <div class="eval-inspector__bar-right">
        <span class="eval-completeness" :class="{ 'is-summary': result.trace_completeness !== 'full' }">
          <span class="eval-completeness__dot" />
          {{
            result.trace_completeness === 'full'
              ? t('aiEvaluation.playground.fullTrace')
              : t('aiEvaluation.playground.historySummary')
          }}
        </span>
        <div class="eval-inspector__actions">
          <a
            v-if="result.langfuse_trace_url"
            class="eval-link-btn"
            :href="result.langfuse_trace_url"
            target="_blank"
            rel="noopener noreferrer"
          >
            <span>Langfuse</span>
            <span class="eval-link-btn__arrow" aria-hidden="true">↗</span>
          </a>
          <button
            v-if="canEdit && result.trace_completeness === 'message_summary' && result.source_session_id && result.source_message_id"
            type="button"
            class="eval-link-btn"
            @click="emit('rerun', result)"
          >
            {{ t('aiEvaluation.inspector.rerunFull') }}
          </button>
          <button
            v-if="canEdit && showSaveCase"
            type="button"
            class="eval-link-btn"
            @click="emit('save-case', result)"
          >
            {{ t('aiEvaluation.inspector.saveCase') }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="result.error_message" class="eval-error-line">
      {{ result.error_message }}
    </div>

    <div class="eval-inspector__bar">
      <div class="eval-view-seg" role="tablist">
        <button
          type="button"
          class="eval-view-seg__btn"
          :class="{ 'is-active': viewTab === 'steps' }"
          @click="viewTab = 'steps'"
        >
          {{ t('aiEvaluation.inspector.tabSteps') }}
        </button>
        <button
          type="button"
          class="eval-view-seg__btn"
          :class="{ 'is-active': viewTab === 'waterfall' }"
          @click="viewTab = 'waterfall'"
        >
          {{ t('aiEvaluation.inspector.tabWaterfall') }}
          <span class="eval-view-seg__count">{{ result.raw_spans?.length || 0 }}</span>
        </button>
        <button
          type="button"
          class="eval-view-seg__btn"
          :class="{ 'is-active': viewTab === 'judge' }"
          @click="viewTab = 'judge'"
        >
          {{ t('aiEvaluation.inspector.tabJudge') }}
        </button>
      </div>
    </div>

    <div v-if="viewTab === 'steps'" class="eval-split">
      <div class="eval-split__left">
        <EvalStepTimeline
          :steps="result.steps || []"
          :selected-step-id="activeStep?.step_id || ''"
          :total-duration-ms="result.duration_ms || result.rule_metrics?.total_duration_ms || 0"
          :step-evaluations="result.judge_result?.step_evaluations"
          @select="onSelectStep"
        />
      </div>

      <div class="eval-split__right">
        <template v-if="activeStep">
          <div class="eval-detail-head">
            <div class="eval-detail-head__left">
              <span class="eval-detail-title">{{ formatStepTitle(activeStep.title) }}</span>
              <span class="eval-detail-meta">
                {{ formatDuration(activeStep.duration_ms) }}
                <template v-if="activeStep.model"> · {{ activeStep.model }}</template>
                <template v-if="activeStep.token_usage?.total_tokens"> · {{ activeStep.token_usage.total_tokens }} tok</template>
              </span>
            </div>
            <span
              v-if="activeStepJudge"
              class="eval-score-chip"
              :class="`is-${scoreTheme(activeStepJudge.score)}`"
            >
              {{ formatScore(activeStepJudge.score) }} · {{ activeStepJudge.label || activeStepJudge.dimension }}
            </span>
          </div>

          <div v-if="activeStepJudge" class="eval-inline-judge">
            <div class="eval-inline-judge__text">{{ activeStepJudge.reason }}</div>
            <div v-if="activeStepJudge.suggestion" class="eval-inline-judge__sug">
              {{ t('aiEvaluation.inspector.suggestionPrefix') }}{{ activeStepJudge.suggestion }}
            </div>
          </div>

          <EvalRagDiffPanel v-if="activeStep.rag_detail" :detail="activeStep.rag_detail" />

          <template v-else-if="activeStep.step_type === 'final_answer'">
            <div class="eval-answer-grid">
              <div class="eval-answer-col">
                <div class="eval-code-head">{{ t('aiEvaluation.inspector.actualAnswer') }}</div>
                <pre class="eval-answer-text">{{ result.actual_answer || '—' }}</pre>
              </div>
              <div v-if="result.expected_answer" class="eval-answer-col">
                <div class="eval-code-head">{{ t('aiEvaluation.inspector.expectedAnswer') }}</div>
                <pre class="eval-answer-text">{{ result.expected_answer }}</pre>
              </div>
            </div>
          </template>

          <template v-else>
            <div v-if="activeStep.error" class="eval-error-line">{{ activeStep.error }}</div>
            <div v-if="activeStep.input !== undefined" class="eval-io-block">
              <div class="eval-code-head">{{ t('aiEvaluation.inspector.input') }}</div>
              <pre class="eval-pre">{{ formatPrettyJson(activeStep.input) }}</pre>
            </div>
            <div v-if="activeStep.output !== undefined" class="eval-io-block">
              <div class="eval-code-head">{{ t('aiEvaluation.inspector.output') }}</div>
              <pre class="eval-pre">{{ formatPrettyJson(activeStep.output) }}</pre>
            </div>
          </template>
        </template>
      </div>
    </div>

    <EvalSpanWaterfall v-else-if="viewTab === 'waterfall'" :spans="result.raw_spans || []" />

    <EvalJudgePanel
      v-else
      :result="result"
      :preset-tags="presetTags"
      :chat-models="chatModels"
      :default-chat-model-id="defaultChatModelId"
      :can-edit="canEdit"
      @updated="(r) => emit('updated', r)"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AIEvalResult, EvalStep } from '@/api/aiEvaluation'
import { formatDuration, formatPercent, formatPrettyJson, formatScore, formatStepTitle, scoreTheme } from '../evalUtils'
import EvalStepTimeline from './EvalStepTimeline.vue'
import EvalSpanWaterfall from './EvalSpanWaterfall.vue'
import EvalRagDiffPanel from './EvalRagDiffPanel.vue'
import EvalJudgePanel from './EvalJudgePanel.vue'

const { t } = useI18n()

const props = defineProps<{
  result: AIEvalResult
  presetTags: string[]
  chatModels: Array<{ id: string; name: string; is_default?: boolean }>
  defaultChatModelId?: string
  canEdit: boolean
  showSaveCase?: boolean
}>()

const emit = defineEmits<{
  (e: 'updated', res: AIEvalResult): void
  (e: 'rerun', res: AIEvalResult): void
  (e: 'save-case', res: AIEvalResult): void
}>()

const viewTab = ref<'steps' | 'waterfall' | 'judge'>('steps')
const selectedStepId = ref('')

const overallScore = computed(() => props.result.judge_result?.overall_score ?? 0)
const hasOverallScore = computed(() => overallScore.value > 0)
const overallScoreClass = computed(() => {
  if (!hasOverallScore.value) return 'is-muted'
  return `is-${scoreTheme(overallScore.value)}`
})

function pickDefaultStep(steps: EvalStep[]): string {
  const flat: EvalStep[] = []
  const walk = (list: EvalStep[]) => {
    for (const s of list) {
      flat.push(s)
      if (s.children?.length) walk(s.children)
    }
  }
  walk(steps || [])
  const rag = flat.find((s) => s.step_type === 'rag_rerank' || s.step_type === 'rag_retrieve')
  if (rag) return rag.step_id
  const tool = flat.find((s) => s.step_type === 'tool_call')
  if (tool) return tool.step_id
  return flat[flat.length - 1]?.step_id || ''
}

watch(
  () => props.result.id,
  () => {
    selectedStepId.value = pickDefaultStep(props.result.steps || [])
  },
  { immediate: true },
)

const activeStep = computed<EvalStep | null>(() => {
  const find = (list: EvalStep[]): EvalStep | null => {
    for (const s of list) {
      if (s.step_id === selectedStepId.value) return s
      if (s.children?.length) {
        const hit = find(s.children)
        if (hit) return hit
      }
    }
    return null
  }
  return find(props.result.steps || []) || props.result.steps?.[0] || null
})

const activeStepJudge = computed(() => {
  if (!activeStep.value) return null
  return (props.result.judge_result?.step_evaluations || []).find((se) => se.step_id === activeStep.value?.step_id) || null
})

function onSelectStep(step: EvalStep) {
  selectedStepId.value = step.step_id
}
</script>

<style scoped lang="less">
.eval-inspector {
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
  gap: var(--app-space-4);

  &.is-steps-view {
    flex: 1;
    min-height: 0;

    @media (max-width: 1080px) {
      flex: 0 0 auto;
      min-height: auto;
    }
  }
}

.eval-metrics-card {
  display: flex;
  justify-content: space-between;
  align-items: stretch;
  flex-wrap: wrap;
  flex-shrink: 0;
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-surface);
  overflow: hidden;
}

.eval-metric-grid {
  display: flex;
  flex-wrap: wrap;
  flex: 1;
  min-width: 0;
}

.eval-metric {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 3px;
  padding: var(--app-space-3) var(--app-space-5);
  border-right: 1px solid var(--eval-hairline);
  min-width: 96px;
}

.eval-metric__label {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  white-space: nowrap;
}

.eval-metric__val {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xl);
  font-weight: 600;
  letter-spacing: -0.02em;
  line-height: 1.15;
  color: var(--td-text-color-primary);

  &.is-muted {
    color: var(--td-text-color-placeholder);
  }
  &.is-success {
    color: var(--td-success-color-6);
  }
  &.is-warning {
    color: var(--td-warning-color-6);
  }
  &.is-danger {
    color: var(--td-error-color-6);
  }
}

.eval-inspector__bar-right {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  background: var(--eval-canvas);
}

.eval-completeness {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 24px;
  padding: 0 var(--app-space-2);
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);

  &.is-summary .eval-completeness__dot {
    background: var(--td-warning-color);
  }
}

.eval-completeness__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--td-success-color);
}

.eval-inspector__actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.eval-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--eval-hairline-strong);
  border-radius: var(--app-radius-sm);
  background: var(--eval-surface);
  color: var(--td-text-color-primary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  font-weight: 500;
  text-decoration: none;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;

  &:hover {
    background: var(--eval-surface-hover);
    border-color: var(--td-gray-color-6);
  }
}

.eval-link-btn__arrow {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.eval-error-line {
  flex-shrink: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--td-error-color-2);
  border-left: 2px solid var(--td-error-color);
  background: var(--td-error-color-1);
  color: var(--td-error-color-7);
  font-size: var(--app-text-sm);
  border-radius: var(--app-radius-xs);
}

.eval-inspector__bar {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.eval-view-seg {
  display: inline-flex;
  padding: 2px;
  gap: 2px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
}

.eval-view-seg__btn {
  height: 28px;
  padding: 0 var(--app-space-3);
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-sm);
  cursor: pointer;
  white-space: nowrap;
  display: inline-flex;
  align-items: center;
  gap: 6px;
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

.eval-view-seg__count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 16px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: var(--eval-surface-subtle);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.eval-split {
  flex: 1;
  min-height: 240px;
  display: grid;
  grid-template-columns: 312px minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  gap: var(--app-space-5);
  align-items: start;

  @media (max-width: 1080px) {
    flex: 0 0 auto;
    min-height: auto;
    grid-template-columns: 1fr;
    grid-template-rows: auto;
  }
}

.eval-split__left {
  box-sizing: border-box;
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
  max-height: 100%;
  overflow-y: auto;

  @media (max-width: 1080px) {
    max-height: none;
    overflow-y: visible;
  }
}

.eval-split__right {
  box-sizing: border-box;
  min-width: 0;
  max-height: 100%;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);

  > * {
    flex-shrink: 0;
  }

  @media (max-width: 1080px) {
    max-height: none;
    overflow-y: visible;
  }
}

.eval-detail-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding-bottom: var(--app-space-3);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-detail-head__left {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  min-width: 0;
}

.eval-detail-title {
  font-size: var(--app-text-lg);
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--td-text-color-primary);
}

.eval-detail-meta {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

.eval-score-chip {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  font-weight: 500;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);

  &.is-success {
    color: var(--td-success-color-7);
    background: var(--td-success-color-1);
    border-color: var(--td-success-color-2);
  }
  &.is-warning {
    color: var(--td-warning-color-7);
    background: var(--td-warning-color-1);
    border-color: var(--td-warning-color-2);
  }
  &.is-danger {
    color: var(--td-error-color-7);
    background: var(--td-error-color-1);
    border-color: var(--td-error-color-2);
  }
}

.eval-inline-judge {
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--eval-hairline);
  border-left: 2px solid var(--td-text-color-primary);
  background: var(--eval-canvas);
  border-radius: var(--app-radius-sm);
  font-size: var(--app-text-md);
  line-height: 1.6;
  color: var(--td-text-color-primary);
}

.eval-inline-judge__sug {
  margin-top: var(--app-space-1);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.eval-io-block {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  overflow: hidden;
  background: var(--eval-canvas);
}

.eval-code-head {
  padding: 6px var(--app-space-3);
  border-bottom: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  font-weight: 500;
  letter-spacing: 0.03em;
  color: var(--td-text-color-secondary);
}

.eval-pre {
  margin: 0;
  padding: var(--app-space-3) var(--app-space-4);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  line-height: 1.55;
  max-height: 320px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--td-text-color-primary);
}

.eval-answer-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: var(--app-space-4);
}

.eval-answer-col {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-surface);
  overflow: hidden;
}

.eval-answer-text {
  margin: 0;
  padding: var(--app-space-4);
  font-family: var(--app-font-family);
  font-size: var(--app-text-base);
  line-height: 1.65;
  color: var(--td-text-color-primary);
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
