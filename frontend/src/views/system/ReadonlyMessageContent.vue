<template>
  <div v-if="role === 'assistant'" :key="tenantId" ref="root" class="readonly-message-content markdown-content" v-html="html" @click="previewImage" />
  <div v-else class="readonly-message-text">{{ content }}</div>
  <PicturePreview v-if="imageURL" :review-img="true" :review-url="imageURL" @close-pre-img="imageURL = ''" />
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import 'katex/dist/katex.min.css'
import PicturePreview from '@/components/picture-preview.vue'
import { createChatMarkdownRenderer, renderChatMarkdown } from '@/utils/chatMarkdownRenderer'
import type { CitationKnowledgeRef } from '@/utils/citationMarkdown'
import { createMermaidCodeRenderer, enhanceMarkdownContainer } from '@/utils/mermaidShared'
import { createSafeImage, hydrateProtectedFileImages, isValidImageURL, protectProviderImageSrcInHTML, safeMarkdownToHTML, sanitizeMarkdownHTML } from '@/utils/security'

const props = defineProps<{
  content?: string
  role: string
  tenantId: string
  knowledgeReferences?: CitationKnowledgeRef[]
}>()
const root = ref<HTMLElement | null>(null), imageURL = ref('')
const renderer = createChatMarkdownRenderer({
  codeRenderer: createMermaidCodeRenderer('readonly-message'),
  imageRenderer: ({ href, text, title }) => createSafeImage(href, text, title || ''),
  isValidImageUrl: isValidImageURL,
})
const html = computed(() => props.role === 'assistant' ? renderChatMarkdown(props.content, {
  renderer,
  escapeMarkdown: safeMarkdownToHTML,
  // A source-only blob cached by another workspace is not sufficient here.
  // Hydration below uses the complete authenticated request as its cache key.
  sanitizeHtml: html => sanitizeMarkdownHTML(protectProviderImageSrcInHTML(html, false)),
  streaming: false,
  knowledgeReferences: props.knowledgeReferences,
}) : '')

function previewImage(event: MouseEvent) {
  const image = event.target
  if (!(image instanceof HTMLImageElement) || image.hasAttribute('data-img-loading')) return
  imageURL.value = image.currentSrc || image.src
  event.preventDefault()
}

let generation = 0
watch([html, () => props.tenantId], async () => {
  const current = ++generation
  imageURL.value = ''
  await nextTick()
  if (current !== generation || !root.value) return
  // Scope only this file request to the viewed workspace. The existing /files
  // endpoint still authenticates the administrator and checks file ownership;
  // the signed-in user's active workspace is never changed.
  await Promise.allSettled([
    hydrateProtectedFileImages(root.value, { mode: 'tenant', tenantId: props.tenantId }),
    enhanceMarkdownContainer(root.value),
  ])
}, { immediate: true, flush: 'post' })
onBeforeUnmount(() => { ++generation })
</script>

<style scoped lang="less">
@import '../../components/css/chat-markdown.less';
@import '../../components/css/chat-citations.less';
.readonly-message-content {
  min-width: 0;
  overflow-wrap: anywhere;
  .chat-markdown-typography();
  .chat-citation-pills();
}
.readonly-message-text { white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.8; }
</style>
