<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, useId } from 'vue'
import { listZloopBusinessDomains, type ZloopBusinessDomain } from '@/api/zloop'

defineProps<{ disabled?: boolean }>()
const selected = defineModel<ZloopBusinessDomain | null>({ required: true })
const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLDivElement>()
const panelId = useId()
const visible = ref(false)
const domains = ref<ZloopBusinessDomain[]>([])
const status = ref<'idle' | 'loading' | 'ready' | 'authRequired' | 'disabled' | 'failed'>('idle')
let request: AbortController | undefined

async function loadDomains() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  status.value = 'loading'
  try {
    const reply = await listZloopBusinessDomains(controller.signal)
    if (controller.signal.aborted) return
    if (!Array.isArray(reply.data?.domains)) throw new Error('Invalid business directory')
    domains.value = reply.data.domains
    status.value = 'ready'
  } catch (error) {
    if (controller.signal.aborted) return
    const code = (error as { error?: { code?: string } })?.error?.code
    if (['AUTH_REQUIRED', 'REAUTH_REQUIRED', 'IDENTITY_MISMATCH', 'STALE_BINDING', 'BINDING_REVOKED'].includes(code ?? '')) {
      status.value = 'authRequired'
    } else if (code === 'FORBIDDEN' || code === 'WORKSPACE_DISABLED') {
      status.value = 'disabled'
    } else {
      status.value = 'failed'
    }
  }
}

function openChanged(open: boolean) {
  if (!open) return
  void loadDomains()
  void nextTick(() => panel.value?.focus())
}

function close() {
  visible.value = false
  void nextTick(() => trigger.value?.focus())
}

function select(domain: ZloopBusinessDomain | null) {
  selected.value = domain
  close()
}

onBeforeUnmount(() => request?.abort())
</script>

<template>
  <div class="domain-picker">
    <t-popup v-model:visible="visible" trigger="click" placement="top-left" :disabled="disabled"
      @visible-change="openChanged">
      <button ref="trigger" type="button" class="domain-button" :class="{ active: selected }" :disabled="disabled"
        :aria-label="selected ? $t('zloopConnection.businessDomain.change', { name: selected.name }) : $t('zloopConnection.businessDomain.select')"
        :title="selected?.name || $t('zloopConnection.businessDomain.select')"
        :aria-expanded="visible" :aria-controls="visible ? panelId : undefined" @keydown.esc.stop="close">
        <t-icon name="data-base" size="18px" aria-hidden="true" />
        <span v-if="selected" class="domain-label">{{ selected.name }}</span>
      </button>
      <template #content>
        <div :id="panelId" ref="panel" class="domain-panel" role="group" tabindex="-1" :aria-label="$t('zloopConnection.businessDomain.title')"
          @keydown.esc.stop.prevent="close">
          <div class="domain-heading">{{ $t('zloopConnection.businessDomain.title') }}</div>
          <div v-if="status === 'ready' && domains.length" class="domain-options">
            <button v-for="domain in domains" :key="domain.id" type="button" class="domain-option"
              :aria-pressed="selected?.id === domain.id" @click="select(domain)">
              <span>{{ domain.name }}</span>
              <t-icon v-if="selected?.id === domain.id" name="check" size="16px" aria-hidden="true" />
            </button>
          </div>
          <p v-else class="domain-status" role="status">
            {{ $t(`zloopConnection.businessDomain.${status === 'ready' ? 'empty' : status === 'idle' ? 'loading' : status}`) }}
          </p>
          <router-link v-if="status === 'authRequired'" to="/platform/toolbox/zloop">
            {{ $t('zloopConnection.businessDomain.connect') }}
          </router-link>
          <button v-if="status === 'failed'" type="button" class="domain-option" @click="loadDomains">
            {{ $t('zloopConnection.businessDomain.retry') }}
          </button>
        </div>
      </template>
    </t-popup>
    <button v-if="selected" type="button" class="domain-button active domain-clear" :disabled="disabled"
      :aria-label="$t('zloopConnection.businessDomain.clear')" :title="$t('zloopConnection.businessDomain.clear')"
      @click="select(null)">
      <t-icon name="close" size="14px" aria-hidden="true" />
    </button>
  </div>
</template>

<style scoped lang="less">
.domain-picker { display: inline-flex; max-width: 100%; }
.domain-button {
  display: flex;
  align-items: center;
  gap: 4px;
  height: 28px;
  padding: 0 6px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  font: inherit;
  font-size: var(--app-text-sm);
  cursor: pointer;

  &:hover:not(:disabled) { background: var(--td-bg-color-secondarycontainer-hover); }
  &:disabled { opacity: 0.5; cursor: not-allowed; }
  &.active { background: var(--td-brand-color-light); color: var(--td-brand-color); border-radius: var(--app-radius-sm) 0 0 var(--app-radius-sm); }
  &.domain-clear { border-radius: 0 var(--app-radius-sm) var(--app-radius-sm) 0; }
}
.domain-label { max-width: 120px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.domain-panel { width: min(260px, calc(100vw - 64px)); color: var(--td-text-color-primary); }
.domain-heading { padding: 5px 8px 8px; font-weight: 600; }
.domain-options { max-height: min(280px, 42vh); overflow-y: auto; }
.domain-option {
  display: flex;
  width: 100%;
  padding: 8px;
  gap: 8px;
  justify-content: space-between;
  align-items: center;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;

  &:hover, &[aria-pressed='true'] { background: var(--td-bg-color-secondarycontainer); }
  &[aria-pressed='true'] { color: var(--td-brand-color); }
}
.domain-status { margin: 4px 8px 8px; color: var(--td-text-color-secondary); }
</style>
