<template>
  <div class="admin-invitation">
    <h2>管理员邀请</h2><p>通过邀请码邀请他人注册为系统管理员。邀请码可重复使用，刷新后旧码立即失效。</p>
    <t-alert v-if="error" theme="error" :message="error" />
    <t-loading v-if="loading" />
    <template v-else>
      <t-input :value="code" readonly aria-label="管理员邀请码" />
      <div class="actions">
        <t-button :disabled="!code" @click="copy">复制邀请码</t-button>
        <t-button theme="default" @click="refresh">刷新邀请码</t-button>
      </div>
    </template>
  </div>
</template>
<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { get, post } from '@/utils/request'
const code = ref(''), error = ref(''), loading = ref(false)
async function load(rotate = false) {
  loading.value = true; error.value = ''
  try {
    const result = await (rotate ? post('/api/v1/auth/admin-invitation/rotate', {}) : get('/api/v1/auth/admin-invitation')) as any
    code.value = result.code
  } catch (e: any) { error.value = e.message || '邀请码读取失败' }
  finally { loading.value = false }
}
function refresh() {
  const dialog = DialogPlugin.confirm({ header: '刷新管理员邀请码', body: '旧邀请码将立即失效，是否继续？', onConfirm: () => { dialog.destroy(); void load(true) } })
}
async function copy() { try { await navigator.clipboard.writeText(code.value); MessagePlugin.success('已复制') } catch { MessagePlugin.error('复制失败，请手动复制') } }
onMounted(() => load())
</script>
<style scoped>
.admin-invitation { max-width: 800px; } p { color: var(--td-text-color-secondary); margin: 16px 0; } .actions { display: flex; gap: 12px; margin-top: 16px; }
</style>
