<template>
  <t-dialog :visible="visible" :header="$t('modelAccountVisibility.title')" width="min(540px, calc(100vw - 32px))"
    attach="body" :z-index="2400" :close-on-overlay-click="false" :close-on-esc-keydown="!saving" :close-btn="!saving"
    :confirm-btn="{ content: $t('common.save'), loading: saving, disabled: loading || !loaded }"
    :cancel-btn="{ content: $t('common.cancel'), disabled: saving }" @confirm="save" @close="close">
    <t-alert v-if="loadFailed" theme="error" :message="$t('modelAccountVisibility.loadFailed')" />
    <t-loading :loading="loading">
      <t-form v-if="loaded" label-align="top" :prevent-submit-default="true">
        <t-form-item :label="$t('modelAccountVisibility.title')">
          <t-radio-group v-model="mode" :disabled="saving">
            <t-radio value="all">{{ $t('modelAccountVisibility.all') }}</t-radio>
            <t-radio value="include">{{ $t('modelAccountVisibility.include') }}</t-radio>
            <t-radio value="exclude">{{ $t('modelAccountVisibility.exclude') }}</t-radio>
          </t-radio-group>
        </t-form-item>
        <t-form-item v-if="mode !== 'all'" :label="$t('modelAccountVisibility.accounts')">
          <t-select v-model="userIds" :options="options" multiple filterable clearable :disabled="saving"
            :placeholder="$t('modelAccountVisibility.accountPlaceholder')" />
        </t-form-item>
        <p>{{ $t('modelAccountVisibility.futureAccounts') }}</p>
      </t-form>
    </t-loading>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { getModelAccountVisibility, setModelAccountVisibility, type ModelAccountVisibility } from '@/api/model'
import { listAllUsers, type SystemAdminUser } from '@/api/system'

const props = defineProps<{ visible: boolean; modelId: string }>()
const emit = defineEmits<{ 'update:visible': [value: boolean] }>()
const { t } = useI18n()

const mode = ref<ModelAccountVisibility['mode']>('include')
const userIds = ref<string[]>([])
const accounts = ref<SystemAdminUser[]>([])
const loaded = ref(false)
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const options = computed(() => accounts.value.map(account => ({
  value: account.id,
  label: account.email ? `${account.username} (${account.email})` : account.username || account.id,
})))

watch(() => props.visible ? props.modelId : '', async (id, _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  loaded.value = false
  loadFailed.value = false
  loading.value = Boolean(id)
  if (!id) return
  try {
    const rule = await getModelAccountVisibility(id)
    const users: SystemAdminUser[] = []
    let offset = 0
    let hasMore: boolean
    do {
      if (!current) return
      const page = await listAllUsers({ offset, limit: 200 })
      if (page.has_more && !page.users.length) throw new Error('Incomplete account list')
      users.push(...page.users.filter(account => !account.is_system_admin))
      offset += page.users.length
      hasMore = page.has_more
    } while (hasMore)
    if (!current) return
    const eligible = new Set(users.map(account => account.id))
    accounts.value = users
    mode.value = rule.mode
    userIds.value = rule.user_ids.filter(userId => eligible.has(userId))
    loaded.value = true
  } catch {
    if (current) loadFailed.value = true
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })

function close() {
  if (!saving.value) emit('update:visible', false)
}

async function save() {
  if (!loaded.value || saving.value) return
  saving.value = true
  try {
    await setModelAccountVisibility(props.modelId, {
      mode: mode.value,
      user_ids: mode.value === 'all' ? [] : userIds.value,
    })
    MessagePlugin.success(t('modelSettings.toasts.updated'))
    emit('update:visible', false)
  } catch {
    MessagePlugin.error(t('modelSettings.toasts.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>
