<template>
  <div class="eval-timeline">
    <div v-if="!steps.length" class="eval-timeline__empty">{{ t('aiEvaluation.timeline.empty') }}</div>
    <div
      v-for="step in flattenedSteps"
      :key="step.item.step_id"
      role="button"
      tabindex="0"
      class="eval-step"
      :class="{
        'is-selected': selectedStepId === step.item.step_id,
        'is-error': step.item.status === 'error',
        'is-nested': step.depth > 0,
      }"
      :style="{ paddingLeft: `${12 + step.depth * 18}px` }"
      @click="emit('select', step.item)"
      @keydown.self.enter.prevent="emit('select', step.item)"
      @keydown.self.space.prevent="emit('select', step.item)"
    >
      <div class="eval-step__top">
        <button
          v-if="step.hasChildren"
          type="button"
          class="eval-step__toggle"
          :class="{ 'is-expanded': !step.isCollapsed }"
          :aria-expanded="!step.isCollapsed"
          @click.stop="toggleCollapse(step.item.step_id)"
        >
          <svg viewBox="0 0 12 12" width="12" height="12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path d="M4.5 2.5L8 6L4.5 9.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <span v-else class="eval-step__spacer" aria-hidden="true" />
        <span class="eval-step__dot" :class="`dot-${step.item.step_type}`" aria-hidden="true" />
        <span class="eval-step__title" :title="formatStepTitle(step.item.title)">{{ formatStepTitle(step.item.title) }}</span>
        <span v-if="step.hasChildren && step.isCollapsed" class="eval-step__child-count">+{{ step.descendantCount }}</span>
        <span
          v-if="judgeByStep[step.item.step_id]"
          class="eval-step__score"
          :class="`is-${scoreTheme(judgeByStep[step.item.step_id].score)}`"
        >
          {{ formatScore(judgeByStep[step.item.step_id].score) }}
        </span>
      </div>
      <div class="eval-step__meta">
        <span class="eval-step__type">{{ localizedStepTypeLabel(step.item.step_type) }}</span>
        <span class="eval-step__num">{{ formatDuration(step.item.duration_ms) }}</span>
        <span v-if="step.item.token_usage?.total_tokens" class="eval-step__num">
          {{ step.item.token_usage.total_tokens }} tok
        </span>
        <span v-if="step.item.rag_detail" class="eval-step__num">
          {{ step.item.rag_detail.kept_after_filter }}/{{ step.item.rag_detail.total_initial_hits }}
        </span>
        <span v-if="step.item.status === 'error'" class="eval-step__err">{{ t('aiEvaluation.timeline.failed') }}</span>
      </div>
      <div v-if="totalDurationMs > 0 && step.item.duration_ms > 0" class="eval-step__bar">
        <div
          class="eval-step__bar-fill"
          :class="`bar-${step.item.step_type}`"
          :style="{ width: `${Math.max(2, Math.min(100, (step.item.duration_ms / totalDurationMs) * 100))}%` }"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvalStep, EvalStepJudge } from '@/api/aiEvaluation'
import { formatDuration, formatScore, formatStepTitle, scoreTheme, stepTypeLabel } from '../evalUtils'

const { t } = useI18n()

function localizedStepTypeLabel(stepType: string): string {
  switch (stepType) {
    case 'input': return t('aiEvaluation.stepTypes.input')
    case 'query_rewrite': return t('aiEvaluation.stepTypes.query_rewrite')
    case 'memory_recall': return t('aiEvaluation.stepTypes.memory_recall')
    case 'rag_retrieve': return t('aiEvaluation.stepTypes.rag_retrieve')
    case 'rag_rerank': return t('aiEvaluation.stepTypes.rag_rerank')
    case 'agent_think': return t('aiEvaluation.stepTypes.agent_think')
    case 'tool_call': return t('aiEvaluation.stepTypes.tool_call')
    case 'final_answer': return t('aiEvaluation.stepTypes.final_answer')
    default: return stepTypeLabel(stepType)
  }
}

const props = defineProps<{
  steps: EvalStep[]
  selectedStepId: string
  totalDurationMs: number
  stepEvaluations?: EvalStepJudge[]
}>()

const emit = defineEmits<{
  (e: 'select', step: EvalStep): void
}>()

const collapsedIds = ref<Set<string>>(new Set())

watch(
  () => props.steps,
  () => {
    collapsedIds.value = new Set()
  },
)

function toggleCollapse(stepId: string) {
  const next = new Set(collapsedIds.value)
  if (next.has(stepId)) next.delete(stepId)
  else next.add(stepId)
  collapsedIds.value = next
}

