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
    <SettingDrawer v-model:visible="adding" :title="t('settings.skills.addSkill')"
      :description="t(addStep === 0 ? 'serverTools.addDescription' : 'serverTools.confirmDescription')"
      :icon="SKILL_ICON" width="680px" :min-width="560" :max-width="920"
      storage-key="setting-drawer:width:skill-catalog-add" :confirm-loading="uploading"
      :confirm-disabled="uploading || (addStep === 0 && !pendingFile && !source.trim())"
      :confirm-text="t(addStep === 0 ? 'common.next' : 'settings.skills.addFinish')"
      :cancel-disabled="uploading" :close-on-overlay-click="!uploading" :close-on-esc-keydown="!uploading"
      @confirm="handleAddPrimary">
      <template #header-extra>
        <nav class="skill-add-steps" :aria-label="t('settings.skills.addProgress')">
          <div v-for="(title, index) in [t('common.add'), t('common.confirm')]" :key="index"
            class="skill-add-step" :class="{ 'is-active': addStep === index, 'is-done': addStep > index }"
            :aria-current="addStep === index ? 'step' : undefined">
            <span class="skill-add-step__marker">
              <t-icon v-if="addStep > index" name="check" />
              <template v-else>{{ index + 1 }}</template>
            </span>
            <span class="skill-add-step__title">{{ title }}</span>
            <span v-if="index === 0" class="skill-add-step__line" aria-hidden="true" />
          </div>
        </nav>
      </template>
      <template #footer-left>
        <t-button v-if="addStep > 0" variant="outline" :disabled="uploading" @click="addStep = 0">
          {{ t('settings.sandbox.back') }}
        </t-button>
      </template>

      <template v-if="addStep === 0">
        <section class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ t('settings.sandbox.skillSourceSection') }}</h4>
          <p class="installer-model-hint">{{ t('settings.sandbox.skillSourceSectionHint', { size: MAX_SKILL_BUNDLE_SIZE_MB }) }}</p>
          <t-input v-model="source" :disabled="uploading || !!pendingFile || !!registeredCatalog"
            :placeholder="t('settings.sandbox.skillSourcePlaceholder')" @enter="handleAddPrimary" />
        </section>
        <section class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ t('settings.sandbox.skillUploadSection') }}</h4>
          <p class="installer-model-hint">{{ t('settings.sandbox.skillUploadSectionHint', { size: MAX_SKILL_BUNDLE_SIZE_MB }) }}</p>
          <input ref="fileInput" type="file" accept=".zip,application/zip" class="file-input-hidden"
            :disabled="uploading || !!registeredCatalog" @change="chooseFile" />
          <div class="file-upload-area" :class="{ 'has-file': !!pendingFile, 'is-disabled': uploading || !!registeredCatalog }"
            role="button" :tabindex="uploading || registeredCatalog ? -1 : 0"
            :aria-label="t('settings.sandbox.skillUploadClick')" :aria-disabled="uploading || !!registeredCatalog"
            @click="openFilePicker" @keydown.enter.prevent="openFilePicker" @keydown.space.prevent="openFilePicker"
            @dragover.prevent @dragenter.prevent @drop.prevent="dropFile">
            <div class="file-upload-content">
              <div class="file-upload-icon-wrap" aria-hidden="true">
                <t-icon name="cloud-upload" size="32px" class="upload-icon" />
              </div>
              <div class="upload-text">
                <span v-if="pendingFile" class="upload-file-name">{{ t('settings.skills.addFileSelected', { name: pendingFile.name }) }}</span>
                <template v-else>
                  <span class="upload-primary-text">{{ t('settings.sandbox.skillUploadClick') }}</span>
                  <span class="upload-secondary-text">{{ t('settings.sandbox.skillUploadDrag') }}</span>
                </template>
              </div>
              <t-progress v-if="uploading && pendingFile" :percentage="progress" size="small" />
            </div>
          </div>
          <t-button v-if="pendingFile && !registeredCatalog" variant="text" size="small" :disabled="uploading" @click="clearFile">
            {{ t('settings.skills.addClearFile') }}
          </t-button>
        </section>
      </template>
      <template v-else-if="registeredCatalog">
        <article class="parsed-skill">
          <div class="parsed-skill__header">
            <span class="parsed-skill__badge" :style="skillBadgeStyle(registeredCatalog.name)" aria-hidden="true">
              {{ skillInitial(registeredCatalog.name) }}
            </span>
            <h3 :title="registeredCatalog.name">{{ registeredCatalog.name }}</h3>
            <t-tag v-if="registeredCatalog.version" size="small">{{ registeredCatalog.version }}</t-tag>
          </div>
          <p v-if="registeredCatalog.description" :title="registeredCatalog.description">{{ registeredCatalog.description }}</p>
        </article>
        <section class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ t('serverTools.defaultSandbox') }}</h4>
          <t-loading v-if="sandboxLoading" :text="t('settings.sandbox.loading')" />
          <p v-else-if="sandboxLoadFailed" class="installer-model-hint">{{ t('settings.sandbox.loadFailed') }}</p>
          <p v-else-if="!sandboxConfigs.length" class="installer-model-hint">{{ t('serverTools.sandboxNotConfigured') }}</p>
          <div v-for="sandbox in sandboxConfigs" v-else :key="sandbox.id" class="sandbox-pick--status">
            <SandboxBackendBadge :type="sandbox.sandbox_type" size="sm" />
            <div class="sandbox-pick__text">
              <span class="sandbox-pick__name">{{ sandbox.name }}</span>
              <span class="sandbox-pick__meta">{{ t(`settings.sandbox.backends.${sandbox.sandbox_type}`) }}</span>
              <span v-if="sandbox.description" class="sandbox-pick__meta">{{ sandbox.description }}</span>
            </div>
            <t-tag size="small" variant="light">{{ t(sandboxScriptsDisabled ? 'serverTools.disabled' : 'serverTools.existingConfiguration') }}</t-tag>
          </div>
          <p class="installer-model-hint">{{ t('serverTools.defaultSandboxHint') }}</p>
        </section>
      </template>
    </SettingDrawer>
    <SkillFilesDrawer v-model:visible="filesVisible" :catalog-id="selected?.id" :skill-name="selected?.name || ''" />
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { listSkillCatalog, registerSkillCatalogFromFile, registerSkillCatalogFromSource, deleteSkillCatalog, setSkillCatalogEnabled, type SkillCatalogItem, type SkillCatalogRegisterResult } from '@/api/skill'
import ToolShareButton from '@/components/ToolShareButton.vue'
import SkillFilesDrawer from '@/components/SkillFilesDrawer.vue'
import { useConfirmDelete } from '@/components/settings/useConfirmDelete'
import { checkSkillBundle } from '@/utils/skillBundleValidation'
import { MAX_SKILL_BUNDLE_SIZE_BYTES, MAX_SKILL_BUNDLE_SIZE_MB } from '@/utils'
import { groupToolResources } from '@/utils/toolResourceGroups'
import { matchesResourceQuery } from '@/utils/resourceListSearch'
import { useAssistantDataChange } from '@/utils/assistantDataChange'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import SandboxBackendBadge from '@/components/settings/SandboxBackendBadge.vue'
import { SKILL_ICON } from '@/types/mention'
import { isNamedSandboxBackend, listSandboxConfigs, type SandboxConfigRecord } from '@/api/system'

