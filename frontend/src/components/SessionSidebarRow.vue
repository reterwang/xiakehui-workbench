<template>
  <div :class="[
    'submenu_item',
    !isProject && activePath === item.path ? 'submenu_item_active' : '',
    menuOpen ? 'submenu_item--menu-open' : '',
    menuOptions.length ? 'submenu_item--has-menu' : '',
    showUnread ? 'submenu_item--unread' : '',
  ]" @click="emit('navigate')" @pointerenter="revealTitle" @pointerleave="stopTitleScroll">
    <form v-if="titleEditing" class="session-title-edit" @submit.prevent="submitTitleEdit" @click.stop>
      <input ref="titleInputRef" v-model="titleDraft" class="session-title-edit__input"
        :maxlength="SESSION_TITLE_MAX_LENGTH" @keydown.esc.prevent="cancelTitleEdit" @blur="submitTitleEdit" />
    </form>
    <button v-else type="button" class="session-row-link" :aria-current="!isProject && activePath === item.path ? 'page' : undefined"
      :aria-label="item.title" :aria-expanded="projectExpanded"
      @click.stop="emit('navigate')">
      <span class="submenu_title" :class="{ 'submenu_title--project': isProject }">
        <t-icon :name="isProject ? (projectExpanded ? 'folder-open' : 'folder') : 'chat-bubble'"
          class="session-type-icon" aria-hidden="true" />
        <span ref="titleViewportRef" class="submenu_title-text" :class="{ 'submenu_title-text--scrolling': titleScrolling }"
          :title="titleScrolling ? undefined : item.title"><span ref="titleTextRef">{{ item.title }}</span></span>
        <t-icon v-if="isProject" :name="projectExpanded ? 'chevron-down' : 'chevron-right'"
          class="session-row-chevron" aria-hidden="true" />
        <span v-if="apiOwnerTag" class="session-owner-tag" :class="`session-owner-tag--${apiOwnerTag.kind}`"
          :title="apiOwnerTag.full">{{ apiOwnerTag.label }}</span>
      </span>
      <span v-if="folderLabel" class="session-row-folder" :title="folderLabel">
        <t-icon name="folder" /><span>{{ folderLabel }}</span>
      </span>
      <span v-if="item.match_excerpt" class="session-row-excerpt" :title="item.match_excerpt">{{ item.match_excerpt }}</span>
    </button>
    <div v-if="menuOptions.length || hasBadge || pinAction" class="session-row-menu-wrap" @click.stop>
      <span v-if="running" class="session-row-badge session-running-indicator" role="status"
        :aria-label="t('menu.sessionInProgress')" :title="t('menu.sessionInProgress')">
        <span class="session-running-indicator__spinner" aria-hidden="true" />
      </span>
      <span v-else-if="showUnread" class="session-row-badge session-unread-indicator" role="status"
        :aria-label="t('menu.sessionUnread')" :title="t('menu.sessionUnread')">
        <span class="session-unread-indicator__dot" aria-hidden="true" />
      </span>
      <span v-else-if="item.parent_session_id" class="session-row-badge session-fork-indicator" role="img" aria-label="由其他会话分叉而来">
        <t-icon name="git-branch" class="submenu_fork_icon" />
      </span>
      <div v-if="menuOptions.length || pinAction" class="session-row-actions">
        <button v-if="pinAction" type="button" class="menu-more-wrap session-pin-button" :disabled="pinPending"
          :aria-label="t(item.is_pinned ? 'menu.unpin' : isProject ? 'sessionManagement.pinProject' : 'menu.pin')"
          :title="t(item.is_pinned ? 'menu.unpin' : isProject ? 'sessionManagement.pinProject' : 'menu.pin')"
          :aria-pressed="Boolean(item.is_pinned)" @click.stop="emit('pin')">
          <t-icon :name="item.is_pinned ? 'pin-filled' : 'pin'" aria-hidden="true" />
        </button>
        <t-popup v-if="menuOptions.length" v-model:visible="menuOpen" overlay-class-name="card-more session-action-menu-popup"
        trigger="click" destroy-on-close placement="bottom-right">
        <button type="button" class="menu-more-wrap" :aria-label="t('chatHeader.moreActions')" aria-haspopup="menu" :aria-expanded="menuOpen" @click.stop>
          <t-icon name="ellipsis" class="menu-more" />
        </button>
        <template #content>
          <div class="card-menu" @click.stop>
            <button v-for="option in menuOptions" :key="option.value" type="button" class="card-menu-item"
              :disabled="option.disabled" @click="handleMenuClick(option)">
              <component :is="option.prefixIcon" v-if="option.prefixIcon" class="icon" />
              <span>{{ option.content }}</span>
            </button>
          </div>
        </template>
        </t-popup>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { normalizeSessionTitleDraft, SESSION_TITLE_MAX_LENGTH } from './sessionTitleEdit'
