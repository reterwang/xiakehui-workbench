<template>
  <div class="eval-judge">
    <section class="eval-judge__col">
      <div class="eval-judge__head">
        <h3>{{ t('aiEvaluation.judge.aiJudgeTitle') }}</h3>
        <div class="eval-judge__tools">
          <t-select
            v-if="canEdit && chatModels.length"
            v-model="selectedJudgeModel"
            size="small"
            :placeholder="t('aiEvaluation.playground.defaultChatModel')"
            style="width: 170px"
            clearable
          >
            <t-option v-for="m in chatModels" :key="m.id" :value="m.id" :label="formatModelLabel(m)" />
          </t-select>
          <t-button
            v-if="canEdit"
            size="small"
            variant="outline"
            :loading="judging"
            @click="handleTriggerJudge"
          >
            {{ result.judge_result?.overall_score ? t('aiEvaluation.judge.reJudge') : t('aiEvaluation.judge.runJudge') }}
          </t-button>
        </div>
      </div>

      <template v-if="result.judge_result?.overall_score">
        <div class="eval-judge__summary">
          <div class="eval-judge__score" :class="`is-${scoreTheme(result.judge_result.overall_score)}`">
            {{ formatScore(result.judge_result.overall_score) }}<span>/5</span>
          </div>
          <div class="eval-judge__summary-body">
            <div class="eval-judge__summary-text">{{ result.judge_result.summary }}</div>
            <div v-if="result.judge_result.judge_model_name" class="eval-judge__meta">
              {{ result.judge_result.judge_model_name }}
            </div>
          </div>
        </div>

        <div v-if="result.judge_result.step_evaluations?.length" class="eval-dim-list">
          <div
            v-for="(se, idx) in result.judge_result.step_evaluations"
            :key="`${se.dimension}-${idx}`"
            class="eval-dim"
          >
            <div class="eval-dim__head">
              <span class="eval-dim__label">{{ se.label || se.dimension }}</span>
              <span class="eval-dim__score" :class="`is-${scoreTheme(se.score)}`">
                {{ formatScore(se.score) }}
              </span>
            </div>
            <div class="eval-dim__meter" aria-hidden="true">
              <div
                class="eval-dim__meter-fill"
                :class="`is-${scoreTheme(se.score)}`"
                :style="{ width: `${Math.max(0, Math.min(100, (se.score / 5) * 100))}%` }"
              />
            </div>
            <div class="eval-dim__reason">{{ se.reason }}</div>
            <div v-if="se.suggestion" class="eval-dim__sug">
              {{ t('aiEvaluation.inspector.suggestionPrefix') }}{{ se.suggestion }}
            </div>
          </div>
        </div>

        <div v-if="result.judge_result.suggestions?.length" class="eval-sugs">
          <div class="eval-sugs__title">{{ t('aiEvaluation.judge.suggestionsTitle') }}</div>
          <ul>
            <li v-for="(s, idx) in result.judge_result.suggestions" :key="idx">{{ s }}</li>
          </ul>
        </div>
      </template>

      <div v-else class="eval-judge__empty">
        {{
          result.judge_status === 'failed'
            ? t('aiEvaluation.judge.failedRetryHint')
            : t('aiEvaluation.judge.notJudgedHint')
        }}
      </div>
    </section>

    <section class="eval-judge__col">
      <div class="eval-judge__head">
        <h3>{{ t('aiEvaluation.judge.humanReviewTitle') }}</h3>
        <span v-if="result.human_reviewed_at" class="eval-judge__meta">{{ t('aiEvaluation.judge.reviewed') }}</span>
      </div>

      <div class="eval-form">
        <div class="eval-form__row">
          <span class="eval-form__label">{{ t('aiEvaluation.judge.verdict') }}</span>
          <div class="eval-verdict-seg">
            <button
              v-for="opt in verdictOptions"
              :key="opt.value"
              type="button"
              class="eval-verdict-seg__btn"
              :class="[`is-${opt.value}`, { 'is-active': verdict === opt.value }]"
              :disabled="!canEdit"
              @click="verdict = verdict === opt.value ? '' : opt.value"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>

        <div class="eval-form__row">
          <span class="eval-form__label">{{ t('aiEvaluation.judge.score') }}</span>
          <t-rate v-model="score" allow-half :disabled="!canEdit" />
          <span class="eval-judge__meta">{{ score > 0 ? `${score} / 5` : '—' }}</span>
        </div>

        <div class="eval-form__col">
          <span class="eval-form__label">{{ t('aiEvaluation.judge.attribution') }}</span>
          <div class="eval-chip-pool">
            <button
              v-for="tag in allTags"
              :key="tag"
              type="button"
              class="eval-chip"
              :class="{ 'is-active': selectedTags.includes(tag) }"
              :disabled="!canEdit"
              @click="toggleTag(tag)"
            >
              {{ tag }}
            </button>
          </div>
          <div v-if="canEdit" class="eval-custom-tag">
            <t-input
              v-model="customTag"
              size="small"
              :placeholder="t('aiEvaluation.judge.customTagPlaceholder')"
              style="max-width: 220px"
              @enter="addCustomTag"
            />
            <t-button size="small" variant="text" @click="addCustomTag">{{ t('aiEvaluation.common.add') }}</t-button>
          </div>
        </div>

        <div class="eval-form__col">
          <span class="eval-form__label">{{ t('aiEvaluation.judge.note') }}</span>
          <t-textarea
            v-model="note"
            :disabled="!canEdit"
            :autosize="{ minRows: 2, maxRows: 5 }"
            :placeholder="t('aiEvaluation.judge.notePlaceholder')"
          />
        </div>

        <div v-if="canEdit" class="eval-form__actions">
          <t-button theme="primary" size="small" :loading="saving" @click="handleSaveAnnotation">
            {{ t('aiEvaluation.judge.saveReview') }}
          </t-button>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  submitEvalAnnotation,
  triggerEvalJudge,
  type AIEvalResult,
} from '@/api/aiEvaluation'
import { formatScore, scoreTheme } from '../evalUtils'

