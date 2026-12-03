<template>
  <article class="feishu-connection" :aria-busy="busy">
    <section class="feishu-card">
      <div class="feishu-heading">
        <h3>{{ t('feishuConnection.personal') }}</h3>
        <t-tag :theme="connectionTheme" variant="light">
          {{ t(connectionLabel) }}
        </t-tag>
      </div>
      <p>{{ t('feishuConnection.hint') }}</p>
      <dl v-if="status" class="feishu-status">
        <div v-if="status.account_name"><dt>{{ t('feishuConnection.account') }}</dt><dd>{{ status.account_name }}</dd></div>
        <div><dt>{{ t('feishuConnection.cli') }}</dt><dd>{{ t(status.cli_ready ? 'feishuConnection.ready' : 'feishuConnection.offline') }}</dd></div>
      </dl>
      <p>{{ t('feishuConnection.allAuthorization') }}</p>
      <p v-if="status?.required_scopes?.length && !status.scope_check_error">{{ t('feishuConnection.coverage', {
        granted: confirmedScopeCount, total: status.required_scopes.length,
      }) }}</p>
      <p v-if="status?.authorized && !status.authorization_complete" class="feishu-warning" role="status">
        {{ t('feishuConnection.fullRequired') }}
      </p>
      <p v-if="status?.scope_check_error" class="feishu-warning" role="status">{{ status.scope_check_error }}</p>
      <div v-if="status?.application_missing_scopes?.length" class="feishu-warning" role="status">
        <p>{{ t('feishuConnection.appMissing', { count: status.application_missing_scopes.length }) }}</p>
        <t-button variant="outline" @click="downloadPermissions">{{ t('feishuConnection.downloadPermissions') }}</t-button>
      </div>
      <p>{{ t('feishuConnection.reuse') }}</p>
      <p v-if="status && !status.enabled" role="status">{{ t('feishuConnection.unavailable') }}</p>
      <div class="feishu-actions">
        <t-button :loading="starting" :disabled="busy || !status?.enabled" @click="connect">
          {{ t(status?.authorization_complete ? 'feishuConnection.renewAll' : 'feishuConnection.authorizeAll') }}
        </t-button>
        <t-button variant="outline" :disabled="busy" @click="refresh">{{ t('feishuConnection.refresh') }}</t-button>
        <t-popconfirm v-if="status?.authorized || pending" theme="warning" :content="t('feishuConnection.disconnectConfirm')" @confirm="disconnect">
          <t-button variant="text" theme="danger" :disabled="busy">{{ t('feishuConnection.disconnect') }}</t-button>
        </t-popconfirm>
      </div>
      <div v-if="challenge && 'verification_url' in challenge" class="feishu-qr">
        <t-qrcode :value="challenge.verification_url" type="svg" color="#000" bg-color="#fff" :size="176" />
        <div>
          <p role="status">{{ t('feishuConnection.pending') }}</p>
          <p>{{ t('feishuConnection.code', { code: challenge.user_code }) }}</p>
          <a :href="challenge.verification_url" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">{{ t('feishuConnection.open') }}</a>
        </div>
      </div>
      <p v-else-if="pending" role="status">{{ t('feishuConnection.browserPending') }}</p>
      <p v-if="error" class="feishu-error" role="alert">{{ error }}</p>
    </section>
    <section class="feishu-card">
      <h3>{{ t('feishuConnection.capabilities') }}</h3>
      <p>{{ t('feishuConnection.domains') }}</p>
      <p>{{ t('feishuConnection.agentTool') }}</p>
      <p>{{ t('feishuConnection.permissionBoundary') }}</p>
    </section>
    <section v-if="status?.cli_ready" class="feishu-card">
      <div class="feishu-heading"><h3>{{ t('feishuConnection.files') }}</h3>
        <t-button variant="text" @click="refreshFiles">{{ t('feishuConnection.refresh') }}</t-button>
      </div>
      <p v-if="!files.length">{{ t('feishuConnection.noFiles') }}</p>
      <ul v-else class="feishu-files"><li v-for="file in files" :key="file.path">
        <span>{{ file.path }} · {{ Math.ceil(file.size / 1024) }} KB</span>
        <t-button variant="text" @click="download(file.path)">{{ t('feishuConnection.download') }}</t-button>
      </li></ul>
    </section>
  </article>
</template>

<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { disconnectFeishuConnection, downloadFeishuFile, getFeishuConnection, listFeishuFiles,
  getFeishuPermissionTemplate, pollFeishuConnection, startFeishuConnection,
  type FeishuConnectionStatus, type FeishuWorkspaceFile } from '@/api/feishu'
import type { FeishuWikiBrowserChallenge, FeishuWikiDeviceChallenge } from '@/api/datasource'

const { t } = useI18n()
const status = ref<FeishuConnectionStatus | null>(null)
const files = ref<FeishuWorkspaceFile[]>([])
const challenge = ref<FeishuWikiDeviceChallenge | FeishuWikiBrowserChallenge | null>(null)
const error = ref('')
const busy = ref(false)
const starting = ref(false)
const pending = computed(() => challenge.value !== null)
const connectionTheme = computed(() => !status.value?.authorized ? 'default'
  : status.value.authorization_complete ? 'success' : 'warning')
const connectionLabel = computed(() => !status.value?.authorized ? 'feishuConnection.unbound'
  : status.value.application_missing_scopes?.length ? 'feishuConnection.appLimited'
  : status.value.authorization_complete ? 'feishuConnection.fullConnected' : 'feishuConnection.partialConnected')
