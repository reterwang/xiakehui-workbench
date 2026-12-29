<template>
  <article class="feishu-connection" :aria-busy="busy">
    <section class="feishu-card">
      <div class="feishu-heading">
        <h3>{{ t('feishuConnection.personal') }}</h3>
        <div class="feishu-actions">
          <t-tag v-if="status" size="small" :theme="status.authorized ? 'success' : 'default'" variant="light">
            {{ t(status.authorized ? 'feishuConnection.connected' : 'feishuConnection.unbound') }}
          </t-tag>
          <t-dropdown :options="accountOptions" placement="bottom-right" trigger="click" @click="onAccountAction">
            <t-button variant="text" theme="default" size="small" shape="square" :disabled="busy || starting"
              :aria-label="t('feishuConnection.accountActions')">
              <template #icon><t-icon name="ellipsis" /></template>
            </t-button>
          </t-dropdown>
        </div>
      </div>
      <p v-if="status?.authorized && status.account_name" class="feishu-account">{{ status.account_name }}</p>
      <p v-if="status && !status.enabled" role="status">{{ t('feishuConnection.unavailable') }}</p>
      <p v-if="error" class="feishu-error" role="alert">{{ error }}</p>
      <t-dialog v-if="disconnectOpen" v-model:visible="disconnectOpen" theme="warning"
        :header="t('feishuConnection.disconnect')" :body="t('feishuConnection.disconnectConfirm')" @confirm="disconnect" />
    </section>
    <section class="feishu-card">
      <div class="feishu-heading">
        <h3>{{ t('feishuConnection.allPermissions') }}</h3>
        <span v-if="permissionGroups.length" class="feishu-count">
          {{ t('feishuConnection.coverage', { granted: confirmedScopeCount, total: scopeCount }) }}
        </span>
      </div>
      <div v-if="requestState" class="feishu-request" aria-live="polite">
        <p v-if="requestState === 'loading'">{{ t('feishuConnection.requestLoading') }}</p>
        <template v-else>
          <p v-if="consentRequest" class="feishu-request-scope">
            {{ t('feishuConnection.requestScope', { scope: feishuScopeLabel(consentRequest.scope, t) }) }}
          </p>
          <p v-if="requestState === 'complete'" class="feishu-success">{{ t('feishuConnection.requestComplete') }}</p>
          <p v-if="requestError" class="feishu-error">{{ requestError }}</p>
          <t-button v-if="requestState === 'ready' && consentRequest" size="small" :loading="starting === 'request'"
            :disabled="busy || !status?.enabled" @click="connect({ requestID: consentRequest.id })">
            {{ t('feishuConnection.requestAuthorize') }}
          </t-button>
        </template>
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
      <p v-if="permissionError" class="feishu-error" role="alert">{{ permissionError }}</p>
      <p v-if="status?.scope_check_error" class="feishu-warning" role="status">{{ status.scope_check_error }}</p>
      <div v-if="canUsePermissionActions || status?.application_missing_scopes?.length" class="feishu-actions feishu-permission-actions">
        <t-button v-if="canUsePermissionActions" size="small" :loading="starting === 'all'"
          :disabled="busy || !!starting"
          @click="connect({ mode: 'all' })">
          {{ t('feishuConnection.authorizeAll') }}
        </t-button>
        <t-button v-if="canUsePermissionActions" size="small" variant="outline" :loading="starting === 'selected'"
          :disabled="busy || !!starting || !selectedScopes.length" @click="authorizeSelected">
          {{ t('feishuConnection.authorizeSelected') }}
        </t-button>
        <span v-if="status?.application_missing_scopes?.length" class="feishu-warning">
          {{ t('feishuConnection.appMissing', { count: status.application_missing_scopes.length }) }}
        </span>
      </div>
      <p v-if="continueMode && !pending" role="status">{{ t('feishuConnection.browserContinue', {
        action: t(continueMode === 'all' ? 'feishuConnection.authorizeAll' : 'feishuConnection.authorizeSelected'),
      }) }}</p>
      <div v-if="permissionGroups.length" class="feishu-permissions">
        <details v-for="group in permissionGroups" :key="group.key" class="feishu-group">
          <summary>
            <t-icon name="chevron-right" class="feishu-chevron" aria-hidden="true" />
            <span>{{ t(`feishuConnection.scope.groups.${group.key}`) }}</span>
            <span class="feishu-count">{{ group.granted }} / {{ group.entries.length }}</span>
          </summary>
          <ul>
            <li v-for="entry in group.entries" :key="entry.scope">
              <span :title="entry.scope">{{ feishuScopeLabel(entry.scope, t) }}</span>
              <label v-if="selectableScopes.has(entry.scope)" class="feishu-select feishu-state-personal">
                {{ t('feishuConnection.scope.states.personal') }}
                <input v-model="selectedScopes" type="checkbox" :value="entry.scope"
                  :aria-label="feishuScopeLabel(entry.scope, t)" :disabled="busy || !!starting || !canUsePermissionActions">
              </label>
              <span v-else :class="`feishu-state-${entry.state}`">{{ t(`feishuConnection.scope.states.${entry.state}`) }}</span>
            </li>
          </ul>
        </details>
      </div>
    </section>
    <section class="feishu-card" :aria-busy="filesBusy">
      <div class="feishu-heading">
        <h3>{{ t('feishuConnection.files') }}</h3>
        <t-button v-if="status?.cli_ready" size="small" variant="text" :loading="filesBusy" @click="refreshFiles">
          {{ t('feishuConnection.refresh') }}
        </t-button>
      </div>
      <p v-if="fileError" class="feishu-error" role="alert">{{ fileError }}</p>
      <p v-if="status && !status.cli_ready">{{ t('feishuConnection.offline') }}</p>
      <template v-else-if="status?.cli_ready">
        <p v-if="!filesBusy && !files.length && !fileError">{{ t('feishuConnection.noFiles') }}</p>
        <ul v-if="files.length" class="feishu-files">
          <li v-for="file in files" :key="file.path">
            <span>{{ file.path }} <small>{{ Math.ceil(file.size / 1024) }} KB</small></span>
            <t-button variant="text" size="small" @click="download(file.path)">{{ t('feishuConnection.download') }}</t-button>
          </li>
        </ul>
      </template>
    </section>
  </article>
