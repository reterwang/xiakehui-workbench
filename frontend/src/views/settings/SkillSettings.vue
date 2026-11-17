<template>
  <div class="skill-settings">
    <Teleport to="#toolbox-toolbar" defer>
      <t-input v-model="query" :placeholder="t('menu.search')" clearable :aria-label="t('menu.search')" />
    </Teleport>
    <t-loading v-if="loading" :text="t('common.loading')" />
    <template v-else>
      <section v-for="group in groups" :key="group.key" class="tool-section">
        <h3>{{ t(`serverTools.${group.key}`) }} <span>{{ group.rows.length }}</span></h3>
        <p v-if="!group.rows.length" class="empty">{{ t('common.noResult') }}</p>
        <div v-else class="skill-grid">
          <article v-for="skill in group.rows" :key="skill.id" class="skill-card">
            <div class="card-title"><strong>{{ skill.name }}</strong><t-tag v-if="skill.version" size="small">{{ skill.version }}</t-tag></div>
            <p class="description">{{ skill.description }}</p>
            <div class="card-footer">
              <t-button variant="text" size="small" @click="viewFiles(skill)">{{ t('serverTools.files') }}</t-button>
              <span>{{ t(skill.enabled ? 'serverTools.ready' : 'serverTools.disabled') }}</span>
              <template v-if="skill.can_manage">
                <ToolShareButton v-if="skill.resource_group !== 'builtin'" kind="skill" :resource-id="skill.id" :name="skill.name" @changed="loadCatalog" />
                <t-switch :value="!!skill.enabled" :disabled="busyIds.has(skill.id)" :aria-label="`${skill.name} · ${t('serverTools.enabled')}`" @change="toggle(skill)" />
                <t-button variant="text" theme="danger" size="small" @click="remove(skill)">{{ t('common.delete') }}</t-button>
              </template>
            </div>
          </article>
        </div>
      </section>
    </template>
    <t-dialog v-model:visible="adding" :header="t('settings.skills.addSkill')" :confirm-btn="{ content: t('serverTools.upload'), loading: uploading, disabled: uploading || (!pendingFile && !source.trim()) }"
      :cancel-btn="{ content: t('common.cancel'), disabled: uploading }" :close-on-overlay-click="!uploading" :close-btn="!uploading" @confirm="upload">
      <p>{{ t('serverTools.description') }}</p>
      <input ref="fileInput" type="file" accept=".zip,application/zip" :disabled="uploading" @change="chooseFile" />
      <p v-if="pendingFile">{{ pendingFile.name }}</p>
      <t-input v-model="source" :disabled="uploading || !!pendingFile" :placeholder="t('serverTools.source')" />
      <t-progress v-if="uploading && pendingFile" :percentage="progress" />
    </t-dialog>
    <SkillFilesDrawer v-model:visible="filesVisible" :catalog-id="selected?.id" :skill-name="selected?.name || ''" />
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { listSkillCatalog, registerSkillCatalogFromFile, registerSkillCatalogFromSource, deleteSkillCatalog, setSkillCatalogEnabled, type SkillCatalogItem } from '@/api/skill'
import ToolShareButton from '@/components/ToolShareButton.vue'
import SkillFilesDrawer from '@/components/SkillFilesDrawer.vue'
import { useConfirmDelete } from '@/components/settings/useConfirmDelete'
import { checkSkillBundle } from '@/utils/skillBundleValidation'
import { MAX_SKILL_BUNDLE_SIZE_BYTES, MAX_SKILL_BUNDLE_SIZE_MB } from '@/utils'
import { groupToolResources } from '@/utils/toolResourceGroups'
import { matchesResourceQuery } from '@/utils/resourceListSearch'
import { useAssistantDataChange } from '@/utils/assistantDataChange'