const { t } = useI18n()

function formatModelLabel(m: { name: string; is_default?: boolean }) {
  return m.is_default ? `${m.name}${t('aiEvaluation.defaultSuffix')}` : m.name
}

const props = defineProps<{
  result: AIEvalResult
  presetTags: string[]
  chatModels: Array<{ id: string; name: string; is_default?: boolean }>
  defaultChatModelId?: string
  canEdit: boolean
}>()

const emit = defineEmits<{
  (e: 'updated', res: AIEvalResult): void
}>()

const verdictOptions = computed<Array<{ value: 'pass' | 'fail' | 'needs_review'; label: string }>>(() => [
  { value: 'pass', label: t('aiEvaluation.runs.verdictPass') },
  { value: 'fail', label: t('aiEvaluation.runs.verdictFail') },
  { value: 'needs_review', label: t('aiEvaluation.runs.verdictNeedsReview') },
])

const selectedJudgeModel = ref('')

watch(
  () => props.defaultChatModelId,
  (id) => {
    if (id && !selectedJudgeModel.value) selectedJudgeModel.value = id
  },
  { immediate: true },
)
const judging = ref(false)
const saving = ref(false)

const verdict = ref<'' | 'pass' | 'fail' | 'needs_review'>('')
const score = ref(0)
const selectedTags = ref<string[]>([])
const customTag = ref('')
const note = ref('')

const allTags = computed(() => Array.from(new Set([...(props.presetTags || []), ...selectedTags.value])))

watch(
  () => props.result,
  (r) => {
    verdict.value = (r.human_verdict as '' | 'pass' | 'fail' | 'needs_review') || ''
    score.value = r.human_score ?? 0
    selectedTags.value = [...(r.human_attribution_tags || [])]
    note.value = r.human_note || ''
  },
  { immediate: true },
)

function toggleTag(tag: string) {
  if (!props.canEdit) return
  if (selectedTags.value.includes(tag)) {
    selectedTags.value = selectedTags.value.filter((t) => t !== tag)
  } else {
    selectedTags.value.push(tag)
  }
}

function addCustomTag() {
  const t = customTag.value.trim()
  if (!t) return
  if (!selectedTags.value.includes(t)) selectedTags.value.push(t)
  customTag.value = ''
}

async function handleTriggerJudge() {
  judging.value = true
  try {
    const updated = await triggerEvalJudge(props.result.id, selectedJudgeModel.value)
    MessagePlugin.success(t('aiEvaluation.judge.judgeSuccess'))
    emit('updated', updated)
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.judge.judgeFailed'))
  } finally {
    judging.value = false
  }
}