</template>

<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { disconnectFeishuConnection, downloadFeishuFile, getFeishuConnection, listFeishuFiles,
  pollFeishuConnection, startFeishuConnection, getFeishuConsentRequest, startFeishuConsentRequest,
  type FeishuConnectionChallenge, type FeishuConsentSelection,
  type FeishuConnectionStatus, type FeishuConsentRequest, type FeishuWorkspaceFile } from '@/api/feishu'
import { feishuConsentID, feishuPermissionGroups, feishuScopeLabel } from '@/utils/feishuPermissions'

const { t } = useI18n()
const route = useRoute()
const status = ref<FeishuConnectionStatus | null>(null)
const files = ref<FeishuWorkspaceFile[]>([])
const challenge = ref<FeishuConnectionChallenge | null>(null)
const consentRequest = ref<FeishuConsentRequest | null>(null)
const requestState = ref<'' | 'loading' | 'ready' | 'started' | 'complete' | 'error'>('')
const requestError = ref('')
const error = ref('')
const permissionError = ref('')
const fileError = ref('')
const busy = ref(false)
const filesBusy = ref(false)
const starting = ref<'' | 'all' | 'selected' | 'request'>('')
const continueMode = ref<'' | FeishuConsentSelection['mode']>('')
const selectedScopes = ref<string[]>([])
const disconnectOpen = ref(false)
const pending = computed(() => challenge.value !== null)
const permissionGroups = computed(() => feishuPermissionGroups(status.value))
const confirmedScopeCount = computed(() => permissionGroups.value.reduce((sum, group) => sum + group.granted, 0))
const scopeCount = computed(() => permissionGroups.value.reduce((sum, group) => sum + group.entries.length, 0))
const selectableScopes = computed(() => {
  const available = new Set(status.value?.available_user_scopes)
  return new Set(permissionGroups.value.flatMap(group => group.entries)
    .filter(entry => entry.state === 'personal' && available.has(entry.scope)).map(entry => entry.scope))
})
const canUsePermissionActions = computed(() => status.value?.enabled && !!status.value.available_user_scopes?.length && !pending.value &&
  (requestState.value === '' || requestState.value === 'complete' || requestState.value === 'error'))
const accountOptions = computed(() => [
  { content: t('feishuConnection.refresh'), value: 'refresh' },
  ...(status.value?.authorized || pending.value
    ? [{ content: t('feishuConnection.disconnect'), value: 'disconnect', theme: 'error' as const }] : []),
])
const controller = new AbortController()
let generation = 0
let timer: ReturnType<typeof setTimeout> | undefined
let popup: Window | null = null

