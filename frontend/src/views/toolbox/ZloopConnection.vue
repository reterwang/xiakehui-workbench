<template>
  <article class="zloop-card" :aria-busy="busy">
    <h3>{{ t('zloopConnection.personal') }}</h3>
    <dl v-if="state" class="zloop-status">
      <div><dt>{{ t('zloopConnection.authorization') }}</dt><dd>{{ t(authorizationLabel) }}</dd></div>
      <div><dt>{{ t('zloopConnection.service') }}</dt><dd>{{ t(ready ? 'zloopConnection.ready' : 'zloopConnection.offline') }}</dd></div>
      <div><dt>{{ t('zloopConnection.workspace') }}</dt><dd>{{ t(state.workspace.enabled ? 'zloopConnection.allowed' : 'zloopConnection.disabled') }}</dd></div>
    </dl>
    <p v-if="state?.authorization.masked_account && active" class="zloop-detail">
      {{ t('zloopConnection.account', { account: state.authorization.masked_account }) }}
    </p>
    <p v-if="pending" class="zloop-detail" role="status">{{ t('zloopConnection.waiting') }}</p>
    <p v-if="requiresReauth" class="zloop-detail" role="status">{{ t('zloopConnection.reauthHint') }}</p>
    <p v-if="errorCode" class="zloop-error" role="status">
      {{ t(errorMessage, { code: errorCode }) }}
    </p>
    <div class="zloop-actions">
      <a v-if="verificationUrl" :href="verificationUrl" referrerpolicy="no-referrer">
        {{ t('zloopConnection.verifyCompany') }}
      </a>
      <a v-if="authorizeUrl" :href="authorizeUrl" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">
        {{ t('zloopConnection.authorize') }}
      </a>
      <t-button v-if="canConnect && !verificationUrl" :loading="busy" @click="connect">
        {{ t(requiresReauth ? 'zloopConnection.reconnect' : 'zloopConnection.connect') }}
      </t-button>
      <t-button v-if="active && ready && state?.workspace.enabled" variant="outline" :disabled="busy" @click="check">
        {{ t('zloopConnection.check') }}
      </t-button>
      <t-button v-if="errorCode || pending || !state" variant="text" :disabled="busy" @click="refresh">
        {{ t('zloopConnection.refresh') }}
      </t-button>
      <t-popconfirm v-if="canRevoke" theme="warning" :content="t('zloopConnection.revokeConfirm')" @confirm="revoke">
        <t-button variant="text" theme="danger" :disabled="busy">{{ t('zloopConnection.revoke') }}</t-button>
      </t-popconfirm>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  checkZloopConnection, getZloopAttempt, getZloopStatus, revokeZloopBinding, startZloopBinding,
  type ZloopAttempt, type ZloopState,
} from '@/api/zloop'

const { t } = useI18n()
const state = ref<ZloopState | null>(null)
const attempt = ref<ZloopAttempt | null>(null)
const errorCode = ref('')
const verificationUrl = ref('')
const busy = ref(false)
let controller = new AbortController()
let timer: ReturnType<typeof setTimeout> | undefined

const labels = {
  unbound: 'zloopConnection.unbound',
  pending: 'zloopConnection.pending',
  active: 'zloopConnection.active',
  reauth_required: 'zloopConnection.reauth',
  revoked: 'zloopConnection.revoked',
} as const
const authorizationLabel = computed(() => labels[attempt.value?.status === 'pending'
  ? 'pending' : state.value?.authorization.status ?? 'unbound'])
const ready = computed(() => state.value?.adapter.status === 'ready' && state.value.execution_mode === 'live')
const active = computed(() => state.value?.authorization.status === 'active')
const pending = computed(() => attempt.value?.status === 'pending' || state.value?.authorization.status === 'pending')
const requiresReauth = computed(() => !pending.value && state.value?.authorization.status === 'reauth_required')
const canConnect = computed(() => ready.value && state.value?.workspace.enabled && !pending.value && !active.value)
const canRevoke = computed(() => active.value || pending.value || requiresReauth.value)
const errorLabels: Record<string, string> = {
  COMPANY_VERIFICATION_REQUIRED: 'zloopConnection.companyVerificationRequired',
  IDENTITY_MISMATCH: 'zloopConnection.identityMismatch',
  IDENTITY_ALREADY_BOUND: 'zloopConnection.identityAlreadyBound',
  IDENTITY_MAPPING_REQUIRED: 'zloopConnection.identityMappingRequired',
  RATE_LIMITED: 'zloopConnection.rateLimited',
  UPSTREAM_TIMEOUT: 'zloopConnection.timeout',
  UPSTREAM_AUTH_FAILED: 'zloopConnection.upstreamAuthFailed',
  ADAPTER_UNAVAILABLE: 'zloopConnection.unavailable',
  CLI_FAILED: 'zloopConnection.unavailable',
  FORBIDDEN: 'zloopConnection.forbidden',
}
const errorMessage = computed(() => errorLabels[errorCode.value] ?? 'zloopConnection.error')
const authorizeUrl = computed(() => {
  if (attempt.value?.status !== 'pending' || !attempt.value.authorize_url) return ''
  try {
    const url = new URL(attempt.value.authorize_url)
    return url.protocol === 'https:' && !url.username && !url.password ? url.href : ''
  } catch {
    return ''
  }
})