defineProps<{ initialSandboxId?: string }>()
const emit = defineEmits<{ count: [value: number] }>()
const { t } = useI18n()
const confirmDelete = useConfirmDelete()
const catalog = ref<SkillCatalogItem[]>([])
const loading = ref(true)
const query = ref('')
const groups = computed(() => groupToolResources(catalog.value.filter(row => matchesResourceQuery(row, query.value))))
const adding = ref(false)
const addStep = ref(0)
const registeredCatalog = ref<SkillCatalogRegisterResult | null>(null)
const uploading = ref(false)
const pendingFile = ref<File | null>(null)
const source = ref('')
const progress = ref(0)
const fileInput = ref<HTMLInputElement>()
const filesVisible = ref(false)
const selected = ref<SkillCatalogItem>()
const busyIds = ref(new Set<string>())
const sandboxConfigs = ref<Array<Pick<SandboxConfigRecord, 'id' | 'name' | 'description' | 'sandbox_type'>>>([])
const sandboxLoading = ref(false)
const sandboxLoadFailed = ref(false)
const sandboxScriptsDisabled = ref(false)
let sandboxLoadId = 0

async function loadSandboxConfigs() {
  const loadId = ++sandboxLoadId
  sandboxLoading.value = true; sandboxLoadFailed.value = false; sandboxConfigs.value = []; sandboxScriptsDisabled.value = false
  try {
    const response = await listSandboxConfigs()
    if (loadId !== sandboxLoadId) return
    sandboxConfigs.value = (response.data || []).filter(row => isNamedSandboxBackend(row.sandbox_type))
      .map(({ id, name, description, sandbox_type }) => ({ id, name, description, sandbox_type }))
    sandboxScriptsDisabled.value = !!response.workspace_scripts_disabled
  } catch {
    if (loadId === sandboxLoadId) sandboxLoadFailed.value = true
  } finally {
    if (loadId === sandboxLoadId) sandboxLoading.value = false
  }
}

