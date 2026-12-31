<template>
  <div class="eval-rag">
    <div class="eval-rag__stats">
      <div class="eval-rag__stat">
        <span class="label">{{ t('aiEvaluation.rag.initialHits') }}</span>
        <span class="val">{{ detail.total_initial_hits }}</span>
      </div>
      <div class="eval-rag__stat">
        <span class="label">{{ t('aiEvaluation.rag.vectorKeyword') }}</span>
        <span class="val">{{ detail.vector_hits }} / {{ detail.keyword_hits }}</span>
      </div>
      <div class="eval-rag__stat">
        <span class="label">{{ t('aiEvaluation.rag.kept') }}</span>
        <span class="val is-ok">{{ detail.kept_after_filter }}</span>
      </div>
      <div class="eval-rag__stat">
        <span class="label">{{ t('aiEvaluation.rag.dropped') }}</span>
        <span class="val is-muted">{{ detail.filtered_out_count }}</span>
      </div>
      <div v-if="detail.top_score" class="eval-rag__stat">
        <span class="label">{{ t('aiEvaluation.rag.topAvgScore') }}</span>
        <span class="val">{{ detail.top_score.toFixed(3) }} / {{ (detail.avg_score || 0).toFixed(3) }}</span>
      </div>
    </div>

    <div v-for="(note, idx) in detail.notes || []" :key="idx" class="eval-rag__note">
      {{ note }}
    </div>

    <div class="eval-rag__tabs">
      <button
        v-if="hasRerank"
        type="button"
        class="eval-rag__tab"
        :class="{ 'is-active': activeTab === 'rerank' }"
        @click="activeTab = 'rerank'"
      >
        {{ t('aiEvaluation.rag.tabRerank') }} <span class="cnt">{{ detail.rerank_comparisons?.length || 0 }}</span>
      </button>
      <button
        type="button"
        class="eval-rag__tab"
        :class="{ 'is-active': activeTab === 'kept' }"
        @click="activeTab = 'kept'"
      >
        {{ t('aiEvaluation.rag.tabKept') }} <span class="cnt">{{ keptHits.length }}</span>
      </button>
      <button
        type="button"
        class="eval-rag__tab"
        :class="{ 'is-active': activeTab === 'dropped' }"
        @click="activeTab = 'dropped'"
      >
        {{ t('aiEvaluation.rag.tabDropped') }} <span class="cnt">{{ detail.filtered_out_hits?.length || 0 }}</span>
      </button>
    </div>

    <div v-if="activeTab === 'rerank' && hasRerank" class="eval-rag__list">
      <div
        v-for="item in detail.rerank_comparisons || []"
        :key="`${item.chunk_id}-${item.before_rank}`"
        class="eval-rag__row"
        :class="{ 'is-dropped': item.decision === 'dropped' }"
      >
        <div class="eval-rag__row-head">
          <div class="eval-rag__ranks">
            <span class="rank-num">#{{ item.before_rank }}</span>
            <span class="arrow">→</span>
            <span v-if="item.after_rank" class="rank-num is-after">#{{ item.after_rank }}</span>
            <span v-else class="eval-rag__drop-tag">{{ t('aiEvaluation.rag.droppedTag') }}</span>
            <span v-if="item.rank_delta && item.rank_delta > 0" class="delta is-up">↑{{ item.rank_delta }}</span>
            <span v-else-if="item.rank_delta && item.rank_delta < 0" class="delta is-down">↓{{ Math.abs(item.rank_delta) }}</span>
          </div>
          <div class="eval-rag__scores">
            <span>{{ t('aiEvaluation.rag.retrievalScore') }} {{ item.retrieval_score.toFixed(4) }}</span>
            <span v-if="item.rerank_score">{{ t('aiEvaluation.rag.rerankScore') }} {{ item.rerank_score.toFixed(4) }}</span>
          </div>
        </div>
        <div class="eval-rag__title">{{ item.knowledge_title || item.knowledge_id || item.chunk_id }}</div>
        <div v-if="item.reason" class="eval-rag__reason">{{ item.reason }}</div>
        <div v-if="item.preview" class="eval-rag__preview">{{ item.preview }}</div>
      </div>
    </div>

    <div v-else-if="activeTab === 'kept'" class="eval-rag__list">
      <div v-if="!keptHits.length" class="eval-rag__empty">{{ t('aiEvaluation.rag.noKeptHits') }}</div>
      <div v-for="(hit, idx) in keptHits" :key="`${hit.chunk_id}-${idx}`" class="eval-rag__row">
        <div class="eval-rag__row-head">
          <div class="eval-rag__ranks">
            <span class="rank-num">#{{ hit.rank || idx + 1 }}</span>
            <span v-if="hit.retriever" class="eval-rag__meta-text">{{ hit.retriever }}</span>
            <span v-if="hit.source_type" class="eval-rag__meta-text">{{ hit.source_type }}</span>
          </div>
          <div class="eval-rag__scores">
            <span>{{ t('aiEvaluation.rag.score') }} {{ hit.score.toFixed(4) }}</span>
            <span v-if="hit.vector_score">{{ t('aiEvaluation.rag.vectorScore') }} {{ hit.vector_score.toFixed(4) }}</span>
          </div>
        </div>
        <div class="eval-rag__title">{{ hit.knowledge_title || hit.knowledge_id || hit.chunk_id }}</div>
        <div v-if="hit.preview" class="eval-rag__preview">{{ hit.preview }}</div>
      </div>
    </div>

    <div v-else class="eval-rag__list">
      <div v-if="!detail.filtered_out_hits?.length" class="eval-rag__empty">
        {{ t('aiEvaluation.rag.noDroppedHits') }}
      </div>
      <div v-for="(hit, idx) in detail.filtered_out_hits" :key="`${hit.chunk_id}-${idx}`" class="eval-rag__row is-dropped">
        <div class="eval-rag__row-head">
          <div class="eval-rag__ranks">
            <span class="rank-num">{{ t('aiEvaluation.rag.poolRank') }}#{{ hit.rank || idx + 1 }}</span>
            <span class="eval-rag__drop-tag">{{ hit.decision || 'dropped' }}</span>
          </div>
          <div class="eval-rag__scores">
            <span>{{ t('aiEvaluation.rag.score') }} {{ hit.score.toFixed(4) }}</span>
          </div>
        </div>
        <div class="eval-rag__title">{{ hit.knowledge_title || hit.knowledge_id || hit.chunk_id }}</div>
        <div v-if="hit.reason" class="eval-rag__reason">{{ hit.reason }}</div>
        <div v-if="hit.preview" class="eval-rag__preview">{{ hit.preview }}</div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvalRagDetail } from '@/api/aiEvaluation'