function errorMessage(value: unknown) {
  const failure = value as { message?: string; error?: string }
  return typeof failure?.error === 'string' ? failure.error : failure?.message || t('feishuConnection.failed')
}
function cancelPending() {
  generation++
  starting.value = ''
  if (timer) clearTimeout(timer)
  challenge.value = null
  popup?.close()
  popup = null
}
async function refreshFiles() {
  if (filesBusy.value) return
  filesBusy.value = true
  fileError.value = ''
  try { files.value = (await listFeishuFiles(controller.signal)).files ?? [] } catch (value) {
    if (!controller.signal.aborted) fileError.value = errorMessage(value)
  } finally { if (!controller.signal.aborted) filesBusy.value = false }
}
async function refresh() {
  busy.value = true
  error.value = ''
  try {
    status.value = await getFeishuConnection(controller.signal)
    selectedScopes.value = selectedScopes.value.filter(scope => selectableScopes.value.has(scope))
    if ((continueMode.value === 'selected' && !selectedScopes.value.length) || !selectableScopes.value.size) continueMode.value = ''
    if (status.value.cli_ready) void refreshFiles()
  } catch (value) { if (!controller.signal.aborted) error.value = errorMessage(value) }
  finally { if (!controller.signal.aborted) busy.value = false }
}
function onAccountAction(option: { value?: unknown }) {
  if (option.value === 'refresh') void refresh()
  if (option.value === 'disconnect') disconnectOpen.value = true
}
function trustedURL(value: string) {
  const url = new URL(value)
  if (url.protocol !== 'https:' || url.username || url.password || url.port ||
    !(url.hostname === 'feishu.cn' || url.hostname.endsWith('.feishu.cn'))) throw new Error(t('feishuConnection.failed'))
  return value
}
function authorizeSelected() {
  const scopes = selectedScopes.value.filter(scope => selectableScopes.value.has(scope))
  if (scopes.length) return connect({ mode: 'selected', scopes })
}
async function connect(selection: FeishuConsentSelection | { requestID: string }) {
  if (starting.value || pending.value) return
  const request = 'requestID' in selection ? selection : null
  if (request ? !status.value?.enabled : !canUsePermissionActions.value) return
  cancelPending()
  const current = generation
  const fail = (message: string) => {
    cancelPending()
    if (request) {
      requestState.value = 'error'
      requestError.value = message
    } else permissionError.value = message
  }
  permissionError.value = ''
  if (request) requestError.value = ''
  if (status.value?.browser) {
    popup = window.open('', '_blank')
    if (!popup) {
      if (request) requestError.value = t('feishuConnection.popupBlocked')
      else permissionError.value = t('feishuConnection.popupBlocked')
      return
    }
    popup.opener = null
  }
  starting.value = 'requestID' in selection ? 'request' : selection.mode
  try {
    const next = await ('requestID' in selection ? startFeishuConsentRequest(selection.requestID, controller.signal)
      : startFeishuConnection(selection, controller.signal))
    if (controller.signal.aborted || generation !== current) return
    const target = trustedURL('verification_url' in next ? next.verification_url : next.authorization_url)
    if ('authorization_url' in next) {
      if (!popup || popup.closed) throw new Error(t('feishuConnection.popupBlocked'))
      popup.location.href = target
    }
    challenge.value = next
    if (request) requestState.value = 'started'
    const expiresAt = Date.now() + next.expires_in * 1000
    const poll = async () => {
      if (controller.signal.aborted || generation !== current) return
      if (Date.now() >= expiresAt) { fail(t('feishuConnection.expired')); return }
      try {
        const result = await pollFeishuConnection(next.attempt, controller.signal)
        if (controller.signal.aborted || generation !== current) return
        if (result.state === 'authorized') {
          cancelPending()
          if ('requestID' in selection) requestState.value = 'complete'
          else {
            const remaining = 'authorization_url' in next ? next.remaining_scopes : undefined
            continueMode.value = remaining?.length ? selection.mode : ''
            selectedScopes.value = selection.mode === 'selected' ? remaining ?? [] : []
          }
          await refresh()
          return
        }
        if (result.state !== 'pending') {
          fail(result.message || t(result.state === 'denied' ? 'feishuConnection.denied' : 'feishuConnection.expired'))
          return
        }
        timer = setTimeout(poll, Math.max(result.poll_after ?? 3, 1) * 1000)
      } catch (value) { if (!controller.signal.aborted && generation === current) fail(errorMessage(value)) }
    }
    timer = setTimeout(poll, Math.max(next.poll_after, 1) * 1000)
  } catch (value) { if (!controller.signal.aborted && generation === current) fail(errorMessage(value)) }
  finally { if (!controller.signal.aborted && generation === current) starting.value = '' }
}
async function disconnect() {
  disconnectOpen.value = false
  cancelPending()
  selectedScopes.value = []
  continueMode.value = ''
  if (requestState.value === 'ready' || requestState.value === 'started') {
    requestState.value = 'error'
    requestError.value = t('feishuConnection.requestInvalid')
  }
  busy.value = true
  try { await disconnectFeishuConnection(); await refresh() } catch (value) { error.value = errorMessage(value) }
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
  } catch (value) { if (!controller.signal.aborted) fileError.value = errorMessage(value) }
}
watch(() => route.query.authorization, async (id, _previous, onCleanup) => {
  cancelPending()
  selectedScopes.value = []
  continueMode.value = ''
  consentRequest.value = null
  requestError.value = ''
  requestState.value = ''
  if (id === undefined) return
  if (typeof id !== 'string' || !feishuConsentID.test(id)) {
    requestState.value = 'error'
    requestError.value = t('feishuConnection.requestInvalid')
    return
  }
  const lookup = new AbortController()
  onCleanup(() => lookup.abort())
  requestState.value = 'loading'
  try {
    const request = await getFeishuConsentRequest(id, lookup.signal)
    if (lookup.signal.aborted) return
    if (request.id !== id) throw new Error(t('feishuConnection.requestInvalid'))
    consentRequest.value = request
    requestState.value = 'ready'
  } catch {
    if (lookup.signal.aborted) return
    requestState.value = 'error'
    requestError.value = t('feishuConnection.requestInvalid')
  }
}, { immediate: true })
onMounted(refresh)
onScopeDispose(() => { controller.abort(); cancelPending() })
</script>

