<template>
  <main class="company-sign-in" :aria-busy="loading">
    <t-loading v-if="loading" :text="t('auth.feishu.loading')" />
    <template v-else>
      <p v-if="error" role="alert">{{ error }}</p>
      <t-button @click="start(true)">{{ t('auth.feishu.refresh') }}</t-button>
    </template>
    <router-link to="/adminlogin">{{ t('auth.feishu.adminLogin') }}</router-link>
  </main>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { get } from '@/utils/request'
import { userInfoFromApi } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import { companySignIn } from './companySignIn'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const { t } = useI18n()
const loading = ref(false)
const error = ref('')

async function accept(response: any) {
  if (!response.user || !response.token) throw new Error('公司登录响应不完整')
  const active = response.active_tenant || response.tenant
  const homeId = response.user.tenant_id ?? active?.id ?? ''
  auth.setUser(userInfoFromApi(response.user, homeId))
  auth.setToken(response.token)
  if (response.refresh_token) auth.setRefreshToken(response.refresh_token)
  auth.setTenant(active ? {
    id: String(active.id), name: active.name || '', owner_id: response.user.id || '',
    created_at: active.created_at || new Date().toISOString(), updated_at: active.updated_at || new Date().toISOString()
  } : null)
  if (Array.isArray(response.memberships)) auth.setMemberships(response.memberships)
  auth.setSelectedTenant(active && Number(active.id) !== Number(homeId) ? Number(active.id) : null, active?.name || null)
  if (!await auth.refreshFromAuthMe()) {
    auth.logout()
    throw new Error('平台会话校验失败，请重新扫码')
  }
}

async function start(scanAgain = false) {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    await companySignIn({
      config: () => get('/api/v1/auth/company-sso/config') as Promise<any>,
      restore: async () => auth.isLoggedIn && await auth.refreshFromAuthMe(),
      exchange: () => fetch('/api/v1/auth/company-sso/exchange', {
        method: 'POST', credentials: 'same-origin', headers: { 'X-WeKnora-SSO': '1' }
      }),
      accept,
      enter: () => { void router.replace(auth.hasValidTenant ? '/platform/knowledge-bases' : '/onboarding/workspace') },
      password: () => { void router.replace('/adminlogin') },
      redirect: url => window.location.assign(url),
      local: localStorage, session: sessionStorage, origin: window.location.origin,
      state: typeof route.query.state === 'string' ? route.query.state : null,
      nonce: () => crypto.randomUUID(), now: () => Date.now()
    }, scanAgain)
  } catch (e: any) {
    error.value = e.message || '公司登录失败，请重试'
  } finally {
    loading.value = false
  }
}

onMounted(() => start())
</script>

<style scoped>
.company-sign-in { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 24px; }
</style>