const { t } = useI18n()

const props = defineProps<{
  detail: EvalRagDetail
}>()

const hasRerank = computed(() => (props.detail.rerank_comparisons?.length || 0) > 0)
const activeTab = ref<'rerank' | 'kept' | 'dropped'>(hasRerank.value ? 'rerank' : 'kept')

watch(hasRerank, (v) => {
  if (v) activeTab.value = 'rerank'
})

const keptHits = computed(() => props.detail.final_hits?.length ? props.detail.final_hits : (props.detail.initial_hits || []))
</script>

<style scoped lang="less">
.eval-rag {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-3);
}

.eval-rag__stats {
  display: flex;
  flex-wrap: wrap;
  border-radius: var(--app-radius-md);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-surface);
  overflow: hidden;
}

.eval-rag__stat {
  flex: 1 1 100px;
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: var(--app-space-3) var(--app-space-4);
  border-right: 1px solid var(--eval-hairline);

  &:last-child {
    border-right: 0;
  }

  .label {
    font-size: var(--app-text-2xs);
    color: var(--td-text-color-placeholder);
  }
  .val {
    font-family: var(--app-font-family-mono);
    font-variant-numeric: tabular-nums;
    font-size: var(--app-text-lg);
    font-weight: 600;
    color: var(--td-text-color-primary);

    &.is-ok {
      color: var(--td-brand-color-6);
    }
    &.is-muted {
      color: var(--td-text-color-secondary);
    }
  }
}