import { useSessionTitleMotion } from '@/composables/useSessionTitleMotion'

interface SessionMenuOption {
  content: string
  value: string
  prefixIcon?: any
  disabled?: boolean
}

const props = withDefaults(defineProps<{
  item: { id: string; path: string; title: string; is_pinned?: boolean; user_id?: string; parent_session_id?: string; match_excerpt?: string }
  activePath: string
  menuOptions: SessionMenuOption[]
  folderLabel?: string
  running?: boolean
  unread?: boolean
  projectExpanded?: boolean
  pinAction?: boolean
  pinPending?: boolean
}>(), { projectExpanded: undefined })

const emit = defineEmits<{
  (e: 'navigate'): void
  (e: 'menu-click', data: { value: string }): void
  (e: 'rename-submit', data: { title: string }): void
  (e: 'pin'): void
}>()

const { t } = useI18n()

const menuOpen = ref(false)
const titleEditing = ref(false)
const titleDraft = ref('')
const titleInputRef = ref<HTMLInputElement | null>(null)
const titleTextRef = ref<HTMLElement | null>(null)
const titleViewportRef = ref<HTMLElement | null>(null)
const titleScrolling = ref(false)
let titleScroll: Animation | undefined
const isProject = computed(() => props.projectExpanded !== undefined)
useSessionTitleMotion(titleViewportRef, () => props.item.id, () => props.item.title)

function stopTitleScroll() {
  titleScroll?.cancel()
  titleScroll = undefined
  titleScrolling.value = false
}

function revealTitle(event: PointerEvent) {
  const viewport = titleViewportRef.value
  if (!viewport || event.pointerType === 'touch' || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const overflow = viewport.scrollWidth - viewport.clientWidth
  if (overflow <= 1) return
  titleScrolling.value = true
  titleScroll = titleTextRef.value?.animate([
    { transform: 'translateX(0)' },
    { transform: `translateX(-${overflow}px)` },
  ], { delay: 320, duration: Math.max(850, overflow * 18), fill: 'both' })
}

watch(() => [props.item.id, props.item.title, titleEditing.value], stopTitleScroll)
onScopeDispose(stopTitleScroll)

const showUnread = computed(() => Boolean(props.unread) && !props.running && props.activePath !== props.item.path)
const hasBadge = computed(() => Boolean(props.running || showUnread.value || props.item.parent_session_id))

/**
 * API/渠道会话的 owner 是合成主体（api_external_user:<tenant>:<EMP_ID> /
 * api_tenant_key:<tenant>:<keyID>），不是真实账号。为方便管理员稽核"这条是谁的"，
 * 在标题旁渲染一个小徽标：外部员工会话取 sub（可读标识），平台 key 会话标 generic。
 * 普通账号会话（user_id 为空或为真实用户 UUID）不显示。
 */
interface ApiOwnerTag { kind: 'user' | 'key'; label: string; full: string }
const API_EXTERNAL_USER_PREFIX = 'api_external_user:'
const API_TENANT_KEY_PREFIX = 'api_tenant_key:'

const apiOwnerTag = computed<ApiOwnerTag | null>(() => {
  const uid = props.item.user_id || ''
  if (uid.startsWith(API_EXTERNAL_USER_PREFIX)) {
    const tail = uid.slice(API_EXTERNAL_USER_PREFIX.length)
    const segments = tail.split(':').filter(Boolean)
    const label = segments.length ? segments[segments.length - 1] : tail
    return label ? { kind: 'user', label, full: uid } : null
  }
  if (uid.startsWith(API_TENANT_KEY_PREFIX)) {
    return { kind: 'key', label: 'API', full: uid }
  }
  return null
})

const startTitleEdit = (): void => {
  menuOpen.value = false
  titleDraft.value = props.item.title || ''
  titleEditing.value = true
  nextTick(() => {
    titleInputRef.value?.focus()
    titleInputRef.value?.select()
  })
}

const cancelTitleEdit = (): void => {
  titleEditing.value = false
  titleDraft.value = ''
}

const submitTitleEdit = (): void => {
  // Enter 会先触发 form submit，随后 input blur 再进一次；必须同步退出编辑态防重入。
  if (!titleEditing.value) return
  const nextTitle = normalizeSessionTitleDraft(titleDraft.value)
  const currentTitle = normalizeSessionTitleDraft(props.item.title || '')
  titleEditing.value = false
  titleDraft.value = ''
  if (!nextTitle || nextTitle === currentTitle) return
  emit('rename-submit', { title: nextTitle })
}

const handleMenuClick = (option: SessionMenuOption): void => {
  if (option.value === 'rename') {
    startTitleEdit()
    return
  }
  menuOpen.value = false
  emit('menu-click', { value: option.value })
}
</script>

<style scoped lang="less">
.session-row-link {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  align-items: stretch;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-xs);
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;

  &:focus-visible {
    outline: 1px solid var(--td-brand-color);
    outline-offset: 1px;
  }
}

