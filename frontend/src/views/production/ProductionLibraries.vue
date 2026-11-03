<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import { productionAPI, type ProductionLibrary } from '@/api/production'
import { useAuthStore } from '@/stores/auth'
import EmptyState from '@/components/EmptyState.vue'
import ResourceIcon from '@/components/icons/ResourceIcon.vue'
import { libraryListState } from './navigation'

const auth = useAuthStore(), router = useRouter()
const libraries = ref<ProductionLibrary[]>([])
const loading = ref(false), working = ref(false), error = ref(''), notice = ref('')
const busy = computed(() => loading.value || working.value)
const createVisible = ref(false), name = ref(''), description = ref('')
const canEdit = computed(() => auth.hasRole('contributor'))
const scrollArea = ref<HTMLElement>()
let scopeVersion = 0, disposed = false
function message(e: unknown) { const f = e as { response?: { data?: { message?: string } }; message?: string }; return f.response?.data?.message || f.message || '操作失败，请重试' }
function scopeCheck() {
  const version = scopeVersion, tenant = auth.effectiveTenantId
  return () => { if (disposed || version !== scopeVersion || tenant !== auth.effectiveTenantId) throw new Error('当前空间已切换，操作已停止') }
}
async function load() {
  const check = scopeCheck(), version = scopeVersion
  loading.value = true; error.value = ''; notice.value = ''
  try {
    libraries.value = await productionAPI.libraries(); check()
  } catch (e) { if (!disposed && version === scopeVersion) error.value = message(e) }
  finally { if (version === scopeVersion) loading.value = false }
}
async function openLibrary(id: string) {
  if (busy.value) return
  await router.push({ name: 'productionLibraryDetail', params: { libraryId: id } })
}
async function create() {
  if (busy.value) return
  const version = scopeVersion
  working.value = true; error.value = ''; notice.value = ''
  try {
    const check = scopeCheck(), library = await productionAPI.createLibrary(name.value, description.value); check()
    createVisible.value = false; name.value = ''; description.value = ''
    await router.push({ name: 'productionLibraryDetail', params: { libraryId: library.id } })
  } catch (e) { if (!disposed && version === scopeVersion) error.value = message(e) }
  finally { if (version === scopeVersion) working.value = false }
}
watch(() => auth.effectiveTenantId, () => {
  scopeVersion++; libraries.value = []
  if (scrollArea.value) scrollArea.value.scrollTop = 0
  working.value = false; createVisible.value = false; name.value = ''; description.value = ''
  load()
})
function mayLeave() { if (working.value) { notice.value = '正在创建资料库，请等待完成后离开。'; return false } return true }
function beforeUnload(event: BeforeUnloadEvent) { if (working.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(mayLeave)
onMounted(async () => {
  window.addEventListener('beforeunload', beforeUnload)
  await load()
  await nextTick()
  if (scrollArea.value) scrollArea.value.scrollTop = libraryListState(auth.effectiveTenantId).scrollTop
})
onBeforeUnmount(() => {
  libraryListState(auth.effectiveTenantId).scrollTop = scrollArea.value?.scrollTop ?? 0
  disposed = true; scopeVersion++
  window.removeEventListener('beforeunload', beforeUnload)
})
</script>

<template>
  <main class="libraries">
    <header class="page-header">
      <div class="page-title">
        <div class="title-row">
          <h2><ResourceIcon type="knowledge" :size="24" />资料库</h2>
          <div class="header-actions">
            <t-button v-if="canEdit" variant="text" theme="default" size="small" class="header-action-btn" :disabled="busy" @click="createVisible = true">
              <template #icon><t-icon name="folder-add" size="16px" /></template>
              创建资料库
            </t-button>
          </div>
        </div>
        <p class="page-subtitle">按项目组织清洗后的资料，独立管理生产过程和成果。</p>
      </div>
    </header>
    <div v-if="error" class="page-alert"><t-alert theme="error" :message="error" :close="false" /></div>
    <div v-if="notice" class="page-alert"><t-alert theme="success" :message="notice" :close="false" /></div>
    <div v-if="loading" class="libraries-main loading-state"><t-loading size="small" /><span>正在加载…</span></div>
    <div v-else ref="scrollArea" class="libraries-main">
      <div v-if="libraries.length" class="cards">
        <button v-for="l in libraries" :key="l.id" type="button" class="library-card" :disabled="busy" @click="openLibrary(l.id)">
          <div class="card-header"><span class="library-avatar"><t-icon name="folder" size="18px" /></span><span class="card-title">{{ l.name }}</span></div>
          <div class="card-content"><p class="card-description">{{ l.description || '项目生产资料' }}</p></div>
          <div class="card-bottom"><span class="library-meta">{{ l.document_count }} 份资料</span><span class="library-meta">{{ new Date(l.created_at).toLocaleDateString('zh-CN') }}</span></div>
        </button>
      </div>
      <EmptyState v-else title="还没有资料库" description="创建项目资料库，开始整理清洗后的资料。" icon="folder">
        <t-button v-if="canEdit" theme="primary" @click="createVisible = true">创建资料库</t-button>
      </EmptyState>
    </div>
    <t-dialog v-model:visible="createVisible" header="创建资料库" :footer="false" width="520px">
      <form @submit.prevent="create" class="create-form">
        <p class="dialog-hint">用于项目分组管理，与知识库独立；资料仍按个人和空间隔离。</p>
        <label>名称<t-input v-model="name" maxlength="100" placeholder="例如：商业化项目" /></label>
        <label>项目说明<t-textarea v-model="description" maxlength="600" :autosize="{ minRows: 3, maxRows: 6 }" /></label>
        <div v-if="error" class="page-alert"><t-alert theme="error" :message="error" :close="false" /></div>
        <div class="dialog-actions">
          <t-button variant="outline" :disabled="busy" @click="createVisible = false">取消</t-button>
          <t-button theme="primary" type="submit" :disabled="busy || !name.trim()">创建</t-button>
        </div>
      </form>
    </t-dialog>
  </main>
</template>

<style scoped lang="less">
@import './libraries.less';
</style>
