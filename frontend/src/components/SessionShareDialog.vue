<template>
  <t-dialog :visible="true" :header="t('sessionManagement.share')" :footer="false" width="min(460px, 95vw)"
    @close="emit('close')">
    <div class="share-dialog">
      <p class="share-title">{{ title }}</p>
      <div class="share-scope">
        <t-icon name="usergroup" aria-hidden="true" />
        <div><strong>{{ t('sessionManagement.shareScope') }}</strong><p>{{ t('sessionManagement.shareScopeHint') }}</p></div>
      </div>
      <p>{{ t('sessionManagement.snapshotHint') }}</p>
      <t-loading v-if="loading && !loaded" size="small" />
      <p v-if="error" role="alert" class="share-error">{{ error }}</p>
      <template v-if="loaded">
        <div v-if="link" class="share-link">
          <t-input :value="link" readonly :aria-label="t('sessionManagement.shareLink')" @focus="selectLink" />
          <t-button variant="outline" @click="copyLink">{{ t('sessionManagement.copyLink') }}</t-button>
        </div>
        <div class="share-actions">
          <template v-if="link">
            <t-button theme="danger" variant="text" :loading="loading" @click="changeShare(false)">
              {{ t('sessionManagement.stopSharing') }}
            </t-button>
            <RouterLink :to="previewPath" target="_blank" rel="noopener noreferrer">{{ t('sessionManagement.previewShare') }}</RouterLink>
          </template>
          <t-button v-else :loading="loading" @click="changeShare(true)">{{ t('sessionManagement.createShare') }}</t-button>
        </div>
      </template>
      <t-button v-else-if="!loading" variant="outline" @click="loadShare">{{ t('common.retry') }}</t-button>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { createSessionShare, fetchSessionShare, revokeSessionShare, type SessionShareInfo } from '@/api/chat/sessionShare'
import { copyToClipboard } from '@/utils/clipboard'

const props = defineProps<{ sessionId: string; title: string }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const router = useRouter()
const share = ref<SessionShareInfo | null>(null)
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const previewPath = computed(() => `/share/chat/${share.value?.id ?? ''}`)
const link = computed(() => share.value ? new URL(router.resolve(previewPath.value).href, window.location.origin).href : '')
let active = true

async function loadShare() {
  loading.value = true
  error.value = ''
  try {
    const response = await fetchSessionShare(props.sessionId)
    if (!active) return
    if (!response.success) throw new Error('share state unavailable')
    share.value = response.data
    loaded.value = true
  } catch {
    if (active) error.value = t('sessionManagement.shareFailed')
  } finally {
    if (active) loading.value = false
  }
}

async function changeShare(enable: boolean) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    if (enable) {
      const response = await createSessionShare(props.sessionId)
      if (!response.success) throw new Error('share creation failed')
      if (active) share.value = response.data
    } else {
      const response = await revokeSessionShare(props.sessionId)
      if (!response.success) throw new Error('share revocation failed')
      if (active) {
        share.value = null
        MessagePlugin.success(t('sessionManagement.sharingStopped'))
      }
    }
  } catch (cause) {
    if (active) error.value = t(enable && (cause as { status?: number }).status === 400
      ? 'sessionManagement.snapshotTooLarge' : 'sessionManagement.shareFailed')
  } finally {
    if (active) loading.value = false
  }
}

function selectLink(_value: string, context: { e: FocusEvent }) {
  if (context.e.target instanceof HTMLInputElement) context.e.target.select()
}

async function copyLink() {
  if (await copyToClipboard(link.value)) MessagePlugin.success(t('sessionManagement.linkCopied'))
  else MessagePlugin.error(t('sessionManagement.linkCopyFailed'))
}

onMounted(loadShare)
onBeforeUnmount(() => { active = false })
</script>

<style scoped>
.share-dialog { display: grid; gap: 14px; color: var(--td-text-color-secondary); }
.share-dialog p { margin: 0; overflow-wrap: anywhere; }
.share-title, .share-scope strong { color: var(--td-text-color-primary); }
.share-scope { display: flex; align-items: flex-start; gap: 10px; padding: 12px; border-radius: var(--app-radius-sm); background: var(--td-bg-color-secondarycontainer); }
.share-scope > .t-icon { flex-shrink: 0; margin-top: 3px; }
.share-scope p { margin-top: 4px; }
.share-link, .share-actions { display: flex; align-items: center; gap: 8px; }
.share-link > :first-child { flex: 1; min-width: 0; }
.share-actions { flex-wrap: wrap; justify-content: space-between; }
.share-error { color: var(--td-error-color); }
</style>
