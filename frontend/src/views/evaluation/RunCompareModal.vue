<template>
  <t-dialog :visible="visible" attach="body" placement="center" :header="t('aiEvaluation.compare.title')" width="880px" :footer="false" @close="emit('close')">
    <div v-if="diff" class="eval-compare">
      <div class="eval-compare__summary">
        <div class="eval-cmp-item">
          <div class="label">{{ t('aiEvaluation.compare.baseRun') }}</div>
          <div class="val" :title="diff.base_run.name">{{ diff.base_run.name }}</div>
          <div class="sub">
            {{ t('aiEvaluation.compare.avgScoreLabel') }}
            <span class="is-mono">{{ diff.base_run.summary_metrics?.avg_judge_score ? formatScore(diff.base_run.summary_metrics.avg_judge_score) : '—' }}</span>
          </div>
        </div>
        <div class="eval-cmp-item">
          <div class="label">{{ t('aiEvaluation.compare.targetRun') }}</div>
          <div class="val" :title="diff.target_run.name">{{ diff.target_run.name }}</div>
          <div class="sub">
            {{ t('aiEvaluation.compare.avgScoreLabel') }}
            <span class="is-mono">{{ diff.target_run.summary_metrics?.avg_judge_score ? formatScore(diff.target_run.summary_metrics.avg_judge_score) : '—' }}</span>
          </div>
        </div>
        <div class="eval-cmp-item">
          <div class="label">{{ t('aiEvaluation.compare.scoreDelta') }}</div>
          <div class="eval-cmp-delta-row">
            <span class="eval-delta-pill" :class="deltaClass(diff.score_delta)">
              {{ formatSigned(diff.score_delta) }}
            </span>
          </div>
          <div class="sub">
            {{ t('aiEvaluation.compare.durationLabel') }}
            <span class="is-mono">{{ formatSigned(diff.duration_delta_ms) }} ms</span>
          </div>
        </div>
      </div>

      <div class="eval-compare__table-card">
        <t-table class="eval-compare__table" :data="diff.items" :columns="columns" row-key="key" size="small" max-height="440">
          <template #score_delta="{ row }">
            <span
              v-if="row.score_delta !== null && row.score_delta !== undefined"
              class="eval-delta-pill"
              :class="deltaClass(row.score_delta)"
            >
              {{ formatSigned(row.score_delta) }}
            </span>
            <span v-else class="eval-muted">—</span>
          </template>
          <template #duration_delta="{ row }">
            <span class="eval-mono">{{ formatSigned(row.duration_delta_ms) }} ms</span>
          </template>
        </t-table>
      </div>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvalRunCompareResult } from '@/api/aiEvaluation'
import { formatScore } from './evalUtils'

const { t } = useI18n()

defineProps<{
  visible: boolean
  diff: EvalRunCompareResult | null
}>()

const emit = defineEmits<{ (e: 'close'): void }>()

const columns = computed(() => [
  { colKey: 'query', title: t('aiEvaluation.compare.colQuery'), ellipsis: true },
  {
    colKey: 'base_score',
    title: t('aiEvaluation.compare.colBaseScore'),
    width: 80,
    align: 'right' as const,
    cell: (_h: unknown, { row }: { row: { base_score?: number | null } }) => (row.base_score ? formatScore(row.base_score) : '—'),
  },
  {
    colKey: 'target_score',
    title: t('aiEvaluation.compare.colTargetScore'),
    width: 80,
    align: 'right' as const,
    cell: (_h: unknown, { row }: { row: { target_score?: number | null } }) => (row.target_score ? formatScore(row.target_score) : '—'),
  },
  { colKey: 'score_delta', title: t('aiEvaluation.compare.colScoreDelta'), width: 88, align: 'right' as const },
  { colKey: 'duration_delta', title: t('aiEvaluation.compare.colDurationDelta'), width: 100, align: 'right' as const },
])

function formatSigned(v?: number | null): string {
  if (v === null || v === undefined || Number.isNaN(v)) return '—'
  return v > 0 ? `+${v}` : `${v}`
}

function deltaClass(v?: number | null): string {
  if (!v) return ''
  return v > 0 ? 'is-up' : 'is-down'
}
</script>

<style scoped lang="less">
.eval-compare {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);
}

.eval-compare__summary {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 1px;
  background: var(--eval-hairline);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  overflow: hidden;

  @media (max-width: 640px) {
    grid-template-columns: 1fr;
  }
}

.eval-cmp-item {
  background: var(--eval-surface);
  padding: var(--app-space-3) var(--app-space-4);
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;

  .label {
    font-size: var(--app-text-xs);
    color: var(--td-text-color-placeholder);
  }
  .val {
    font-size: var(--app-text-base);
    font-weight: 600;
    color: var(--td-text-color-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .sub {
    font-size: var(--app-text-xs);
    color: var(--td-text-color-secondary);
  }
  .is-mono {
    font-family: var(--app-font-family-mono);
    font-variant-numeric: tabular-nums;
  }
}

.eval-cmp-delta-row {
  display: flex;
  align-items: center;
  min-height: 24px;
}

.eval-delta-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 44px;
  height: 22px;
  padding: 0 var(--app-space-2);
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface-subtle);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);

  &.is-up {
    color: var(--td-success-color-7);
    background: var(--td-success-color-1);
    border-color: var(--td-success-color-2);
  }
  &.is-down {
    color: var(--td-error-color-7);
    background: var(--td-error-color-1);
    border-color: var(--td-error-color-2);
  }
}

.eval-compare__table-card {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  overflow: hidden;
  background: var(--eval-surface);
}

.eval-compare__table {
  :deep(.t-table__header th) {
    background: var(--eval-canvas);
    font-size: var(--app-text-xs);
    font-weight: 500;
    color: var(--td-text-color-secondary);
    border-bottom: 1px solid var(--eval-hairline);
  }

  :deep(.t-table__body tr:last-child td) {
    border-bottom: 0;
  }
}

.eval-mono {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-secondary);
}

.eval-muted {
  color: var(--td-text-color-placeholder);
}
</style>
