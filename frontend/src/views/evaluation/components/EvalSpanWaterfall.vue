<template>
  <div class="eval-wf">
    <div v-if="!rows.length" class="eval-wf__empty">
      {{ t('aiEvaluation.waterfall.empty') }}
    </div>
    <template v-else>
      <div class="eval-wf__card">
        <div class="eval-wf__head">
          <span>{{ t('aiEvaluation.waterfall.spanNode') }}</span>
          <span class="eval-wf__axis">
            <span>0 ms</span>
            <span>{{ formatDuration(totalSpanMs / 2) }}</span>
            <span>{{ formatDuration(totalSpanMs) }}</span>
          </span>
        </div>
        <div class="eval-wf__list">
          <div
            v-for="row in rows"
            :key="row.span.span_id"
            role="button"
            tabindex="0"
            class="eval-wf__row"
            :class="{ 'is-selected': activeSpan?.span_id === row.span.span_id, 'is-error': !!row.span.error }"
            @click="selectedId = row.span.span_id"
            @keydown.self.enter.prevent="selectedId = row.span.span_id"
            @keydown.self.space.prevent="selectedId = row.span.span_id"
          >
            <span class="eval-wf__label" :style="{ paddingLeft: `${8 + row.depth * 16}px` }">
              <button
                v-if="row.hasChildren"
                type="button"
                class="eval-wf__toggle"
                :class="{ 'is-expanded': !row.isCollapsed }"
                :aria-expanded="!row.isCollapsed"
                @click.stop="toggleCollapse(row.span.span_id)"
              >
                <svg viewBox="0 0 12 12" width="12" height="12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                  <path d="M4.5 2.5L8 6L4.5 9.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
              <span v-else class="eval-wf__spacer" aria-hidden="true" />
              <span class="eval-wf__dot" :class="`dot-${row.span.obs_type}`" />
              <span class="eval-wf__name" :title="row.span.name">{{ row.span.name }}</span>
              <span v-if="row.hasChildren && row.isCollapsed" class="eval-wf__child-count">+{{ row.descendantCount }}</span>
              <span class="eval-wf__dur">{{ formatDuration(row.span.duration_ms) }}</span>
            </span>
            <span class="eval-wf__track">
              <span class="eval-wf__gridline is-mid" aria-hidden="true" />
              <span
                class="eval-wf__bar"
                :class="`bar-${row.span.obs_type}`"
                :style="{ left: `${row.leftPct}%`, width: `${row.widthPct}%` }"
              />
            </span>
          </div>
        </div>
      </div>

      <div v-if="activeSpan" class="eval-wf__detail">
        <div class="eval-wf__detail-head">
          <span class="eval-wf__detail-name">{{ activeSpan.name }}</span>
          <div class="eval-wf__badges">
            <span class="eval-wf__badge">{{ activeSpan.model || activeSpan.obs_type }}</span>
            <span v-if="activeSpan.ttft_ms" class="eval-wf__badge">TTFT {{ formatDuration(activeSpan.ttft_ms) }}</span>
            <span v-if="activeSpan.usage?.total" class="eval-wf__badge">{{ activeSpan.usage.total }} tok</span>
            <span v-if="activeSpan.truncated" class="eval-wf__badge is-warn">{{ t('aiEvaluation.waterfall.truncated') }}</span>
          </div>
        </div>
        <div v-if="activeSpan.error" class="eval-wf__error">{{ activeSpan.error }}</div>
        <div class="eval-wf__grid">
          <div v-if="activeSpan.input !== undefined" class="eval-wf__io">
            <div class="eval-wf__sub">{{ t('aiEvaluation.inspector.input') }}</div>
            <pre class="eval-pre">{{ formatPrettyJson(activeSpan.input) }}</pre>
          </div>
          <div v-if="activeSpan.output !== undefined" class="eval-wf__io">
            <div class="eval-wf__sub">{{ t('aiEvaluation.inspector.output') }}</div>
            <pre class="eval-pre">{{ formatPrettyJson(activeSpan.output) }}</pre>
          </div>
          <div v-if="activeSpan.metadata" class="eval-wf__io">
            <div class="eval-wf__sub">{{ t('aiEvaluation.inspector.metadata') }}</div>
            <pre class="eval-pre">{{ formatPrettyJson(activeSpan.metadata) }}</pre>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RecordedSpan } from '@/api/aiEvaluation'
import { formatDuration, formatPrettyJson } from '../evalUtils'

const { t } = useI18n()

const props = defineProps<{
  spans: RecordedSpan[]
}>()

const selectedId = ref('')
const collapsedIds = ref<Set<string>>(new Set())

watch(
  () => props.spans,
  () => {
    collapsedIds.value = new Set()
  },
)

function toggleCollapse(spanId: string) {
  const next = new Set(collapsedIds.value)
  if (next.has(spanId)) next.delete(spanId)
  else next.add(spanId)
  collapsedIds.value = next
}

const timing = computed(() => {
  const list = props.spans || []
  let minStart = Infinity
  let maxEnd = 0
  for (const s of list) {
    const st = Date.parse(s.start_time)
    if (!Number.isNaN(st)) {
      if (st < minStart) minStart = st
      const ed = s.end_time ? Date.parse(s.end_time) : st + (s.duration_ms || 0)
      if (!Number.isNaN(ed) && ed > maxEnd) maxEnd = ed
    }
  }
  const total = minStart < Infinity && maxEnd > minStart ? maxEnd - minStart : Math.max(1, ...list.map((s) => s.duration_ms || 0))
  return { minStart: minStart < Infinity ? minStart : 0, total }
})

const totalSpanMs = computed(() => timing.value.total)

