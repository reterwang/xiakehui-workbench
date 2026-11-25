<template>
  <section class="feishu-login" :aria-label="t('auth.feishu.title')">
    <div class="qr-panel" :aria-busy="loading">
      <t-loading v-if="loading" size="small" :text="t('auth.feishu.loading')" />
      <iframe v-if="qrURL && !expired" ref="qrFrame" :src="qrURL" :title="t('auth.feishu.title')"
        width="300" height="300" frameborder="0" referrerpolicy="no-referrer" />
      <div v-if="error || expired" class="qr-status" :role="error ? 'alert' : 'status'">
        <t-icon :name="error ? 'error-circle' : 'time'" size="32px" />
        <p>{{ error || t('auth.feishu.expired') }}</p>
      </div>
    </div>
    <t-button variant="text" theme="primary" :loading="loading" @click="loadQRCode">
      <template #icon><t-icon name="refresh" /></template>
      {{ t('auth.feishu.refresh') }}
    </t-button>
  </section>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { get } from '@/utils/request'
import { feishuQRCodeURLs, feishuScanTarget } from './feishuLoginPolicy'
const { t } = useI18n()

const qrFrame = ref<HTMLIFrameElement>()
const qrURL = ref('')
const authorizationURL = ref('')
const loading = ref(false)
const error = ref('')
const expired = ref(false)
let expiryTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false

async function loadQRCode() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  expired.value = false
  qrURL.value = ''
  authorizationURL.value = ''
  clearTimeout(expiryTimer)
  try {
    const response = await get('/api/v1/auth/feishu/url') as any
    if (disposed) return
    const urls = feishuQRCodeURLs(response.authorization_url, response.qr_url)
    if (!urls) throw new Error('登录服务返回了无效地址')
    authorizationURL.value = urls.authorizationURL
    qrURL.value = urls.qrURL
    expiryTimer = setTimeout(() => { expired.value = true; authorizationURL.value = '' }, 9 * 60 * 1000)
  } catch {
    if (!disposed) error.value = t('auth.feishu.loadError')
  } finally {
    loading.value = false
  }
}

function onScan(event: MessageEvent) {
  if (event.source !== qrFrame.value?.contentWindow || expired.value) return
  const target = feishuScanTarget(event.origin, event.data, authorizationURL.value)
  if (target) window.location.assign(target)
}

onMounted(() => { window.addEventListener('message', onScan); loadQRCode() })
onBeforeUnmount(() => { disposed = true; clearTimeout(expiryTimer); window.removeEventListener('message', onScan) })
</script>

<style scoped>
.feishu-login { text-align: center; }
.qr-panel {
  width: min(300px, 100%);
  min-height: 300px;
  margin: 0 auto 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--td-component-stroke);
  border-radius: 12px;
  overflow: hidden;
  background: #fff;
}
.qr-panel iframe { max-width: 100%; display: block; }
.qr-status { padding: 24px; color: var(--td-text-color-secondary); }
.qr-status p { margin: 12px 0 0; font-size: var(--app-text-base); line-height: 1.6; }
</style>