<style scoped lang="less">
.feishu-connection { display: flex; flex-direction: column; gap: var(--app-space-5); max-width: 960px; }
.feishu-card { padding: var(--app-space-6); border: 1px solid var(--td-component-stroke); border-radius: var(--app-radius-lg); background: var(--td-bg-color-container); }
.feishu-heading { display: flex; align-items: center; justify-content: space-between; gap: var(--app-space-3); }
h3 { margin: 0; font-size: var(--app-text-lg); color: var(--td-text-color-primary); }
p { margin: var(--app-space-3) 0 0; color: var(--td-text-color-secondary); line-height: 1.6; }
.feishu-account { color: var(--td-text-color-primary); }
.feishu-actions, .feishu-qr { display: flex; align-items: center; gap: var(--app-space-2); flex-wrap: wrap; }
.feishu-qr, .feishu-permission-actions, .feishu-request { margin-top: var(--app-space-4); }
.feishu-qr { gap: var(--app-space-4); }
.feishu-request { padding: var(--app-space-4); border: 1px solid var(--td-component-stroke); border-radius: var(--app-radius-md); }
.feishu-request p:first-child { margin-top: 0; }
.feishu-request .t-button { margin-top: var(--app-space-3); }
.feishu-request-scope { color: var(--td-text-color-primary); font-weight: 600; }
.feishu-error { color: var(--td-error-color); }
.feishu-warning, .feishu-state-application, .feishu-state-personal { color: var(--td-warning-color); }
.feishu-success, .feishu-state-granted { color: var(--td-success-color); }
.feishu-count, .feishu-state-unverified, small { color: var(--td-text-color-secondary); font-variant-numeric: tabular-nums; }
.feishu-count { white-space: nowrap; }
.feishu-permissions, .feishu-files { margin-top: var(--app-space-4); }
.feishu-group, .feishu-files li { border-top: 1px solid var(--td-component-stroke); }
.feishu-group > summary { display: flex; align-items: center; gap: var(--app-space-2); padding: var(--app-space-3) 0; cursor: pointer; list-style: none; }
.feishu-group > summary::-webkit-details-marker { display: none; }
.feishu-group .feishu-count { margin-inline-start: auto; }
.feishu-group[open] .feishu-chevron { transform: rotate(90deg); }
.feishu-group ul, .feishu-files { padding: 0; list-style: none; }
.feishu-group ul { margin: 0 0 var(--app-space-3); padding-inline-start: var(--app-space-5); }
.feishu-files { margin-bottom: 0; }
.feishu-group li, .feishu-files li { display: flex; align-items: center; justify-content: space-between; gap: var(--app-space-3); padding: var(--app-space-2) 0; }
.feishu-group li > :last-child { flex: none; font-size: var(--app-text-sm); }
.feishu-group li > :first-child, .feishu-files li > span { overflow-wrap: anywhere; }
.feishu-select { display: inline-flex; align-items: center; gap: var(--app-space-2); cursor: pointer; }
.feishu-select input { margin: 0; accent-color: var(--td-brand-color); }
small { margin-inline-start: var(--app-space-1); white-space: nowrap; }
</style>