const rows = computed(() => {
  const list = props.spans || []
  if (!list.length) return []
  const byParent = new Map<string, RecordedSpan[]>()
  const known = new Set(list.map((s) => s.span_id))
  const roots: RecordedSpan[] = []

  for (const s of list) {
    if (!s.parent_span_id || !known.has(s.parent_span_id)) {
      roots.push(s)
    } else {
      const arr = byParent.get(s.parent_span_id) || []
      arr.push(s)
      byParent.set(s.parent_span_id, arr)
    }
  }

  const countDescendants = (spanId: string): number => {
    const children = byParent.get(spanId) || []
    let total = children.length
    for (const ch of children) {
      total += countDescendants(ch.span_id)
    }
    return total
  }

  const out: Array<{
    span: RecordedSpan
    depth: number
    leftPct: number
    widthPct: number
    hasChildren: boolean
    descendantCount: number
    isCollapsed: boolean
  }> = []
  const visit = (s: RecordedSpan, depth: number) => {
    const st = Date.parse(s.start_time)
    const offset = !Number.isNaN(st) ? Math.max(0, st - timing.value.minStart) : 0
    const dur = Math.max(0, s.duration_ms || 0)
    const leftPct = Math.min(98, (offset / timing.value.total) * 100)
    const widthPct = Math.max(1.5, Math.min(100 - leftPct, (dur / timing.value.total) * 100))
    const children = byParent.get(s.span_id) || []
    const hasChildren = children.length > 0
    const isCollapsed = hasChildren && collapsedIds.value.has(s.span_id)
    const descendantCount = hasChildren ? countDescendants(s.span_id) : 0
    out.push({ span: s, depth, leftPct, widthPct, hasChildren, descendantCount, isCollapsed })
    if (hasChildren && !isCollapsed) {
      for (const ch of children) {
        visit(ch, depth + 1)
      }
    }
  }
  for (const r of roots) visit(r, 0)
  return out
})

const activeSpan = computed(() => (props.spans || []).find((s) => s.span_id === selectedId.value) || props.spans?.[0] || null)
</script>

<style scoped lang="less">
.eval-wf {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-4);
}

.eval-wf__empty {
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
  padding: var(--app-space-8) var(--app-space-4);
  text-align: center;
  border: 1px dashed var(--eval-hairline-strong);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
}

.eval-wf__card {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  overflow: hidden;
  background: var(--eval-surface);
}

.eval-wf__head {
  display: grid;
  grid-template-columns: 52% 48%;
  align-items: center;
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
  padding: var(--app-space-2) var(--app-space-3);
  background: var(--eval-canvas);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-wf__axis {
  display: flex;
  justify-content: space-between;
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.eval-wf__list {
  display: flex;
  flex-direction: column;
}

.eval-wf__row {
  position: relative;
  width: 100%;
  display: grid;
  grid-template-columns: 52% 48%;
  align-items: center;
  height: 34px;
  padding: 0 var(--app-space-3) 0 0;
  border: 0;
  border-bottom: 1px solid var(--eval-hairline);
  background: transparent;
  cursor: pointer;
  text-align: left;
  transition: background-color var(--app-motion-fast) ease;

  &:last-child {
    border-bottom: 0;
  }

  &:hover {
    background: var(--eval-surface-hover);
  }
  &.is-selected {
    background: var(--eval-surface-subtle);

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
  &.is-error .eval-wf__name {
    color: var(--td-error-color-7);
  }
}

.eval-wf__label {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding-right: var(--app-space-3);
}

.eval-wf__toggle,
.eval-wf__spacer {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}

.eval-wf__toggle {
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

.eval-wf__child-count {
  flex-shrink: 0;
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.eval-wf__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--td-gray-color-6);

  &.dot-generation {
    background: var(--td-brand-color);
  }
  &.dot-trace {
    background: var(--td-text-color-primary);
  }
}

.eval-wf__name {
  flex: 1;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  color: var(--td-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.eval-wf__dur {
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
  flex-shrink: 0;
}

.eval-wf__track {
  position: relative;
  height: 8px;
  background: var(--eval-surface-subtle);
  border-radius: var(--app-radius-pill);
  overflow: hidden;
}

.eval-wf__gridline {
  position: absolute;
  top: 0;
  bottom: 0;
  width: 1px;
  background: var(--eval-hairline-strong);
  opacity: 0.45;

  &.is-mid {
    left: 50%;
  }
}

.eval-wf__bar {
  position: absolute;
  top: 0;
  bottom: 0;
  border-radius: var(--app-radius-pill);
  background: var(--td-gray-color-7);

  &.bar-generation {
    background: var(--td-brand-color);
  }
  &.bar-trace {
    background: var(--td-text-color-secondary);
  }
}

.eval-wf__detail {
  padding: var(--app-space-4);
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.eval-wf__detail-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.eval-wf__detail-name {
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-sm);
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.eval-wf__badges {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.eval-wf__badge {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 7px;
  border-radius: var(--app-radius-pill);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);

  &.is-warn {
    color: var(--td-warning-color-7);
    background: var(--td-warning-color-1);
    border-color: var(--td-warning-color-2);
  }
}

.eval-wf__error {
  padding: var(--app-space-2) var(--app-space-3);
  border-left: 2px solid var(--td-error-color);
  border-radius: var(--app-radius-xs);
  background: var(--td-error-color-1);
  color: var(--td-error-color-7);
  font-size: var(--app-text-sm);
}

.eval-wf__grid {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.eval-wf__io {
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-surface);
  overflow: hidden;
}

.eval-wf__sub {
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
  padding: var(--app-space-3);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-xs);
  line-height: 1.55;
  max-height: 220px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--td-text-color-primary);
}
</style>
