<template>
  <section class="feishu-login" :aria-label="t('auth.feishu.title')">
    <h3>{{ t('auth.feishu.title') }}</h3>
    <p>{{ t('auth.feishu.hint') }}</p>
    <div v-if="error" role="alert" class="login-error">{{ error }}</div>
    <t-loading v-if="loading" size="small" :text="t('auth.feishu.loading')" />
    <iframe v-if="qrURL && !expired" ref="qrFrame" :src="qrURL" :title="t('auth.feishu.title')"
      width="300" height="300" frameborder="0" referrerpolicy="no-referrer" />
    <p v-if="expired" role="status">{{ t('auth.feishu.expired') }}</p>
    <t-button variant="text" :loading="loading" @click="loadQRCode">{{ t('auth.feishu.refresh') }}</t-button>
  </section>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { get } from '@/utils/request'
import { feishuScanTarget } from './feishuLoginPolicy'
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
    const auth = new URL(response.authorization_url)
    const qr = new URL(response.qr_url)
    if (auth.origin !== 'https://passport.feishu.cn' || qr.origin !== auth.origin) throw new Error('登录服务返回了无效地址')
    authorizationURL.value = auth.href
    qrURL.value = qr.href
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
.feishu-login iframe { max-width: 100%; display: block; margin: 0 auto; }
.feishu-login p { color: var(--td-text-color-secondary); margin: 12px 0; }
.login-error { color: var(--td-error-color); padding: 12px; }
</style>