function countDescendants(item: EvalStep): number {
  const children = item.children || []
  let total = children.length
  for (const ch of children) {
    total += countDescendants(ch)
  }
  return total
}

const flattenedSteps = computed(() => {
  const out: Array<{
    item: EvalStep
    depth: number
    hasChildren: boolean
    descendantCount: number
    isCollapsed: boolean
  }> = []
  const walk = (list: EvalStep[], depth: number) => {
    for (const item of list) {
      const hasChildren = Boolean(item.children?.length)
      const isCollapsed = hasChildren && collapsedIds.value.has(item.step_id)
      const descendantCount = hasChildren ? countDescendants(item) : 0
      out.push({ item, depth, hasChildren, descendantCount, isCollapsed })
      if (hasChildren && !isCollapsed) walk(item.children!, depth + 1)
    }
  }
  walk(props.steps || [], 0)
  return out
})

const judgeByStep = computed<Record<string, EvalStepJudge>>(() => {
  const map: Record<string, EvalStepJudge> = {}
  for (const se of props.stepEvaluations || []) {
    if (se.step_id) map[se.step_id] = se
  }
  return map
})
</script>

<style scoped lang="less">
.eval-timeline {
  display: flex;
  flex-direction: column;
}

.eval-timeline__empty {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  padding: var(--app-space-6) var(--app-space-3);
  text-align: center;
}

.eval-step {
  position: relative;
  width: 100%;
  padding: var(--app-space-3);
  border: 0;
  border-bottom: 1px solid var(--eval-hairline);
  background: transparent;
  text-align: left;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
  transition: background-color var(--app-motion-fast) ease;

  &:last-child {
    border-bottom: 0;
  }

  &:hover {
    background: var(--eval-surface-hover);
  }

  &.is-nested::after {
    content: '';
    position: absolute;
    left: 20px;
    top: 0;
    bottom: 0;
    width: 1px;
    background: var(--eval-hairline-strong);
  }

  &.is-selected {
    background: var(--eval-surface);

    &::before {
      content: '';
      position: absolute;
      left: 0;
      top: 0;
      bottom: 0;
      width: 2px;
      background: var(--td-text-color-primary);
    }
  }

  &.is-error .eval-step__title {
    color: var(--td-error-color-7);
  }
}

.eval-step__top {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.eval-step__toggle,
.eval-step__spacer {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}

.eval-step__toggle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-xs);
  background: transparent;
  color: var(--td-text-color-placeholder);
  cursor: pointer;
  transition: color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1), background-color var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1);

  &:hover {
    color: var(--td-text-color-primary);
    background: var(--eval-surface-subtle);
  }

  svg {
    display: block;
    transition: transform var(--app-motion-fast) cubic-bezier(0.22, 1, 0.36, 1);
  }

  &.is-expanded svg {
    transform: rotate(90deg);
  }
}

.eval-step__child-count {
  flex-shrink: 0;
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.eval-step__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--td-gray-color-6);

  &.dot-rag_retrieve,
  &.dot-rag_rerank {
    background: var(--app-accent-blue);
  }
  &.dot-tool_call {
    background: var(--td-warning-color);
  }
  &.dot-final_answer {
    background: var(--td-brand-color);
  }
}

.eval-step__title {
  flex: 1;
  min-width: 0;
  font-size: var(--app-text-sm);
  font-weight: 500;
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.eval-step__score {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  font-weight: 500;
  flex-shrink: 0;

  &.is-success {
    color: var(--td-success-color-7);
    background: var(--td-success-color-1);
  }
  &.is-warning {
    color: var(--td-warning-color-7);
    background: var(--td-warning-color-1);
  }
  &.is-danger {
    color: var(--td-error-color-7);
    background: var(--td-error-color-1);
  }
}

.eval-step__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding-left: 34px;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.eval-step__type {
  display: inline-flex;
  align-items: center;
  height: 17px;
  padding: 0 5px;
  border-radius: var(--app-radius-xs);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  color: var(--td-text-color-secondary);
}

.eval-step__num {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
}

.eval-step__err {
  color: var(--td-error-color-6);
  font-weight: 500;
}

.eval-step__bar {
  margin-left: 34px;
  height: 3px;
  background: var(--eval-surface-subtle);
  border-radius: var(--app-radius-pill);
  overflow: hidden;
}

.eval-step__bar-fill {
  height: 100%;
  background: var(--td-gray-color-7);
  border-radius: var(--app-radius-pill);

  &.bar-rag_retrieve,
  &.bar-rag_rerank {
    background: var(--app-accent-blue);
  }
  &.bar-tool_call {
    background: var(--td-warning-color);
  }
  &.bar-final_answer {
    background: var(--td-brand-color);
  }
}
</style>