function showRequestError(error: unknown) {
  const reply = error as { error?: { code?: string }; verification_url?: string } | null
  showError(reply?.error?.code)
  if (errorCode.value !== 'COMPANY_VERIFICATION_REQUIRED' || !reply?.verification_url) return
  try {
    const url = new URL(reply.verification_url)
    if (url.origin === 'https://zzsso.zhuanspirit.com' && url.pathname === '/login' && !url.username && !url.password) {
      verificationUrl.value = url.href
    }
  } catch {
    verificationUrl.value = ''
  }
}

function showError(code: unknown) {
  errorCode.value = typeof code === 'string' && /^[A-Z0-9_]{1,64}$/.test(code) ? code : 'ADAPTER_UNAVAILABLE'
}

async function readStatus(signal: AbortSignal, resume: boolean) {
  const reply = await getZloopStatus(signal)
  if (signal.aborted) return
  state.value = reply.data ?? null
  if (reply.error || !reply.available || !state.value) showError(reply.error?.code)
  const id = state.value?.authorization.attempt_id
  if (resume && id) await poll(id, signal)
}

async function updateAttempt(next: ZloopAttempt, signal: AbortSignal) {
  if (signal.aborted) return
  if (next.status === 'pending' && next.expires_at * 1000 > Date.now()) {
    attempt.value = next
    timer = setTimeout(() => void poll(next.attempt_id, signal), 1000)
    return
  }
  attempt.value = null
  if (next.status !== 'verified') showError(next.error_code || 'AUTH_ATTEMPT_EXPIRED')
  await readStatus(signal, false)
}

async function poll(id: string, signal: AbortSignal) {
  if (signal.aborted) return
  try {
    const reply = await getZloopAttempt(id, signal)
    if (signal.aborted) return
    if (!reply.data) throw reply
    await updateAttempt(reply.data, signal)
  } catch (error) {
    if (signal.aborted) return
    attempt.value = null
    showError((error as { error?: { code?: string } })?.error?.code)
  }
}

async function run(action: (signal: AbortSignal) => Promise<void>) {
  if (busy.value) return
  controller.abort()
  clearTimeout(timer)
  controller = new AbortController()
  const { signal } = controller
  attempt.value = null
  errorCode.value = ''
  verificationUrl.value = ''
  busy.value = true
  try {
    await action(signal)
  } catch (error) {
    if (!signal.aborted) showRequestError(error)
  } finally {
    if (!signal.aborted) busy.value = false
  }
}

const refresh = () => run(signal => readStatus(signal, true))
const connect = () => run(async signal => {
  const reply = await startZloopBinding(signal)
  if (!reply.data) throw reply
  await updateAttempt(reply.data, signal)
})
const check = () => run(async signal => {
  try {
    await checkZloopConnection(signal)
  } catch (error) {
    const code = (error as { error?: { code?: string } })?.error?.code
    if (code !== 'REAUTH_REQUIRED' && code !== 'AUTH_REQUIRED') throw error
  } finally {
    if (!signal.aborted) await readStatus(signal, false)
  }
})
const revoke = () => run(async signal => {
  try {
    await revokeZloopBinding()
  } finally {
    if (!signal.aborted) await readStatus(signal, true)
  }
})

onMounted(refresh)
onScopeDispose(() => {
  controller.abort()
  clearTimeout(timer)
  attempt.value = null
})
</script>

<style scoped lang="less">
.zloop-card {
  max-width: 720px;
  padding: var(--app-space-5);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
}

.zloop-card h3 { margin: 0 0 16px; }

.zloop-status, .zloop-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px 24px;
}

.zloop-status dt, .zloop-detail { color: var(--td-text-color-secondary); }
.zloop-status dd { margin: 4px 0 0; }
.zloop-actions { margin-top: 16px; }
.zloop-actions a { color: var(--td-brand-color); }
.zloop-error { color: var(--td-error-color); overflow-wrap: anywhere; }
</style>