async function handleSaveAnnotation() {
  saving.value = true
  try {
    const updated = await submitEvalAnnotation(props.result.id, {
      verdict: verdict.value,
      score: score.value > 0 ? score.value : null,
      attribution_tags: selectedTags.value,
      note: note.value,
    })
    MessagePlugin.success(t('aiEvaluation.judge.reviewSaved'))
    emit('updated', updated)
  } catch (err: unknown) {
    MessagePlugin.error(err instanceof Error ? err.message : t('aiEvaluation.common.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<style scoped lang="less">
.eval-judge {
  display: grid;
  grid-template-columns: 1.2fr 1fr;
  gap: var(--app-space-5);
  align-items: start;

  @media (max-width: 1024px) {
    grid-template-columns: 1fr;
  }
}

.eval-judge__col {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-surface);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.eval-judge__head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding: var(--app-space-3) var(--app-space-4);
  background: var(--eval-canvas);
  border-bottom: 1px solid var(--eval-hairline);

  h3 {
    margin: 0;
    font-size: var(--app-text-md);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }
}

.eval-judge__tools {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.eval-judge__summary {
  display: flex;
  align-items: center;
  gap: var(--app-space-4);
  margin: var(--app-space-4) var(--app-space-4) 0;
  padding: var(--app-space-3) var(--app-space-4);
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
}

.eval-judge__score {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-4xl);
  font-weight: 600;
  letter-spacing: -0.03em;
  line-height: 1;
  flex-shrink: 0;

  span {
    font-size: var(--app-text-sm);
    font-weight: 400;
    color: var(--td-text-color-placeholder);
    margin-left: 2px;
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

.eval-judge__summary-body {
  flex: 1;
  min-width: 0;
}

.eval-judge__summary-text {
  font-size: var(--app-text-md);
  line-height: 1.55;
  color: var(--td-text-color-primary);
}

.eval-judge__meta {
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.eval-dim-list {
  display: flex;
  flex-direction: column;
  padding: var(--app-space-2) var(--app-space-4);
}

.eval-dim {
  padding: var(--app-space-3) 0;
  border-bottom: 1px solid var(--eval-hairline);
  display: flex;
  flex-direction: column;
  gap: 6px;

  &:last-child {
    border-bottom: 0;
  }
}

.eval-dim__head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.eval-dim__label {
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.eval-dim__score {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  font-weight: 600;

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

.eval-dim__meter {
  height: 4px;
  border-radius: var(--app-radius-pill);
  background: var(--eval-surface-subtle);
  overflow: hidden;
}

.eval-dim__meter-fill {
  height: 100%;
  border-radius: var(--app-radius-pill);
  background: var(--td-gray-color-6);

  &.is-success {
    background: var(--td-success-color);
  }
  &.is-warning {
    background: var(--td-warning-color);
  }
  &.is-danger {
    background: var(--td-error-color);
  }
}

.eval-dim__reason {
  font-size: var(--app-text-sm);
  line-height: 1.55;
  color: var(--td-text-color-secondary);
}

.eval-dim__sug {
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
}

.eval-sugs {
  margin: 0 var(--app-space-4) var(--app-space-4);
  padding: var(--app-space-3) var(--app-space-4);
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);

  ul {
    margin: var(--app-space-1) 0 0 var(--app-space-4);
    padding: 0;
    line-height: 1.6;
  }
}

.eval-sugs__title {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.eval-judge__empty {
  padding: var(--app-space-8) var(--app-space-4);
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}

.eval-form {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);
  padding: var(--app-space-4);
}

.eval-form__row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-3);
}

.eval-form__col {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
}

.eval-form__label {
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
  min-width: 40px;
}

.eval-verdict-seg {
  display: inline-flex;
  padding: 2px;
  gap: 2px;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
}

.eval-verdict-seg__btn {
  height: 28px;
  padding: 0 var(--app-space-3);
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease, box-shadow var(--app-motion-fast) ease;

  &:hover:not(:disabled) {
    color: var(--td-text-color-primary);
  }

  &.is-active {
    background: var(--eval-surface);
    box-shadow: var(--eval-shadow-segment);
    color: var(--td-text-color-primary);
    font-weight: 500;

    &.is-pass {
      color: var(--td-success-color-7);
    }
    &.is-fail {
      color: var(--td-error-color-7);
    }
    &.is-needs_review {
      color: var(--td-warning-color-7);
    }
  }

  &:disabled {
    cursor: default;
    opacity: 0.6;
  }
}

.eval-chip-pool {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.eval-chip {
  height: 26px;
  padding: 0 var(--app-space-3);
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-xs);
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease, border-color var(--app-motion-fast) ease;

  &:hover:not(:disabled) {
    border-color: var(--eval-hairline-strong);
    color: var(--td-text-color-primary);
  }

  &.is-active {
    background: var(--td-text-color-primary);
    border-color: var(--td-text-color-primary);
    color: var(--eval-surface);
  }

  &:disabled {
    cursor: default;
    opacity: 0.6;
  }
}

.eval-custom-tag {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.eval-form__actions {
  display: flex;
  justify-content: flex-end;
  padding-top: var(--app-space-3);
  border-top: 1px solid var(--eval-hairline);
}
</style>
