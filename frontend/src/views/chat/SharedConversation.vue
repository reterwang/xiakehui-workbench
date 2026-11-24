<template>
  <main class="shared-chat">
    <header class="shared-nav">
      <RouterLink :to="{ name: 'globalCreatChat' }">{{ t('sessionManagement.backToChats') }}</RouterLink>
      <span v-if="conversation">{{ t('sessionManagement.readOnlyShare') }}</span>
    </header>
    <section v-if="conversation" class="shared-content" :aria-label="t('sessionManagement.readOnlyShare')">
      <h1>{{ conversation.title || t('menu.newSession') }}</h1>
      <p class="shared-meta"><time :datetime="conversation.shared_at">{{ sharedAt }}</time> · {{ t('sessionManagement.snapshotTextOnly') }}</p>
      <t-button variant="outline" size="small" @click="copyLink">{{ t('sessionManagement.copyLink') }}</t-button>
      <p v-if="!conversation.messages.length" class="shared-meta">{{ t('sessionManagement.emptySnapshot') }}</p>
      <article v-for="(message, index) in conversation.messages" :key="index" class="shared-message" :class="`shared-message--${message.role}`">
        <strong>{{ t(message.role === 'user' ? 'chatHeader.markdown.user' : 'chatHeader.markdown.assistant') }}</strong>
        <p>{{ message.content }}</p>
      </article>
    </section>
    <section v-else class="shared-content" aria-live="polite">
      <t-loading v-if="loading" size="small" />
      <template v-else>
        <h1>{{ t('sessionManagement.shareUnavailable') }}</h1>
        <p>{{ t(unavailable ? 'sessionManagement.shareUnavailableHint' : 'sessionManagement.shareFailed') }}</p>
        <t-button v-if="!unavailable" variant="outline" @click="reload++">{{ t('common.retry') }}</t-button>
      </template>
    </section>
  </main>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { readSessionShare, type SharedConversation } from '@/api/chat/sessionShare'
import { useAuthStore } from '@/stores/auth'
import { copyToClipboard } from '@/utils/clipboard'

const route = useRoute()
const auth = useAuthStore()
const { t, locale } = useI18n()
const conversation = ref<SharedConversation | null>(null)
const loading = ref(true)
const unavailable = ref(false)
const reload = ref(0)

const sharedAt = computed(() => conversation.value
  ? new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(conversation.value.shared_at))
  : '')

watch([() => route.params.shareId, () => auth.currentUserId, () => auth.effectiveTenantId, reload], async ([shareId, userId], _, onCleanup) => {
  let active = true
  onCleanup(() => { active = false })
  conversation.value = null
  unavailable.value = false
  if (typeof shareId !== 'string' || !shareId || !userId) {
    loading.value = false
    return
  }
  loading.value = true
  try {
    const response = await readSessionShare(shareId)
    if (!response.success) throw new Error('share unavailable')
    if (active) conversation.value = response.data
  } catch (error) {
    if (active) unavailable.value = [403, 404].includes((error as { status: number }).status)
  } finally {
    if (active) loading.value = false
  }
}, { immediate: true, flush: 'sync' })

async function copyLink() {
  if (await copyToClipboard(window.location.href)) MessagePlugin.success(t('sessionManagement.linkCopied'))
  else MessagePlugin.error(t('sessionManagement.linkCopyFailed'))
}
</script>

<style scoped>
.shared-chat { box-sizing: border-box; min-height: 100dvh; background: var(--td-bg-color-container); color: var(--td-text-color-primary); }
.shared-nav { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px clamp(16px, 4vw, 36px); border-bottom: 1px solid var(--td-component-stroke); color: var(--td-text-color-secondary); }
.shared-content { max-width: 800px; margin: 0 auto; padding: 28px clamp(16px, 4vw, 32px) 60px; overflow-wrap: anywhere; }
.shared-content h1 { margin: 0; font-size: 24px; }
.shared-meta { color: var(--td-text-color-secondary); }
.shared-message { margin-top: 18px; padding: 14px 16px; border-radius: var(--app-radius-sm); }
.shared-message--user { background: var(--td-bg-color-secondarycontainer); }
.shared-message strong { color: var(--td-text-color-secondary); }
.shared-message p { margin: 6px 0 0; white-space: pre-wrap; line-height: 1.65; }
</style>