.eval-rag__note {
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--eval-hairline);
  border-left: 2px solid var(--td-gray-color-6);
  border-radius: var(--app-radius-xs);
  background: var(--eval-canvas);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
}

.eval-rag__tabs {
  display: flex;
  gap: var(--app-space-5);
  border-bottom: 1px solid var(--eval-hairline);
}

.eval-rag__tab {
  position: relative;
  height: 36px;
  padding: 0;
  border: 0;
  background: transparent;
  font-family: var(--app-font-family);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 6px;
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
    }

    .cnt {
      color: var(--td-text-color-primary);
      border-color: var(--eval-hairline-strong);
    }
  }

  .cnt {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 18px;
    height: 16px;
    padding: 0 5px;
    border-radius: var(--app-radius-pill);
    border: 1px solid var(--eval-hairline);
    background: var(--eval-surface-subtle);
    font-family: var(--app-font-family-mono);
    font-variant-numeric: tabular-nums;
    font-size: var(--app-text-2xs);
    color: var(--td-text-color-placeholder);
  }
}

.eval-rag__list {
  display: flex;
  flex-direction: column;
  gap: var(--app-space-2);
  max-height: 460px;
  overflow-y: auto;
  padding-right: 2px;
}

.eval-rag__empty {
  padding: var(--app-space-6);
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  border: 1px dashed var(--eval-hairline-strong);
  border-radius: var(--app-radius-md);
  background: var(--eval-canvas);
}

.eval-rag__row {
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--eval-hairline);
  border-radius: var(--app-radius-md);
  background: var(--eval-surface);
  display: flex;
  flex-direction: column;
  gap: 6px;
  transition: border-color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--eval-hairline-strong);
  }

  &.is-dropped {
    background: var(--eval-canvas);
    opacity: 0.78;
  }
}

.eval-rag__row-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
}

.eval-rag__ranks {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.rank-num {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border-radius: var(--app-radius-xs);
  border: 1px solid var(--eval-hairline);
  background: var(--eval-canvas);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);

  &.is-after {
    color: var(--td-text-color-primary);
    border-color: var(--eval-hairline-strong);
    background: var(--eval-surface-subtle);
    font-weight: 600;
  }
}

.arrow {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-xs);
}

.delta {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  font-weight: 500;

  &.is-up {
    color: var(--td-success-color-7);
    background: var(--td-success-color-1);
  }
  &.is-down {
    color: var(--td-warning-color-7);
    background: var(--td-warning-color-1);
  }
}

.eval-rag__drop-tag {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-error-color-1);
  border: 1px solid var(--td-error-color-2);
  font-size: var(--app-text-2xs);
  color: var(--td-error-color-7);
}

.eval-rag__meta-text {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 6px;
  border-radius: var(--app-radius-xs);
  background: var(--eval-surface-subtle);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.eval-rag__scores {
  display: flex;
  flex-wrap: wrap;
  gap: var(--app-space-3);
  font-family: var(--app-font-family-mono);
  font-variant-numeric: tabular-nums;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.eval-rag__title {
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);
}

.eval-rag__reason {
  padding: 4px var(--app-space-2);
  border-left: 2px solid var(--td-error-color);
  border-radius: var(--app-radius-xs);
  background: var(--td-error-color-1);
  font-size: var(--app-text-xs);
  color: var(--td-error-color-7);
}

.eval-rag__preview {
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-sm);
  background: var(--eval-canvas);
  border: 1px solid var(--eval-hairline);
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