async function loadCatalog() {
  try { catalog.value = (await listSkillCatalog()).data || []; emit('count', catalog.value.length) }
  catch (err: any) { MessagePlugin.error(err?.message || t('settings.sandbox.skillUploadFailed')) }
  finally { loading.value = false }
}
function openAdd() {
  if (uploading.value) return
  registeredCatalog.value = null; clearFile(); source.value = ''; addStep.value = 0; adding.value = true
  void loadSandboxConfigs()
}
function skillInitial(name: string): string {
  return (Array.from((name || '').replace(/^[^\p{L}\p{N}]+/u, ''))[0] || '?').toUpperCase()
}
function skillBadgeStyle(name: string): Record<string, string> {
  const hues = ['#366ef4', '#0594fa', '#00a870', '#8e56dd', '#e37318', '#d6418f', '#5b5bd6', '#b07b3b']
  let hash = 0
  for (const ch of name || '') hash = (hash * 31 + ch.codePointAt(0)!) >>> 0
  return { '--skill-hue': hues[hash % hues.length] }
}
function viewFiles(skill: SkillCatalogItem) { selected.value = skill; filesVisible.value = true }
function chooseFile(event: Event) {
  selectFile((event.target as HTMLInputElement).files?.[0])
}
function selectFile(file?: File) {
  if (uploading.value || registeredCatalog.value) return
  if (!file) return
  if (file.size > MAX_SKILL_BUNDLE_SIZE_BYTES) { MessagePlugin.error(t('settings.sandbox.skillBundleTooLarge', { size: MAX_SKILL_BUNDLE_SIZE_MB })); return }
  pendingFile.value = file
}
function dropFile(event: DragEvent) { selectFile(event.dataTransfer?.files[0]) }
function openFilePicker() { if (!uploading.value && !registeredCatalog.value) fileInput.value?.click() }
function clearFile() {
  if (uploading.value || registeredCatalog.value) return
  pendingFile.value = null
  if (fileInput.value) fileInput.value.value = ''
}
async function handleAddPrimary() {
  if (uploading.value) return
  if (addStep.value === 1) { adding.value = false; return }
  if (registeredCatalog.value) { addStep.value = 1; return }
  await upload()
}
async function upload() {
  if (uploading.value || registeredCatalog.value) return
  uploading.value = true; progress.value = 0
  try {
    if (pendingFile.value) {
      const issue = await checkSkillBundle(pendingFile.value)
      if (issue) throw new Error(t(issue === 'invalidZip' ? 'settings.sandbox.skillBundleInvalidZip' : 'settings.sandbox.skillBundleMissingManifest'))
      registeredCatalog.value = (await registerSkillCatalogFromFile(pendingFile.value, value => { progress.value = value })).data
    } else if (source.value.trim()) registeredCatalog.value = (await registerSkillCatalogFromSource(source.value.trim())).data
    else return
    addStep.value = 1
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
.installer-model-hint {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
}

// Reuse the original skill catalog drawer's stepper, upload and sandbox row styles.
.skill-add-steps {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
}
.skill-add-step {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  color: var(--td-text-color-placeholder);
  transition: color var(--app-motion-fast) ease;
  &:not(:last-child) { flex: 1; }
  &.is-active { color: var(--td-brand-color); }
  &.is-done { color: var(--td-text-color-secondary); }
}
.skill-add-step__marker {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  flex-shrink: 0;
  border: 1px solid currentColor;
  border-radius: 50%;
  font-size: var(--app-text-xs);
  font-weight: 600;
  line-height: 1;
  .is-active & { background: var(--td-brand-color); border-color: var(--td-brand-color); color: #fff; }
  .is-done & { background: color-mix(in srgb, var(--td-brand-color) 12%, transparent); border-color: color-mix(in srgb, var(--td-brand-color) 35%, transparent); color: var(--td-brand-color); }
}
.skill-add-step__title {
  overflow: hidden;
  font-size: var(--app-text-md);
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.skill-add-step__line {
  flex: 1;
  min-width: 16px;
  height: 1px;
  margin: 0 4px;
  background: var(--td-component-stroke);
  .is-done & { background: color-mix(in srgb, var(--td-brand-color) 35%, transparent); }
}
.file-input-hidden { display: none; }
.file-upload-area {
  border: 1px dashed var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, background var(--app-motion-fast) ease;
  &:hover:not(.is-disabled), &:focus-visible { border-color: var(--td-brand-color); background: color-mix(in srgb, var(--td-brand-color) 4%, transparent); }
  &:focus-visible { outline: 2px solid var(--td-brand-color); outline-offset: 2px; }
  &.is-disabled { cursor: not-allowed; opacity: 0.6; }
}
.file-upload-content {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 24px 20px;
  :deep(.t-progress) { width: 100%; }
}
.file-upload-icon-wrap {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 56px;
  height: 56px;
  border-radius: 50%;
  background: color-mix(in srgb, var(--td-brand-color) 12%, transparent);
}
.upload-icon { color: var(--td-brand-color); }
.upload-text { display: flex; flex-direction: column; align-items: center; gap: 4px; max-width: 100%; }
.upload-primary-text { font-size: var(--app-text-lg); font-weight: 500; color: var(--td-text-color-primary); }
.upload-secondary-text { font-size: var(--app-text-md); color: var(--td-text-color-secondary); }
.upload-file-name { font-size: var(--app-text-base); font-weight: 500; color: var(--td-brand-color); overflow-wrap: anywhere; }
.parsed-skill {
  margin: 0 0 16px;
  padding: 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  &__header { display: flex; align-items: center; gap: 10px; min-width: 0; }
  h3 { flex: 1; min-width: 0; margin: 0; font-size: var(--app-text-base); font-weight: 600; overflow-wrap: anywhere; }
  p { margin: 8px 0 0; font-size: var(--app-text-sm); color: var(--td-text-color-secondary); line-height: 1.6; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
  &__badge { display: inline-flex; align-items: center; justify-content: center; width: 32px; height: 32px; flex-shrink: 0; border-radius: var(--app-radius-lg); background: color-mix(in srgb, var(--skill-hue) 12%, transparent); color: var(--skill-hue); font-weight: 600; }
}
.sandbox-pick--status {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  min-width: 0;
  box-sizing: border-box;
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-container);
  :deep(.t-tag) { flex-shrink: 0; }
  & + & { margin-top: 8px; }
}
.sandbox-pick__text { display: flex; flex: 1; flex-direction: column; gap: 1px; min-width: 0; }
.sandbox-pick__name { font-size: var(--app-text-md); font-weight: 500; color: var(--td-text-color-primary); line-height: 1.3; overflow-wrap: anywhere; }
.sandbox-pick__meta { font-size: var(--app-text-sm); color: var(--td-text-color-secondary); line-height: 1.5; overflow-wrap: anywhere; }
@media (max-width: 480px) {
  .sandbox-pick--status { flex-wrap: wrap; }
  .sandbox-pick__text { flex-basis: calc(100% - 36px); }
}
</style>
