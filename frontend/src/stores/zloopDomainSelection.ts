import { defineStore } from 'pinia'
import { reactive, watch } from 'vue'
import type { ZloopBusinessDomain } from '@/api/zloop'
import { useAuthStore } from '@/stores/auth'

export const useZloopDomainSelectionStore = defineStore('zloopDomainSelection', () => {
  const auth = useAuthStore()
  const selections = reactive(new Map<string, { agentScope: string; domain: ZloopBusinessDomain }>())

  watch([() => auth.currentUserId, () => auth.effectiveTenantId], () => selections.clear(), { flush: 'sync' })

  function get(sessionId: string, agentScope: string): ZloopBusinessDomain | null {
    if (!auth.currentUserId || !auth.effectiveTenantId) return null
    const entry = selections.get(sessionId)
    return entry?.agentScope === agentScope ? entry.domain : null
  }

  function set(sessionId: string, agentScope: string, domain: ZloopBusinessDomain | null) {
    if (!sessionId || !auth.currentUserId || !auth.effectiveTenantId) return
    if (domain) selections.set(sessionId, { agentScope, domain })
    else selections.delete(sessionId)
  }

  return { get, set }
})