.submenu_title {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  overflow: hidden;
}

.session-type-icon {
  width: 14px;
  flex: 0 0 14px;
  font-size: 14px;
  color: var(--td-text-color-secondary);
}

.submenu_title-text {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.submenu_title--project .submenu_title-text { flex: 0 1 auto; }
.submenu_title-text--scrolling { text-overflow: clip; }
.submenu_title-text--scrolling > span { display: inline-block; }
.session-row-chevron { flex: 0 0 13px; font-size: 13px; color: var(--td-text-color-secondary); }

.session-row-folder,
.session-row-excerpt {
  margin-left: 21px;
  overflow: hidden;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-xs);
  line-height: 16px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.session-row-folder {
  display: flex;
  align-items: center;
  gap: 4px;

  span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
}

.submenu_item {
  position: relative;
}

.session-running-indicator {
  color: var(--td-brand-color);
}

.session-running-indicator__spinner {
  display: block;
  box-sizing: border-box;
  width: 12px;
  height: 12px;
  border: 1.5px solid var(--td-component-stroke);
  border-top-color: currentColor;
  border-radius: 50%;
  animation: wk-spin 0.8s linear infinite;
}

@media (prefers-reduced-motion: reduce) {
  .session-running-indicator__spinner {
    animation: none;
  }
}

.session-unread-indicator__dot {
  display: block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--td-brand-color);
}

.submenu_item--unread .submenu_title-text {
  font-weight: 500;
}

.session-row-menu-wrap {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
}

.session-row-actions { display: flex; align-items: center; }
.session-pin-button[aria-pressed="true"] { color: var(--td-brand-color); }

.session-row-badge {
  width: 20px;
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.session-fork-indicator .submenu_fork_icon { font-size: var(--app-text-sm); }

@media (hover: hover) and (pointer: fine) {
  .submenu_item:not(:hover):not(:has(:focus-visible)):not(.submenu_item--menu-open) {
    .session-row-actions {
      width: 0;
      overflow: hidden;
      opacity: 0;
      pointer-events: none;
    }
    .session-row-chevron { display: none; }
  }
}

.session-title-edit {
  flex: 1 1 auto;
  min-width: 0;
}

.session-title-edit__input {
  width: 100%;
  height: 26px;
  padding: 0 8px;
  border: 1px solid var(--td-brand-color);
  border-radius: 5px;
  color: var(--td-text-color-primary);
  background: var(--td-bg-color-container);
  font-size: var(--app-text-base);
  line-height: 24px;
  outline: none;
  box-shadow: 0 0 0 2px var(--td-brand-color-light);
}

.menu-more-wrap {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: 0;
  border-radius: 5px;
  color: inherit;
  background: transparent;
  cursor: pointer;
  transition: background-color var(--app-motion-fast) ease, color var(--app-motion-fast) ease;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }
}

// 合成 owner（api_external_user / api_tenant_key）会话的"提问人"徽标。
// 父级 .submenu_title 是 flex，故必须 flex:0 0 auto，标题省略号只压缩标题文本。
.session-owner-tag {
  flex: 0 0 auto;
  margin-left: 8px;
  max-width: 108px;
  height: 16px;
  padding: 0 6px;
  box-sizing: border-box;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: var(--app-text-xs);
  line-height: 15px;
  font-weight: 400;
  border-radius: var(--app-radius-xs);

  &--user {
    color: var(--td-brand-color);
    background: var(--td-brand-color-light);
    border: 0.5px solid var(--td-brand-color-light-active);
  }

  &--key {
    color: var(--td-text-color-secondary);
    background: var(--td-bg-color-container-hover);
    border: 0.5px solid var(--td-component-stroke);
  }
}
</style>

<style lang="less">
.card-more.session-action-menu-popup {
  z-index: 3000 !important;
}

</style>