defineProps<{ initialSandboxId?: string }>()
const emit = defineEmits<{ count: [value: number] }>()
const { t } = useI18n()
const confirmDelete = useConfirmDelete()
const catalog = ref<SkillCatalogItem[]>([])
const loading = ref(true)
const query = ref('')
const groups = computed(() => groupToolResources(catalog.value.filter(row => matchesResourceQuery(row, query.value))))
const adding = ref(false)
const uploading = ref(false)
const pendingFile = ref<File | null>(null)
const source = ref('')
const progress = ref(0)
const fileInput = ref<HTMLInputElement>()
const filesVisible = ref(false)
const selected = ref<SkillCatalogItem>()
const busyIds = ref(new Set<string>())

async function loadCatalog() {
  try { catalog.value = (await listSkillCatalog()).data || []; emit('count', catalog.value.length) }
  catch (err: any) { MessagePlugin.error(err?.message || t('settings.sandbox.skillUploadFailed')) }
  finally { loading.value = false }
}
function openAdd() { pendingFile.value = null; source.value = ''; adding.value = true; if (fileInput.value) fileInput.value.value = '' }
function viewFiles(skill: SkillCatalogItem) { selected.value = skill; filesVisible.value = true }
function chooseFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  if (file.size > MAX_SKILL_BUNDLE_SIZE_BYTES) { MessagePlugin.error(t('settings.sandbox.skillBundleTooLarge', { size: MAX_SKILL_BUNDLE_SIZE_MB })); return }
  pendingFile.value = file
}
async function upload() {
  if (uploading.value) return
  uploading.value = true; progress.value = 0
  try {
    if (pendingFile.value) {
      const issue = await checkSkillBundle(pendingFile.value)
      if (issue) throw new Error(t(issue === 'invalidZip' ? 'settings.sandbox.skillBundleInvalidZip' : 'settings.sandbox.skillBundleMissingManifest'))
      await registerSkillCatalogFromFile(pendingFile.value, value => { progress.value = value })
    } else if (source.value.trim()) await registerSkillCatalogFromSource(source.value.trim())
    else return
    adding.value = false
    MessagePlugin.success(t('serverTools.uploaded'))
    await loadCatalog()
  } catch (err: any) { MessagePlugin.error(err?.message || t('settings.sandbox.skillUploadFailed')) }
  finally { uploading.value = false }
}
async function toggle(skill: SkillCatalogItem) {
  if (!skill.can_manage || busyIds.value.has(skill.id)) return
  busyIds.value.add(skill.id)
  try { await setSkillCatalogEnabled(skill.id, !skill.enabled); await loadCatalog() }
  catch (err: any) { MessagePlugin.error(err?.message || t('settings.sandbox.skillUploadFailed')) }
  finally { busyIds.value.delete(skill.id) }
}
function remove(skill: SkillCatalogItem) {
  if (!skill.can_manage) return
  confirmDelete({ body: t('serverTools.deleteConfirm', { name: skill.name }), onConfirm: async () => {
    try { await deleteSkillCatalog(skill.id); await loadCatalog() }
    catch (err: any) { MessagePlugin.error(err?.message || t('settings.sandbox.skillUploadFailed')) }
  } })
}
onMounted(loadCatalog)
useAssistantDataChange(() => { void loadCatalog() })
defineExpose({ openAdd })
</script>
<style scoped lang="less">
.skill-settings { width: 100%; }
.tool-section { margin-bottom: 28px; h3 { display:flex; gap:10px; align-items:center; font-size:16px; } h3 span,.empty { color:var(--td-text-color-secondary); font-size:13px; } }
.skill-grid { display:grid; grid-template-columns:repeat(auto-fill,minmax(320px,1fr)); gap:14px; }
.skill-card { display:flex; flex-direction:column; padding:18px; border:1px solid var(--td-component-border); border-radius:10px; background:var(--td-bg-color-container); }
.card-title,.card-footer { display:flex; align-items:center; gap:8px; flex-wrap:wrap; }
.description { color:var(--td-text-color-secondary); white-space:pre-wrap; overflow-wrap:anywhere; flex:1; }
.card-footer { margin-top:12px; font-size:12px; color:var(--td-text-color-secondary); }
input[type=file] { display:block; margin:16px 0; }
</style>