const confirmedScopeCount = computed(() => status.value?.authorized
  ? Math.max(0, (status.value.required_scopes?.length ?? 0) - (status.value.missing_scopes?.length ?? 0)
    - (status.value.application_missing_scopes?.length ?? 0)) : 0)
const controller = new AbortController()
let generation = 0
let timer: ReturnType<typeof setTimeout> | undefined
let popup: Window | null = null

function showError(value: unknown) {
  const failure = value as { message?: string; error?: string }
  error.value = typeof failure?.error === 'string' ? failure.error : failure?.message || t('feishuConnection.failed')
}
function cancelPending() {
  generation++
  starting.value = false
  if (timer) clearTimeout(timer)
  challenge.value = null
  popup?.close()
  popup = null
}
async function refreshFiles() {
  try { files.value = (await listFeishuFiles(controller.signal)).files ?? [] } catch (value) {
    if (!controller.signal.aborted) showError(value)
  }
}
async function refresh() {
  busy.value = true
  error.value = ''
  try {
    status.value = await getFeishuConnection(controller.signal)
    if (status.value.cli_ready) void refreshFiles()
  } catch (value) { if (!controller.signal.aborted) showError(value) }
  finally { if (!controller.signal.aborted) busy.value = false }
}
function trustedURL(value: string) {
  const url = new URL(value)
  if (url.protocol !== 'https:' || url.username || url.password || url.port ||
    !(url.hostname === 'feishu.cn' || url.hostname.endsWith('.feishu.cn'))) throw new Error(t('feishuConnection.failed'))
  return value
}
async function connect() {
  cancelPending()
  const current = generation
  const expires = { at: 0 }
  error.value = ''
  starting.value = true
  if (status.value?.browser) popup = window.open('', '_blank')
  try {
    const next = await startFeishuConnection(controller.signal)
    if (controller.signal.aborted || generation !== current) return
    const target = trustedURL('verification_url' in next ? next.verification_url : next.authorization_url)
    if ('authorization_url' in next) {
      if (!popup) throw new Error(t('feishuConnection.popupBlocked'))
      popup.opener = null
      popup.location.href = target
    }
    challenge.value = next
    expires.at = Date.now() + next.expires_in * 1000
    const poll = async () => {
      if (controller.signal.aborted || generation !== current) return
      if (Date.now() >= expires.at) { cancelPending(); error.value = t('feishuConnection.expired'); return }
      try {
        const result = await pollFeishuConnection(next.attempt, controller.signal)
        if (controller.signal.aborted || generation !== current) return
        if (result.state === 'authorized') { cancelPending(); await refresh(); return }
        if (result.state !== 'pending') {
          cancelPending()
          error.value = result.message || t(result.state === 'denied' ? 'feishuConnection.denied' : 'feishuConnection.expired')
          return
        }
        timer = setTimeout(poll, Math.max(result.poll_after ?? 3, 1) * 1000)
      } catch (value) { if (!controller.signal.aborted && generation === current) { cancelPending(); showError(value) } }
    }
    timer = setTimeout(poll, Math.max(next.poll_after, 1) * 1000)
  } catch (value) { if (!controller.signal.aborted && generation === current) { cancelPending(); showError(value) } }
  finally { if (!controller.signal.aborted && generation === current) starting.value = false }
}
async function disconnect() {
  cancelPending()
  busy.value = true
  try { await disconnectFeishuConnection(); await refresh() } catch (value) { showError(value) }
  finally { busy.value = false }
}
async function download(path: string) {
  try {
    const body = await downloadFeishuFile(path)
    if (controller.signal.aborted) return
    const url = URL.createObjectURL(body)
    const link = document.createElement('a')
    link.href = url; link.download = path.split('/').pop() || 'download'; link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (value) { showError(value) }
}
async function downloadPermissions() {
  try {
    const template = await getFeishuPermissionTemplate(controller.signal)
    if (controller.signal.aborted) return
    const url = URL.createObjectURL(new Blob([JSON.stringify({ scopes: template.scopes }, null, 2)], { type: 'application/json' }))
    const link = document.createElement('a')
    link.href = url; link.download = 'feishu-document-user-scopes.json'; link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (value) { if (!controller.signal.aborted) showError(value) }
}
onMounted(refresh)
onScopeDispose(() => { controller.abort(); cancelPending() })
</script>

<style scoped lang="less">
.feishu-connection { display: flex; flex-direction: column; gap: var(--app-space-5); max-width: 960px; }
.feishu-card { padding: var(--app-space-6); border: 1px solid var(--td-component-stroke); border-radius: var(--app-radius-lg); background: var(--td-bg-color-container); }
.feishu-heading { display: flex; align-items: center; justify-content: space-between; gap: var(--app-space-3); }
h3 { margin: 0; font-size: var(--app-text-lg); color: var(--td-text-color-primary); }
p { color: var(--td-text-color-secondary); line-height: 1.7; }
.feishu-status { display: flex; gap: var(--app-space-8); flex-wrap: wrap; div { display: flex; gap: var(--app-space-3); } dt { color: var(--td-text-color-secondary); } dd { margin: 0; } }
.feishu-actions, .feishu-qr { display: flex; align-items: center; gap: var(--app-space-4); flex-wrap: wrap; }
.feishu-qr { margin-top: var(--app-space-6); }
.feishu-error { color: var(--td-error-color); }
.feishu-warning { color: var(--td-warning-color); }
.feishu-files { margin: 0; padding: 0; list-style: none; li { display: flex; align-items: center; justify-content: space-between; gap: var(--app-space-3); } span { overflow-wrap: anywhere; } }
</style>
