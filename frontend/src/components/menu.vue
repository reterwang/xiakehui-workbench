<template>
    <div class="aside_box" :class="{ 'aside_box--collapsed': uiStore.sidebarCollapsed, 'aside_box--resizing': uiStore.sidebarResizing }">
        <!-- 展开时：品牌标识与助手、搜索和折叠按钮 -->
        <div class="sidebar-header" v-if="!uiStore.sidebarCollapsed">
            <RouterLink class="sidebar-brand" :class="{ 'sidebar-brand--compact': uiStore.sidebarWidth < 276 }"
                to="/platform/knowledge-bases" aria-label="侠客汇知识平台" title="侠客汇知识平台">
                <img class="sidebar-brand-mark" src="@/assets/img/xkhub-mark.svg" alt="" width="28" height="28">
                <span class="sidebar-brand-name" aria-hidden="true">
                    <strong>侠客汇</strong><span>知识平台</span>
                </span>
            </RouterLink>
            <div class="sidebar-header-actions">
                <t-tooltip v-if="assistantStore.entry === 'sidebar'" :content="assistantName" placement="bottom">
                    <AssistantButton data-guide="assistant-entry" icon-only :icon-size="18" :label="assistantName"
                        :active="assistantStore.visible" @click="assistantStore.toggle()" />
                </t-tooltip>
                <t-tooltip placement="bottom">
                    <template #content>
                        <span class="cmdk-tip">
                            <span class="cmdk-tip-label">{{ t('menu.search') }}</span>
                            <span class="cmdk-tip-keys">{{ cmdModKeyLabel }}K</span>
                        </span>
                    </template>
                    <div class="header-icon-btn" @click="commandPaletteStore.openPalette('')"
                        :aria-label="t('menu.search')">
                        <img class="header-icon-img" :src="getImgSrc('search.svg')" alt="">
                    </div>
                </t-tooltip>
                <t-tooltip :content="themeToggleLabel" placement="bottom">
                    <button type="button" class="header-icon-btn header-icon-btn--round"
                        :aria-label="themeToggleLabel" @click="toggleTheme">
                        <svg v-if="isDarkTheme" viewBox="0 0 20 20" width="16" height="16" fill="none"
                            xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                            <circle cx="10" cy="10" r="3.75" stroke="currentColor" stroke-width="1.5" />
                            <line x1="10" y1="2.25" x2="10" y2="3.75" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="10" y1="16.25" x2="10" y2="17.75" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="2.25" y1="10" x2="3.75" y2="10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="16.25" y1="10" x2="17.75" y2="10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="4.52" y1="4.52" x2="5.58" y2="5.58" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="14.42" y1="14.42" x2="15.48" y2="15.48" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="15.48" y1="4.52" x2="14.42" y2="5.58" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                            <line x1="5.58" y1="14.42" x2="4.52" y2="15.48" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                        </svg>
                        <svg v-else viewBox="0 0 20 20" width="16" height="16" fill="none"
                            xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                            <path d="M16.2 12.6A6.5 6.5 0 0 1 7.4 3.8a6.75 6.75 0 1 0 8.8 8.8Z"
                                stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                    </button>
                </t-tooltip>
                <div class="sidebar-toggle" @click="uiStore.toggleSidebar" :title="t('menu.collapseSidebar')">
                    <svg viewBox="0 0 20 20" width="16" height="16" fill="none" xmlns="http://www.w3.org/2000/svg">
                        <rect x="1.5" y="1.5" width="17" height="17" rx="3" stroke="currentColor" stroke-width="1.5" />
                        <line x1="7.5" y1="1.5" x2="7.5" y2="18.5" stroke="currentColor" stroke-width="1.5" />
                        <line x1="4" y1="7.5" x2="4" y2="12.5" stroke="currentColor" stroke-width="1.5"
                            stroke-linecap="round" />
                    </svg>
                </div>
            </div>
        </div>
        <!-- 折叠时：展开按钮 -->
        <t-tooltip v-else :content="t('menu.expandSidebar')" placement="right">
            <div class="menu_item sidebar-toggle-item" @click="uiStore.toggleSidebar">
                <div class="menu_item-box">
                    <div class="menu_icon">
                        <svg class="icon icon--toggle" viewBox="0 0 20 20" width="16" height="16" fill="none"
                            xmlns="http://www.w3.org/2000/svg">
                            <rect x="1.5" y="1.5" width="17" height="17" rx="3" stroke="currentColor"
                                stroke-width="1.5" />
                            <line x1="7.5" y1="1.5" x2="7.5" y2="18.5" stroke="currentColor" stroke-width="1.5" />
                            <line x1="5" y1="10" x2="3" y2="8" stroke="currentColor" stroke-width="1.5"
                                stroke-linecap="round" />
                            <line x1="5" y1="10" x2="3" y2="12" stroke="currentColor" stroke-width="1.5"
                                stroke-linecap="round" />
                        </svg>
                    </div>
                </div>
            </div>
        </t-tooltip>

        <!-- 空间选择器：仅在用户可切换空间时显示 -->
        <TenantSelector v-if="canAccessAllTenants && !uiStore.sidebarCollapsed" />

        <!-- 侧栏边缘拖拽调宽，拖窄时自动收缩 -->
        <PanelResizeHandle edge="right" :label="t('knowledgeStages.resizeDrawer')"
            :value="uiStore.sidebarDisplayWidth" :min="SIDEBAR_COLLAPSED_WIDTH" :max="SIDEBAR_MAX_WIDTH"
            @start="startSidebarResize" @resize="resizeSidebar" @end="uiStore.sidebarResizing = false" />

        <!-- 上半部分：新对话吸顶 + 知识库/智能体/共享空间/历史会话随滚动一起滚走 -->
        <div class="menu_top" ref="scrollContainer" @scroll="handleScroll">
            <!-- 全局搜索入口：点击打开命令面板（⌘K）。展开态移至顶部 sidebar-header 的图标按钮；
                 折叠态在此处保留为图标项 + 深色 tooltip。 -->
            <div class="menu_box menu_box--cmdk" v-if="uiStore.sidebarCollapsed">
                <t-tooltip placement="right">
                    <template #content>
                        <span class="cmdk-tip">
                            <span class="cmdk-tip-label">{{ t('menu.search') }}</span>
                            <span class="cmdk-tip-keys">{{ cmdModKeyLabel }}K</span>
                        </span>
                    </template>
                    <div class="menu_item menu_item--cmdk" @click="commandPaletteStore.openPalette('')">
                        <div class="menu_item-box">
                            <div class="menu_icon">
                                <img class="icon" :src="getImgSrc('search.svg')" alt="">
                            </div>
                        </div>
                    </div>
                </t-tooltip>
                <t-tooltip v-if="assistantStore.entry === 'sidebar'" :content="assistantName" placement="right">
                    <AssistantButton data-guide="assistant-entry" class="assistant-sidebar-entry" icon-only :icon-size="18"
                        :label="assistantName" :active="assistantStore.visible" @click="assistantStore.toggle()" />
                </t-tooltip>
                <t-tooltip :content="themeToggleLabel" placement="right">
                    <div class="menu_item menu_item--theme" role="button" tabindex="0"
                        :aria-label="themeToggleLabel" @click="toggleTheme"
                        @keydown.enter.prevent="toggleTheme" @keydown.space.prevent="toggleTheme">
                        <div class="menu_item-box">
                            <div class="menu_icon">
                                <svg v-if="isDarkTheme" viewBox="0 0 20 20" width="16" height="16" fill="none"
                                    xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                                    <circle cx="10" cy="10" r="3.75" stroke="currentColor" stroke-width="1.5" />
                                    <line x1="10" y1="2.25" x2="10" y2="3.75" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="10" y1="16.25" x2="10" y2="17.75" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="2.25" y1="10" x2="3.75" y2="10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="16.25" y1="10" x2="17.75" y2="10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="4.52" y1="4.52" x2="5.58" y2="5.58" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="14.42" y1="14.42" x2="15.48" y2="15.48" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="15.48" y1="4.52" x2="14.42" y2="5.58" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                    <line x1="5.58" y1="14.42" x2="4.52" y2="15.48" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                                </svg>
                                <svg v-else viewBox="0 0 20 20" width="16" height="16" fill="none"
                                    xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
                                    <path d="M16.2 12.6A6.5 6.5 0 0 1 7.4 3.8a6.75 6.75 0 1 0 8.8 8.8Z"
                                        stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                                </svg>
                            </div>
                        </div>
                    </div>
                </t-tooltip>
            </div>
            <div class="menu_box" :class="{ 'menu_box--sticky': item.children && !uiStore.sidebarCollapsed }"
                v-for="(item, index) in topMenuItems" :key="index">
                <t-tooltip :content="item.title" placement="right" :disabled="!uiStore.sidebarCollapsed">
                    <div @click="handleMenuClick(item.path)" @mouseenter="mouseenteMenu(item.path)"
                        @mouseleave="mouseleaveMenu(item.path)" :data-guide="`nav-${item.path}`"
                        :class="['menu_item', item.childrenPath && item.childrenPath == currentpath ? 'menu_item_c_active' : isMenuItemActive(item.path) ? 'menu_item_active' : '']">
                        <div class="menu_item-box">
                            <div class="menu_icon" :class="`menu_icon--${item.icon}`">
                                <t-icon v-if="item.icon === 'evaluation'" name="chart-analytics" size="18px" />
                                <img v-else class="icon"
                                    :src="getImgSrc(item.icon == 'zhishiku' ? knowledgeIcon : item.icon == 'agent' ? agentIcon : item.icon == 'artifact' ? artifactIcon : item.icon == 'automation' ? automationIcon : item.icon == 'toolbox' ? toolboxIcon : item.icon == 'organization' ? organizationIcon : item.icon == 'logout' ? logoutIcon : item.icon == 'setting' ? settingIcon : prefixIcon)"
                                    alt="">
                            </div>
                            <template v-if="!uiStore.sidebarCollapsed">
                                <span class="menu_title" :title="item.title">{{ item.title }}</span>
                                <span v-if="item.path === 'organizations' && orgStore.totalPendingJoinRequestCount > 0"
                                    class="menu-pending-badge"
                                    :title="t('organization.settings.pendingJoinRequestsBadge')">{{
                                        orgStore.totalPendingJoinRequestCount }}</span>
                                <span v-if="item.path === 'toolbox' && toolboxPreview.length" class="menu-toolbox-stack"
                                    :title="toolboxPreview.map((tool) => tool.key === 'browserconnection' && browserStackStatus
                                        ? `${t(tool.title)} (${t(`localBrowser.${browserStackStatus}`)})` : t(tool.title)).join(' · ')">
                                    <span v-for="tool in toolboxPreview" :key="tool.key" class="menu-toolbox-stack__item">
                                        <template v-if="tool.key === 'browserconnection'">
                                            <BrowserIcon width="12" height="12" />
                                            <i v-if="browserStackStatus" class="menu-toolbox-stack__status"
                                                :class="`is-${browserStackStatus}`" aria-hidden="true" />
                                        </template>
                                        <t-icon v-else :name="tool.icon" size="12px" />
                                    </span>
                                </span>
                            </template>
                        </div>
                    </div>
                </t-tooltip>
            </div>

            <!-- 历史会话：按来源筛选后统一按日期分组展示 -->
            <div class="submenu" v-if="!uiStore.sidebarCollapsed">
                <div v-if="showSessionSourceFilter" class="session-list-scope-header">
                    <SessionSourceFilter inline emphasized :sources="sessionSourceOptions"
                        :current="activeSessionBucketKey" @select="switchSessionBucket" />
                </div>
                <div v-if="isWebBucket" class="session-history-controls">
                    <t-input v-model="webFilters.keyword" clearable :placeholder="t('sessionManagement.search')"
                        :aria-label="t('sessionManagement.search')">
                        <template #prefix-icon><t-icon name="search" /></template>
                    </t-input>
                    <t-button v-if="zloopHistoryAvailable && !webFilters.archived" variant="outline"
                        :title="t('zloopConnection.history.title')" @click="zloopHistoryOpen = true">
                        <template #icon><t-icon name="download" /></template>{{ t('zloopConnection.history.button') }}
                    </t-button>
                </div>
                <div v-if="isWebBucket && foldersFailed" class="session-project-error" role="status">
                    {{ t('sessionManagement.folderLoadFailed') }}
                    <t-button variant="text" size="small" @click="loadSessionFolders()">{{ t('common.retry') }}</t-button>
                </div>
                <template v-if="sessionListBooting && !activeBucket">
                    <div v-for="n in 4" :key="'skel-' + n" class="submenu_item_p session-chat-row">
                        <div class="session-list-row session-list-row--flat">
                            <t-skeleton animation="gradient" class="session-list-row__body"
                                :row-col="[{ width: '100%', height: '14px' }]" />
                        </div>
                    </div>
                </template>

                <div v-else class="session-filtered-list">
                    <template v-if="activeBucket && !activeBucket.loaded && !activeBucket.failed && !activeBucket.items.length">
                        <div v-for="n in 4" :key="'bucket-skel-' + n" class="submenu_item_p session-chat-row">
                            <div class="session-list-row session-list-row--flat">
                                <t-skeleton animation="gradient" class="session-list-row__body"
                                    :row-col="[{ width: '100%', height: '14px' }]" />
                            </div>
                        </div>
                    </template>
                    <template v-else-if="activeBucket?.loaded && !activeBucket.failed && !sidebarSections.length">
                        <div class="submenu_empty">{{ emptySessionLabel }}</div>
                    </template>
                    <template v-else>
                        <section v-for="section in sidebarSections" :key="section.key" class="session-section">
                            <div v-if="section.label && section.foldable" class="session-section-header">
                                <button type="button" class="session-section-toggle"
                                    :aria-expanded="!foldedSections.has(section.key)"
                                    :aria-controls="`session-section-${section.key}`" @click="toggleFold(section.key)">
                                    {{ section.label }}
                                    <t-icon :name="foldedSections.has(section.key) ? 'chevron-right' : 'chevron-down'"
                                        class="session-section-chevron" aria-hidden="true" />
                                </button>
                                <t-button v-if="section.key === 'projects'" size="small" variant="text" shape="square"
                                    :aria-label="t('sessionManagement.createFolder')" :title="t('sessionManagement.createFolder')"
                                    :disabled="folderBusy" @click="onFolderAction('create')">
                                    <template #icon><t-icon name="add" /></template>
                                </t-button>
                            </div>
                            <div v-else-if="section.label" class="timeline_header session-list-row">{{ section.label }}</div>
                            <div v-show="!section.foldable || !foldedSections.has(section.key)" :id="`session-section-${section.key}`">
                                <template v-for="row in section.rows" :key="row.key">
                                    <div v-if="row.kind === 'label'" class="timeline_header session-list-row">{{ row.label }}</div>
                                    <div v-else class="submenu_item_p session-chat-row"
                                        :data-session-id="row.kind === 'session' ? row.item.id : undefined" :class="{
                                            'session-chat-row--active': row.kind === 'session' && row.item.path === currentSecondpath,
                                            'session-chat-row--revealed': row.kind === 'session' && revealedSessionId === row.item.id,
                                            'session-chat-row--with-details': row.kind === 'session' && Boolean(row.item.match_excerpt || isWebSearch),
                                            'session-chat-row--nested': row.kind === 'session' && row.nested,
                                        }">
                                        <div class="session-list-row session-list-row--flat">
                                            <div class="session-list-row__body">
                                                <SessionSidebarRow v-if="row.kind === 'project'" :item="row.item"
                                                    :project-expanded="!foldedSections.has(row.key)" :active-path="currentSecondpath"
                                                    :pin-action="!row.folder.archived_at" :pin-pending="folderBusy"
                                                    :menu-options="buildProjectMenuOptions(row.folder)"
                                                    @navigate="toggleFold(row.key)"
                                                    @menu-click="onFolderAction($event.value, row.folder)"
                                                    @pin="onFolderAction(row.folder.pinned_at ? 'unpin' : 'pin', row.folder)" />
                                                <SessionSidebarRow v-else :item="row.item"
                                                    :running="Boolean(sessionActivityEntries[row.item.id])"
                                                    :unread="Boolean(sessionUnread[row.item.id])"
                                                    :active-path="currentSecondpath"
                                                    :pin-action="canManageWebSession(row.item) && !webFilters.archived"
                                                    :pin-pending="pinningIds.has(row.item.id)"
                                                    :folder-label="isWebSearch ? folderLabel(row.item.folder_id) : ''"
                                                    :menu-options="buildSessionMenuOptions(row.item)"
                                                    @navigate="gotopage(row.item.path)"
                                                    @menu-click="handleSessionMenuClick($event, row.item)"
                                                    @pin="togglePin(row.item, !row.item.is_pinned)"
                                                    @rename-submit="renameSessionTitle(row.item, $event.title)" />
                                            </div>
                                        </div>
                                    </div>
                                </template>
                                <p v-if="section.empty && !section.rows.length" class="session-section-empty">{{ section.empty }}</p>
                            </div>
                        </section>
                        <div v-if="activeBucket?.loading && sidebarSections.length > 0"
                            class="session-list-loading session-list-row session-list-row--flat">
                            <span class="session-list-row__body">
                                <t-loading size="small" />
                            </span>
                        </div>
                    </template>
                    <div v-if="activeBucket?.failed" class="submenu_empty" role="status">
                        {{ t('sessionManagement.loadFailed') }}
                        <t-button size="small" variant="text" @click="loadBucketPage(activeSessionBucketKey)">
                            {{ t('common.retry') }}
                        </t-button>
                    </div>
                    <t-button v-else-if="canLoadMore" size="small" variant="text" class="session-load-more"
                        @click="loadBucketPage(activeSessionBucketKey)">{{ t('sessionManagement.loadMore') }}</t-button>
                </div>
                <button v-if="isWebBucket" type="button" class="session-archive-link" :aria-pressed="webFilters.archived"
                    @click="toggleArchiveView">
                    <t-icon :name="webFilters.archived ? 'arrow-left' : 'folder-zip'" aria-hidden="true" />
                    {{ t(webFilters.archived ? 'sessionManagement.backToChats' : 'sessionManagement.archive') }}
                </button>
            </div>
        </div>

        <t-dialog :visible="Boolean(folderDialog)" :header="folderDialogTitle" width="360px"
            :close-on-overlay-click="!folderBusy" :close-on-esc-keydown="!folderBusy"
            :confirm-btn="folderConfirmButton" :cancel-btn="{ content: t('common.cancel'), disabled: folderBusy }"
            @close="closeFolderDialog" @confirm="submitFolderDialog">
            <p v-if="folderDialog?.action === 'archive'">
                {{ t('sessionManagement.projectArchiveConfirm', { name: folderDialog.name }) }}
            </p>
            <t-select v-else-if="folderDialog?.action === 'move'" v-model="folderDraft"
                :options="folderMoveOptions" :aria-label="t('sessionManagement.folders')" />
            <form v-else @submit.prevent="submitFolderDialog">
                <t-input v-model="folderDraft" :maxlength="80" autofocus
                    :placeholder="t('sessionManagement.folderName')" :aria-label="t('sessionManagement.folderName')" />
            </form>
        </t-dialog>
        <SessionShareDialog v-if="shareSession" :session-id="shareSession.id" :title="shareSession.title || t('menu.newSession')"
            @close="shareSession = null" />
        <ZloopHistoryImportDialog v-if="zloopHistoryOpen" :key="sessionScopeKey"
            @close="zloopHistoryOpen = false" @imported="resetWebBucket()" @open="openImportedSession" />

        <!-- 下半部分：用户菜单 -->
        <div class="menu_bottom">
            <UserMenu />
        </div>

    </div>
</template>

<script setup lang="ts">
import { storeToRefs } from 'pinia';
import { onMounted, onUnmounted, watch, computed, ref, h, nextTick, defineAsyncComponent } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { getSessionsList, getSession, inheritSessionHistory, listSessionFolders, saveSessionFolder, updateSessionFolderState, type SessionFolder } from '@/api/chat';
import { getZloopStatus } from '@/api/zloop';
import { useChatResourcesStore } from '@/stores/chatResources';
import { listAllIMChannels } from '@/api/agent/index';
import SessionSidebarRow from './SessionSidebarRow.vue';
import SessionShareDialog from './SessionShareDialog.vue';
import { partitionWebSessions, type SidebarChat } from './sessionSidebarTree';
import { copyToClipboard } from '@/utils/clipboard';
import { useTheme } from '@/composables/useTheme';
import PanelResizeHandle from './PanelResizeHandle.vue';
import { SIDEBAR_COLLAPSED_WIDTH, SIDEBAR_MIN_WIDTH, SIDEBAR_MAX_WIDTH } from '@/utils/sidebarWidth';
import {
    copySessionMarkdown,
    moveSessionToFolder,
    renameSession,
    SESSION_MUTATION_EVENT,
    setSessionArchived,
    setSessionPinned,
    type SessionMutationDetail,
} from './sessionMutations';
import SessionSourceFilter from './SessionSourceFilter.vue';
import {
    SIDEBAR_BUCKET_PAGE_SIZE,
    applyBucketCountProbe,
    buildBucketDefinitions,
    bucketHasMore,
    bucketVisible,
    createEmptyBucket,
    flattenBucketItems,
    isChannelBucket,
    isChannelBucketKey,
    mergeBucketPage,
    prependSessionToWebBucket,
    type SidebarSessionBucket,
} from './sessionSidebarBuckets';
import type { SessionForGrouping } from './sessionGrouping';
import { listAllEmbedChannels } from '@/api/embed/index';
import {
    classifyDateBucket,
    configuredPlatforms,
    groupSessionsByDate,
    isPersonalWebSession,
    originGroupKey,
    resolveSessionOrigin,
    type DateBucketKey,
} from './sessionGrouping';
import {
    DEFAULT_SESSION_BUCKET_KEY,
    buildSessionSourceOptions,
    findSessionBucketKey,
    shouldShowSessionSourceFilter,
} from './sessionSidebarSourceFilter';
import { logout as logoutApi } from '@/api/auth';
import { useMenuStore } from '@/stores/menu';
import { useSessionActivityStore } from '@/stores/sessionActivity';
import { useAuthStore } from '@/stores/auth';
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities';
import { TOOLBOX_ITEMS, canAccessToolboxSection } from '@/config/toolbox';
import BrowserIcon from '@/components/icons/BrowserIcon.vue';
import { useBrowserConnectionStore } from '@/stores/browserConnection';
import { useOrganizationStore } from '@/stores/organization';
import { useUIStore } from '@/stores/ui';
import { useCommandPaletteStore } from '@/stores/commandPalette';
import { useAssistantStore } from '@/stores/assistant';
import AssistantButton from '@/components/assistant/AssistantButton.vue';
import { MessagePlugin, Icon as TIcon } from 'tdesign-vue-next';
import UserMenu from '@/components/UserMenu.vue';
import TenantSelector from '@/components/TenantSelector.vue';
import { useI18n } from 'vue-i18n';
import { useEditorResourcesStore } from '@/stores/editorResources';

const chatResources = useChatResourcesStore();
const editorResources = useEditorResourcesStore();
// Platform logos reused from IMChannelsOverviewPanel — keeps the session list
// visually consistent with the channels admin view.
import wecomLogo from '@/assets/img/im/wecom.svg';
import feishuLogo from '@/assets/img/im/feishu.svg';
import larkLogo from '@/assets/img/im/lark.svg';
import slackLogo from '@/assets/img/im/slack.svg';
import telegramLogo from '@/assets/img/im/telegram.svg';
import dingtalkLogo from '@/assets/img/im/dingtalk.svg';
import mattermostLogo from '@/assets/img/im/mattermost.svg';
import wechatLogo from '@/assets/img/im/wechat.svg';
import qqbotLogo from '@/assets/img/im/qqbot.png';

const PLATFORM_LOGO: Record<string, string> = {
    wecom: wecomLogo,
    feishu: feishuLogo,
    lark: larkLogo,
    slack: slackLogo,
    telegram: telegramLogo,
    dingtalk: dingtalkLogo,
    mattermost: mattermostLogo,
    wechat: wechatLogo,
    qqbot: qqbotLogo,
};

const platformLogo = (p: string): string => (p ? PLATFORM_LOGO[p] || '' : '');

const { t } = useI18n();
const { resolvedTheme, toggleTheme } = useTheme();
const isDarkTheme = computed(() => resolvedTheme.value === 'dark');
const themeToggleLabel = computed(() => (isDarkTheme.value ? t('theme.light') : t('theme.dark')));
const usemenuStore = useMenuStore();
const sessionActivity = useSessionActivityStore();
const { entries: sessionActivityEntries, unread: sessionUnread } = storeToRefs(sessionActivity);
let sessionActivityTimer: ReturnType<typeof setInterval> | undefined;
const authStore = useAuthStore();
const deploymentCapabilities = useDeploymentCapabilitiesStore();
const toolboxPreview = computed(() => TOOLBOX_ITEMS.filter((item) => canAccessToolboxSection(item.key, {
    currentTenantRole: authStore.currentTenantRole,
    canAccessAllTenants: authStore.canAccessAllTenants,
    hasRole: (role) => authStore.hasRole(role),
    isSupported: (capability) => deploymentCapabilities.isSupported(capability),
})));
const orgStore = useOrganizationStore();
const uiStore = useUIStore();
const browserConnection = useBrowserConnectionStore();
const browserStackStatus = computed(() => {
    if (!uiStore.sidebarBrowserStatus) return '';
    if (!browserConnection.loaded || !browserConnection.enabled || !browserConnection.device) return '';
    return browserConnection.connected ? 'connected' : 'offline';
});
watch(() => uiStore.sidebarBrowserStatus && toolboxPreview.value.some((tool) => tool.key === 'browserconnection'), (visible) => {
    if (visible && !browserConnection.loaded) browserConnection.refresh().catch(() => {});
}, { immediate: true });
const commandPaletteStore = useCommandPaletteStore();
const assistantStore = useAssistantStore();
const assistantName = computed(() => assistantStore.displayName || t('assistant.title'));

// Platform-aware label for the ⌘K hint. navigator.platform is deprecated but
// the alternatives (userAgentData.platform) aren't universally available yet;
// this check is good enough for Mac vs. non-Mac.
const isMacLike = typeof navigator !== 'undefined' && /Mac|iPod|iPhone|iPad/.test(navigator.platform || '');
const cmdModKeyLabel = isMacLike ? '⌘' : 'Ctrl';
const route = useRoute();
const router = useRouter();
const currentpath = ref('');
const sessionBuckets = ref<Record<string, SidebarSessionBucket>>({});
const bucketOrder = ref<string[]>([]);
let bucketRequestToken = 0;
let webRequestToken = 0;
let folderRequestToken = 0;
let webSearchTimer: ReturnType<typeof setTimeout> | undefined;
const sessionListBooting = ref(false);
const currentSecondpath = ref('');
const scrollContainer = ref<HTMLElement | null>(null);
const imPlatforms = ref<string[]>([]);
const embedChannelNames = ref<Record<string, string>>({});
const activeSessionBucketKey = ref(DEFAULT_SESSION_BUCKET_KEY);
const isWebBucket = computed(() => activeSessionBucketKey.value === DEFAULT_SESSION_BUCKET_KEY);
const sessionScopeKey = computed(() => `${authStore.currentUserId}:${authStore.effectiveTenantId ?? ''}`);
const ZloopHistoryImportDialog = defineAsyncComponent(() => import('./ZloopHistoryImportDialog.vue'));
const zloopHistoryAvailable = ref(false);
const zloopHistoryOpen = ref(false);
watch(sessionScopeKey, async (_, __, onCleanup) => {
    zloopHistoryOpen.value = false;
    zloopHistoryAvailable.value = false;
    if (!authStore.currentUserId || !authStore.effectiveTenantId) return;
    const controller = new AbortController();
    onCleanup(() => controller.abort());
    try {
        const status = await getZloopStatus(controller.signal);
        if (!controller.signal.aborted) zloopHistoryAvailable.value = status.available && status.data?.history_import === true;
    } catch {
        return;
    }
}, { immediate: true, flush: 'sync' });
const openImportedSession = (id: string) => void router.push({ name: 'chat', params: { chatid: id } });
const webFilters = ref({ archived: false, keyword: '' });
const isWebSearch = computed(() => isWebBucket.value && Boolean(webFilters.value.keyword.trim()));
const sessionFolders = ref<SessionFolder[]>([]);
const shareSession = ref<SessionForGrouping | null>(null);
const foldedSections = ref(new Set<string>());
const toggleFold = (key: string) => {
    if (!foldedSections.value.delete(key)) foldedSections.value.add(key);
};
const toggleArchiveView = () => {
    webFilters.value = { archived: !webFilters.value.archived, keyword: '' };
};
const emptySessionLabel = computed(() => t(isWebSearch.value ? 'sessionManagement.noMatches'
    : isWebBucket.value && webFilters.value.archived ? 'sessionManagement.noArchived' : 'menu.noSessions'));
const visibleChannelBuckets = computed(() =>
    bucketOrder.value
        .map((key) => sessionBuckets.value[key])
        .filter((bucket): bucket is SidebarSessionBucket => !!bucket && isChannelBucket(bucket) && bucketVisible(bucket)),
);
const showSessionSourceFilter = computed(() =>
    shouldShowSessionSourceFilter(visibleChannelBuckets.value.length),
);
const sessionSourceOptions = computed(() =>
    buildSessionSourceOptions(
        t('menu.myChats'),
        visibleChannelBuckets.value.map((bucket) => ({
            key: bucket.key,
            label: bucket.label,
            platform: bucket.platform,
        })),
        (platform) => platformLogo(platform),
    ),
);
const activeBucket = computed(() => sessionBuckets.value[activeSessionBucketKey.value]);
const canLoadMore = computed(() => Boolean(activeBucket.value?.loaded && !activeBucket.value.loading && bucketHasMore(activeBucket.value)));
type MenuItem = { title: string; icon: string; path: string; childrenPath?: string; children?: any[] };
const { menuArr, visibleMenuArr } = storeToRefs(usemenuStore);

// 是否可以访问所有空间
const canAccessAllTenants = computed(() => authStore.canAccessAllTenants);

// 是否处于知识库详情页（不包括全局聊天）
const isInKnowledgeBase = computed<boolean>(() => {
    return route.name === 'knowledgeBaseDetail' ||
        route.name === 'kbCreatChat' ||
        route.name === 'knowledgeBaseSettings';
});

// 是否在知识库列表页面
const isInKnowledgeBaseList = computed<boolean>(() => {
    return route.name === 'knowledgeBaseList';
});

// 是否在创建聊天页面
const isInCreatChat = computed<boolean>(() => {
    return route.name === 'globalCreatChat' || route.name === 'kbCreatChat';
});

// 是否在对话详情页
const isInChatDetail = computed<boolean>(() => route.name === 'chat');

// 是否在智能体列表页面
const isInAgentList = computed<boolean>(() => route.name === 'agentList');

// 是否在组织列表页面
const isInOrganizationList = computed<boolean>(() => route.name === 'organizationList');

// 统一的菜单项激活状态判断
const isMenuItemActive = (itemPath: string): boolean => {
    const currentRoute = route.name;

    switch (itemPath) {
        case 'knowledge-bases':
            return currentRoute === 'knowledgeBaseList' ||
                currentRoute === 'knowledgeBaseDetail' ||
                currentRoute === 'knowledgeBaseSettings';
        case 'agents':
            return currentRoute === 'agentList';
        case 'toolbox':
            return currentRoute === 'toolbox';
        case 'artifacts':
            return currentRoute === 'artifactLibrary';
        case 'automations':
            return currentRoute === 'automationList';
        case 'evaluation':
            return currentRoute === 'aiEvaluation';
        case 'organizations':
            return currentRoute === 'organizationList';
        case 'creatChat':
            return currentRoute === 'kbCreatChat' || currentRoute === 'globalCreatChat';
        case 'settings':
            return currentRoute === 'settings';
        default:
            return itemPath === currentpath.value;
    }
};

// 统一的图标激活状态判断
const getIconActiveState = (itemPath: string) => {
    const currentRoute = route.name;

    return {
        isKbActive: itemPath === 'knowledge-bases' && (
            currentRoute === 'knowledgeBaseList' ||
            currentRoute === 'knowledgeBaseDetail' ||
            currentRoute === 'knowledgeBaseSettings'
        ),
        isCreatChatActive: itemPath === 'creatChat' && (currentRoute === 'kbCreatChat' || currentRoute === 'globalCreatChat'),
        isSettingsActive: itemPath === 'settings' && currentRoute === 'settings',
        isChatActive: itemPath === 'chat' && currentRoute === 'chat'
    };
};

// 分离上下两部分菜单（使用 visibleMenuArr 以便 lite 模式过滤 logout）
const TOP_MENU_PATHS = new Set(['creatChat', 'knowledge-bases', 'artifacts', 'agents', 'automations', 'evaluation', 'toolbox', 'organizations']);

const topMenuItems = computed<MenuItem[]>(() => {
    return (visibleMenuArr.value as unknown as MenuItem[]).filter((item: MenuItem) => TOP_MENU_PATHS.has(item.path));
});

const bottomMenuItems = computed<MenuItem[]>(() => {
    return (visibleMenuArr.value as unknown as MenuItem[]).filter((item: MenuItem) => !TOP_MENU_PATHS.has(item.path));
});

// 当前知识库信息
const currentKbName = ref<string>('')
const currentKbInfo = ref<any>(null)

// 进行中的置顶/取消置顶请求，避免重复点击
const pinningIds = ref<Set<string>>(new Set())

// 「聊天」区内按日期分组（当前筛选来源）
const dateBucketLabels = computed<Record<DateBucketKey, string>>(() => ({
    pinned: t('time.pinned'),
    today: t('time.today'),
    yesterday: t('time.yesterday'),
    last7Days: t('time.last7Days'),
    last30Days: t('time.last30Days'),
    lastYear: t('time.lastYear'),
    earlier: t('time.earlier'),
}));

type SidebarRow = { kind: 'session'; key: string; item: SidebarChat; nested: boolean }
    | { kind: 'project'; key: string; item: SidebarChat; folder: SessionFolder }
    | { kind: 'label'; key: string; label: string };
type SidebarSection = { key: string; label: string; rows: SidebarRow[]; foldable?: boolean; empty?: string };
const sessionRows = (items: SidebarChat[], nested = false): SidebarRow[] => items.map((item) => ({ kind: 'session', key: item.id, item, nested }));
const byDate = (items: SidebarChat[]) => groupSessionsByDate(items, dateBucketLabels.value,
    (session) => classifyDateBucket(session.updated_at || session.created_at));

const sidebarSections = computed<SidebarSection[]>(() => {
    const items = (activeBucket.value?.items ?? []).map((item) => ({ ...item, path: `chat/${item.id}`, title: item.title || '' }));
    if (!isWebBucket.value) return byDate(items).map(({ key, label, items }) => ({ key, label, rows: sessionRows(items) }));
    if (isWebSearch.value) return items.length ? [{ key: 'results', label: '', rows: sessionRows(items) }] : [];

    const archived = webFilters.value.archived;
    const { projects, pinned, unfiled } = partitionWebSessions(items, sessionFolders.value, archived);
    const projectRows = ({ folder, sessions }: typeof projects[number]): SidebarRow[] => {
        const key = `project-${folder.id}`;
        return [
            { kind: 'project', key, folder, item: { id: folder.id, path: '', title: folder.name, is_pinned: Boolean(folder.pinned_at) } },
            ...(foldedSections.value.has(key) ? [] : sessionRows(sessions, true)),
        ];
    };
    const folderRows = projects.filter(({ folder }) => archived || !folder.pinned_at).flatMap(projectRows);
    if (archived) return [
        { key: 'archived-projects', label: t('sessionManagement.archivedProjects'), rows: folderRows, foldable: true, empty: t('sessionManagement.noProjects') },
        { key: 'archived-sessions', label: t('sessionManagement.archived'), rows: sessionRows(unfiled), foldable: true, empty: t('sessionManagement.noArchived') },
    ];
    const pinnedProjects = projects.filter(({ folder }) => folder.pinned_at)
        .sort((left, right) => (right.folder.pinned_at ?? '').localeCompare(left.folder.pinned_at ?? ''));
    pinned.sort((left, right) => (right.pinned_at ?? '').localeCompare(left.pinned_at ?? ''));
    return [
        { key: 'pinned', label: t('time.pinned'), rows: [...pinnedProjects.flatMap(projectRows), ...sessionRows(pinned)], foldable: true, empty: t('sessionManagement.noPins') },
        { key: 'projects', label: t('sessionManagement.folders'), rows: folderRows, foldable: true, empty: t('sessionManagement.noProjects') },
        { key: 'recent', label: t('sessionManagement.recent'), rows: byDate(unfiled).flatMap(({ key, label, items }) => [
            { kind: 'label' as const, key, label }, ...sessionRows(items),
        ]), foldable: true, empty: t('menu.noSessions') },
    ];
});

// Only a locally created fork requests attention; loading history and switching
// between existing sessions must not replay the entrance animation.
const pendingForkRevealId = ref('');
const revealedSessionId = ref('');
let forkRevealTimer: ReturnType<typeof setTimeout> | undefined;
usemenuStore.$onAction(({ name, args, after }) => {
    if (name !== 'updataMenuChildren' || !args[0]?.parent_session_id) return;
    const sessionId = String(args[0].id);
    after(() => { pendingForkRevealId.value = sessionId; });
});

watch(
    () => {
        const id = pendingForkRevealId.value;
        return id && !uiStore.sidebarCollapsed && currentSecondpath.value === `chat/${id}`
            && sidebarSections.value.some((section) => !foldedSections.value.has(section.key)
                && section.rows.some((row) => row.kind === 'session' && row.item.id === id))
            ? id : '';
    },
    (id) => {
        if (!id) return;
        const container = scrollContainer.value;
        const row = Array.from(container?.querySelectorAll<HTMLElement>('[data-session-id]') ?? [])
            .find((element) => element.dataset.sessionId === id);
        if (!container || !row) return;

        // Reveal within the sidebar only, without moving the conversation pane.
        const bounds = container.getBoundingClientRect();
        const rowBounds = row.getBoundingClientRect();
        if (rowBounds.top < bounds.top) container.scrollTop += rowBounds.top - bounds.top;
        else if (rowBounds.bottom > bounds.bottom) container.scrollTop += rowBounds.bottom - bounds.bottom;

        clearTimeout(forkRevealTimer);
        revealedSessionId.value = id;
        pendingForkRevealId.value = '';
        forkRevealTimer = setTimeout(() => { revealedSessionId.value = ''; }, 350);
    },
    { flush: 'post' },
);

/** 列表未撑满滚动区时自动续页（按当前可见 DOM 测量，避免折叠导致误判） */
const ensureBucketFillsViewport = async (key: string) => {
    const token = bucketRequestToken;
    const webToken = webRequestToken;
    const MAX_ITERATIONS = 20;
    for (let i = 0; i < MAX_ITERATIONS; i++) {
        await nextTick();
        await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
        if (token !== bucketRequestToken || key !== activeSessionBucketKey.value || uiStore.sidebarCollapsed
            || (key === 'web' && webToken !== webRequestToken)) break;
        const container = scrollContainer.value;
        const bucket = sessionBuckets.value[key];
        if (!container || !bucket || !bucketHasMore(bucket) || bucket.loading || bucket.failed) break;

        const hasOverflow = container.scrollHeight > container.clientHeight + 1;
        if (hasOverflow) break;

        const prevCount = bucket.items.length;
        await loadBucketPage(key);
        if ((sessionBuckets.value[key]?.items.length ?? 0) <= prevCount) break;
    }
};

type FolderDialog = { action: 'create' } | { action: 'move'; id: string }
    | { action: 'edit' | 'archive'; id: string; name: string };
const folderDialog = ref<FolderDialog | null>(null);
const folderDraft = ref('');
const folderBusy = ref(false);
const foldersFailed = ref(false);
const folderMoveOptions = computed(() => [
    { label: t('sessionManagement.unfiled'), value: 'unfiled' },
    ...sessionFolders.value.filter((folder) => !folder.archived_at).map((folder) => ({ label: folder.name, value: folder.id })),
]);
const folderDialogTitle = computed(() => {
    switch (folderDialog.value?.action) {
        case 'create': return t('sessionManagement.createFolder');
        case 'edit': return t('sessionManagement.renameFolder');
        case 'archive': return t('sessionManagement.archiveProject');
        case 'move': return t('sessionManagement.moveToFolder');
        default: return '';
    }
});
const folderConfirmButton = computed(() => {
    const action = folderDialog.value?.action;
    return {
        content: t(action === 'move' ? 'sessionManagement.move' : action === 'archive' ? 'sessionManagement.archiveProject' : 'common.save'),
        theme: 'primary' as const,
        loading: folderBusy.value,
        disabled: folderBusy.value || ((action === 'create' || action === 'edit') && !folderDraft.value.trim()),
    };
});
const folderLabel = (id: string | null | undefined) => id
    ? sessionFolders.value.find((folder) => folder.id === id)?.name || ''
    : t('sessionManagement.unfiled');

const loadSessionFolders = async (token = bucketRequestToken) => {
    const requestToken = ++folderRequestToken;
    const isCurrent = () => token === bucketRequestToken && requestToken === folderRequestToken;
    try {
        const response = await listSessionFolders();
        if (!isCurrent()) return;
        if (!response.success) throw new Error('folder list failed');
        sessionFolders.value = response.data;
        foldersFailed.value = false;
    } catch {
        if (!isCurrent()) return;
        foldersFailed.value = true;
        MessagePlugin.error(t('sessionManagement.folderLoadFailed'));
    }
};

const setProjectState = async (folderId: string, state: { pinned?: boolean; archived?: boolean }, token: number) => {
    const response = await updateSessionFolderState(folderId, state);
    if (token !== bucketRequestToken) return;
    if (!response.success) throw new Error('project update failed');
    sessionFolders.value = sessionFolders.value.map((folder) => folder.id === folderId ? response.data : folder);
    const updated = response.data;
    foldedSections.value.delete(updated.archived_at ? 'archived-projects' : updated.pinned_at ? 'pinned' : 'projects');
    if (state.archived !== undefined) resetWebBucket();
};

const onFolderAction = async (value: string, folder?: SessionFolder) => {
    if (folderBusy.value) return;
    if (value === 'create') {
        folderDraft.value = '';
        folderDialog.value = { action: 'create' };
    } else if (folder && (value === 'edit' || value === 'archive')) {
        folderDraft.value = folder.name;
        folderDialog.value = { action: value, ...folder };
    } else if (folder && ['pin', 'unpin', 'restore'].includes(value)) {
        const token = bucketRequestToken;
        folderBusy.value = true;
        try {
            await setProjectState(folder.id, value === 'restore' ? { archived: false } : { pinned: value === 'pin' }, token);
        } catch {
            if (token === bucketRequestToken) MessagePlugin.error(t('sessionManagement.folderSaveFailed'));
        } finally {
            if (token === bucketRequestToken) folderBusy.value = false;
        }
    }
};

const closeFolderDialog = () => {
    if (!folderBusy.value) folderDialog.value = null;
};

const submitFolderDialog = async () => {
    const dialog = folderDialog.value;
    if (!dialog || folderConfirmButton.value.disabled) return;
    const token = bucketRequestToken;
    folderBusy.value = true;
    try {
        if (dialog.action === 'move') {
            await moveSessionToFolder(dialog.id, folderDraft.value === 'unfiled' ? '' : folderDraft.value);
        } else if (dialog.action === 'archive') {
            await setProjectState(dialog.id, { archived: true }, token);
        } else {
            const response = await saveSessionFolder(folderDraft.value.trim(), dialog.action === 'edit' ? dialog.id : undefined);
            if (!response.success) throw new Error('folder save failed');
            if (token !== bucketRequestToken) return;
            foldedSections.value.delete('projects');
            await loadSessionFolders(token);
        }
        if (token === bucketRequestToken) folderDialog.value = null;
    } catch (error) {
        if (token === bucketRequestToken) {
            const duplicate = (error as { status?: number })?.status === 409;
            MessagePlugin.error(t(duplicate ? 'sessionManagement.folderNameTaken'
                : dialog.action === 'move' ? 'sessionManagement.moveFailed' : 'sessionManagement.folderSaveFailed'));
        }
    } finally {
        if (token === bucketRequestToken) folderBusy.value = false;
    }
};

const canManageWebSession = (item: SessionForGrouping) => isWebBucket.value
    && isPersonalWebSession(item, authStore.effectiveTenantId, authStore.currentUserId);

const sessionMenuOption = (key: string, value: string, icon: string) => ({
    content: t(key), value, prefixIcon: () => h(TIcon, { name: icon }),
});

const buildProjectMenuOptions = (folder: SessionFolder) => {
    const options = [sessionMenuOption('sessionManagement.renameFolder', 'edit', 'edit-1')];
    if (!folder.archived_at) options.push(folder.pinned_at
        ? sessionMenuOption('menu.unpin', 'unpin', 'pin-filled') : sessionMenuOption('sessionManagement.pinProject', 'pin', 'pin'));
    options.push(folder.archived_at
        ? sessionMenuOption('sessionManagement.restoreProject', 'restore', 'rollback')
        : sessionMenuOption('sessionManagement.archiveProject', 'archive', 'folder-zip'));
    return options;
};

const copyPrivateLink = async (sessionId: string) => {
    const path = router.resolve({ name: 'chat', params: { chatid: sessionId } }).href;
    const success = await copyToClipboard(new URL(path, window.location.origin).href);
    if (success) MessagePlugin.success(t('sessionManagement.privateLinkCopied'));
    else MessagePlugin.error(t('sessionManagement.linkCopyFailed'));
};

const inheritingHistory = ref(false);
const inheritHistory = async (item: SessionForGrouping) => {
    if (inheritingHistory.value) return;
    inheritingHistory.value = true;
    const token = bucketRequestToken;
    const title = t('sessionManagement.inheritedTitle', { title: item.title || t('menu.newSession') });
    try {
        const result = await inheritSessionHistory(item.id, title);
        if (token !== bucketRequestToken) return;
        const id = result.data?.session_id;
        if (!result.success || !id) throw new Error('Inherited session ID is missing');
        const now = new Date().toISOString();
        webFilters.value = { archived: false, keyword: '' };
        usemenuStore.updataMenuChildren(mapSessionRow({
            id, title, created_at: now, updated_at: now, parent_session_id: item.id,
            tenant_id: item.tenant_id, user_id: item.user_id, owner_auth_source: item.owner_auth_source,
        }));
        await router.push({ name: 'chat', params: { chatid: id } });
    } catch (error) {
        if (token !== bucketRequestToken) return;
        if ((error as { code?: string })?.code === 'FORK_NO_COMPLETED_TURN') {
            MessagePlugin.warning(t('sessionManagement.noCompletedTurn'));
        } else {
            MessagePlugin.error(t('sessionManagement.inheritFailed'));
        }
    } finally {
        inheritingHistory.value = false;
    }
};

const handleSessionMenuClick = ({ value }: { value: string }, item: SessionForGrouping) => {
    if (value === 'pin' || value === 'unpin') {
        togglePin(item, value === 'pin');
    } else if (value === 'copyMarkdown') {
        void copyMarkdown(item);
    } else if (canManageWebSession(item)) {
        if (value === 'copyPrivateLink') void copyPrivateLink(item.id);
        else if (value === 'inheritHistory') void inheritHistory(item);
        else if (value === 'share') shareSession.value = item;
        else if (value === 'move' && !folderBusy.value) {
            folderDraft.value = folderMoveOptions.value.some((option) => option.value === item.folder_id) ? item.folder_id! : 'unfiled';
            folderDialog.value = { action: 'move', id: item.id };
        } else if (value === 'archive' || value === 'restore') {
            void toggleArchive(item, value === 'archive');
        }
    }
};

const buildSessionMenuOptions = (item: SessionForGrouping) => {
    const option = sessionMenuOption;
    const options = [];
    if (authStore.currentUserId && item.user_id === authStore.currentUserId) {
        options.push(option('menu.renameSession', 'rename', 'edit-1'));
        if (!isWebBucket.value || !webFilters.value.archived) {
            options.push(item.is_pinned ? option('menu.unpin', 'unpin', 'pin-filled') : option('menu.pin', 'pin', 'pin'));
        }
    }
    if (canManageWebSession(item)) {
        options.push({
            ...option('sessionManagement.inheritHistory', 'inheritHistory', 'git-branch'),
            disabled: inheritingHistory.value,
        });
        options.push(option('sessionManagement.copyPrivateLink', 'copyPrivateLink', 'link'));
        options.push(option('sessionManagement.share', 'share', 'share'));
        options.push(option('sessionManagement.moveToFolder', 'move', 'folder-move'));
        if (item.archived_at) options.push(option('sessionManagement.restore', 'restore', 'rollback'));
        else if (!webFilters.value.archived) options.push(option('sessionManagement.archive', 'archive', 'folder-zip'));
        options.push(option('chatHeader.copyMarkdown', 'copyMarkdown', 'file-copy'));
    }
    return options;
};

const updateSessionInBuckets = (
    sessionId: string,
    patch: SessionMutationDetail['patch'] & { isNoTitle?: boolean },
) => {
    const next: Record<string, SidebarSessionBucket> = {};
    for (const [key, bucket] of Object.entries(sessionBuckets.value)) {
        next[key] = {
            ...bucket,
            items: bucket.items.map((row) => (row.id === sessionId ? { ...row, ...patch } : row)),
        };
    }
    sessionBuckets.value = next;
    syncMenuStoreFromBuckets();
};

const renameSessionTitle = async (item: SessionForGrouping, title: string) => {
    try {
        await renameSession(item.id, title, item.description || '');
        MessagePlugin.success(t('menu.renameSessionSuccess'));
    } catch {
        MessagePlugin.error(t('menu.renameSessionFailed'));
    }
};

const togglePin = (item: SessionForGrouping, pin: boolean) => {
    if (pinningIds.value.has(item.id)) return;
    pinningIds.value.add(item.id);

    setSessionPinned(item.id, pin).then(() => {
        if (!isWebBucket.value) return;
        const project = sessionFolders.value.find((folder) => folder.id === item.folder_id);
        foldedSections.value.delete(pin || project?.pinned_at ? 'pinned' : project ? 'projects' : 'recent');
        if (!pin && project) foldedSections.value.delete(`project-${project.id}`);
    }).catch(() => {
        MessagePlugin.error(pin ? t('menu.pinFailed') : t('menu.unpinFailed'));
    }).finally(() => {
        pinningIds.value.delete(item.id);
    });
};

const archivingIds = new Set<string>();
const toggleArchive = async (item: SessionForGrouping, archive: boolean) => {
    if (archivingIds.has(item.id)) return;
    archivingIds.add(item.id);
    try {
        await setSessionArchived(item.id, archive);
    } catch {
        MessagePlugin.error(t('sessionManagement.archiveFailed'));
    } finally {
        archivingIds.delete(item.id);
    }
};

const copyMarkdown = async (item: SessionForGrouping) => {
    try {
        await copySessionMarkdown(item.id, item.title || t('menu.newSession'), t);
        MessagePlugin.success(t('chatHeader.markdownCopied'));
    } catch {
        MessagePlugin.error(t('chatHeader.markdownCopyFailed'));
    }
};


const debounce = (fn: (...args: any[]) => void, delay: number) => {
    let timer: ReturnType<typeof setTimeout>
    return (...args: any[]) => {
        clearTimeout(timer)
        timer = setTimeout(() => fn(...args), delay)
    }
}
const mapSessionRow = (item: any) => ({
    title: item.title ? item.title : t('menu.newSession'),
    path: `chat/${item.id}`,
    id: item.id,
    isMore: false,
    isNoTitle: item.title ? false : true,
    created_at: item.created_at,
    updated_at: item.updated_at,
    is_pinned: !!item.is_pinned,
    pinned_at: item.pinned_at || null,
    im_platform: item.im_platform || '',
    description: item.description || '',
    user_id: item.user_id || '',
    tenant_id: item.tenant_id,
    kind: item.kind,
    owner_auth_source: item.owner_auth_source,
    parent_session_id: item.parent_session_id || '',
    archived_at: item.archived_at ?? null,
    folder_id: item.folder_id ?? null,
    match_excerpt: item.match_excerpt,
});

const syncMenuStoreFromBuckets = () => {
    usemenuStore.clearMenuArr();
    const flat = flattenBucketItems(sessionBuckets.value, bucketOrder.value);
    flat.forEach((item) => usemenuStore.updatemenuArr(item));
};

const menuChildToSessionRow = (item: Record<string, unknown>): SessionForGrouping & { path: string } => {
    const id = String(item.id);
    return {
        id,
        path: typeof item.path === 'string' ? item.path : `chat/${id}`,
        title: typeof item.title === 'string' ? item.title : undefined,
        is_pinned: !!item.is_pinned,
        pinned_at: typeof item.pinned_at === 'string' ? item.pinned_at : null,
        created_at: typeof item.created_at === 'string' ? item.created_at : undefined,
        updated_at: typeof item.updated_at === 'string' ? item.updated_at : undefined,
        im_platform: typeof item.im_platform === 'string' ? item.im_platform : '',
        description: typeof item.description === 'string' ? item.description : '',
        user_id: typeof item.user_id === 'string' ? item.user_id : '',
        tenant_id: typeof item.tenant_id === 'number' || typeof item.tenant_id === 'string' ? item.tenant_id : undefined,
        owner_auth_source: typeof item.owner_auth_source === 'string' ? item.owner_auth_source : undefined,
        archived_at: typeof item.archived_at === 'string' ? item.archived_at : null,
        folder_id: typeof item.folder_id === 'string' ? item.folder_id : null,
        parent_session_id: typeof item.parent_session_id === 'string' ? item.parent_session_id : '',
    };
};

const sessionExistsInBuckets = (sessionId: string) =>
    Object.values(sessionBuckets.value).some((bucket) => bucket.items.some((row) => row.id === sessionId));

/** 创建会话后 menuStore 已乐观写入，但列表实际渲染自 sessionBuckets，需补齐。 */
const ensureSessionInSidebar = (sessionId: string) => {
    if (!sessionId || sessionExistsInBuckets(sessionId)) return;

    const web = sessionBuckets.value.web;
    if (!web || webFilters.value.archived || webFilters.value.keyword.trim()) return;

    const chatMenu = (menuArr.value as unknown as MenuItem[]).find((item) => item.path === 'creatChat');
    const fromStore = (chatMenu?.children as Record<string, unknown>[] | undefined)
        ?.find((item) => item.id === sessionId);
    if (!fromStore || fromStore.archived_at || fromStore.kind) return;
    const row = menuChildToSessionRow(fromStore);
    if (resolveSessionOrigin(row).kind !== 'web') return;

    sessionBuckets.value = {
        ...sessionBuckets.value,
        web: prependSessionToWebBucket(web, {
            ...row, user_id: row.user_id || authStore.currentUserId,
            tenant_id: row.tenant_id ?? authStore.effectiveTenantId ?? undefined,
        }),
    };
};

const rebuildBucketDefinitions = () => buildBucketDefinitions(
    imPlatforms.value,
    embedChannelNames.value,
    {
        web: t('menu.myChats'),
        imPlatform: (platform) => t(`agentEditor.im.${platform}`),
        embedChannel: (name) => name,
        api: t('menu.apiChats'),
    },
    { includeAdminChannelBuckets: authStore.hasRole('admin') },
);

/** 首屏轻量探测各渠道是否有会话（page_size=1 只取 total），避免展示空文件夹 */
const probeChannelBucketCounts = async (keys: string[], token: number) => {
    const targets = keys.filter((key) => isChannelBucketKey(key));
    await Promise.all(
        targets.map(async (key) => {
            const bucket = sessionBuckets.value[key];
            if (!bucket) return;
            try {
                const res: any = await getSessionsList(1, 1, bucket.apiSource);
                if (token !== bucketRequestToken) return;
                const current = sessionBuckets.value[key];
                if (!current || current.loaded) return;
                sessionBuckets.value = {
                    ...sessionBuckets.value,
                    [key]: applyBucketCountProbe(current, res?.total ?? 0),
                };
            } catch {
                return;
            }
        }),
    );
};

const loadBucketPage = async (key: string) => {
    const token = bucketRequestToken;
    const webToken = webRequestToken;
    const isCurrent = () => token === bucketRequestToken && (key !== 'web' || webToken === webRequestToken);
    const bucket = sessionBuckets.value[key];
    if (!bucket || bucket.loading) return;

    const nextPage = bucket.page + 1;
    sessionBuckets.value = {
        ...sessionBuckets.value,
        [key]: { ...bucket, loading: true, failed: false },
    };

    try {
        const { archived, keyword } = webFilters.value;
        const res: any = await getSessionsList(nextPage, SIDEBAR_BUCKET_PAGE_SIZE, bucket.apiSource, undefined, {
            archived, folderId: '', keyword: keyword.trim(),
        });
        if (!isCurrent()) return;
        if (!res?.success) throw new Error('session list failed');
        const rows = (res?.data || []).map((item: any) => mapSessionRow(item));
        const current = sessionBuckets.value[key];
        sessionBuckets.value = {
            ...sessionBuckets.value,
            [key]: { ...mergeBucketPage(current, rows, res?.total ?? rows.length, nextPage), countKnown: true },
        };
        syncMenuStoreFromBuckets();
    } catch {
        if (!isCurrent()) return;
        const current = sessionBuckets.value[key];
        sessionBuckets.value = {
            ...sessionBuckets.value,
            [key]: { ...current, loading: false, failed: true },
        };
    }
};

const resetWebBucket = (delay = 0) => {
    const bucket = sessionBuckets.value.web;
    if (!bucket) return;
    const token = ++webRequestToken;
    clearTimeout(webSearchTimer);
    sessionBuckets.value = { ...sessionBuckets.value, web: createEmptyBucket(bucket) };
    syncMenuStoreFromBuckets();
    const reload = async () => {
        webSearchTimer = undefined;
        if (token !== webRequestToken || !isWebBucket.value) return;
        await loadBucketPage('web');
        if (token === webRequestToken) await ensureBucketFillsViewport('web');
    };
    if (delay > 0) webSearchTimer = setTimeout(() => void reload(), delay);
    else void reload();
};

watch(
    [() => webFilters.value.archived, () => webFilters.value.keyword.trim()],
    ([archived, keyword], [previousArchived, previousKeyword]) => {
        resetWebBucket(archived === previousArchived && keyword !== previousKeyword ? 240 : 0);
    },
    { flush: 'sync' },
);

const switchSessionBucket = async (key: string) => {
    if (key === activeSessionBucketKey.value) return;
    activeSessionBucketKey.value = key;
    const bucket = sessionBuckets.value[key];
    if (bucket && !bucket.loaded && !bucket.loading && (key !== 'web' || !webSearchTimer)) {
        await loadBucketPage(key);
    }
    await ensureBucketFillsViewport(key);
};

const syncActiveBucketFromChat = async (sessionId: string | undefined) => {
    if (!sessionId) return;
    const token = bucketRequestToken;
    const activeKey = activeSessionBucketKey.value;

    let bucketKey = findSessionBucketKey(sessionBuckets.value, sessionId);
    if (!bucketKey) {
        const chatMenu = (menuArr.value as unknown as MenuItem[]).find((item) => item.path === 'creatChat');
        const fromStore = (chatMenu?.children as Record<string, unknown>[] | undefined)
            ?.find((item) => item.id === sessionId);
        if (fromStore) {
            bucketKey = originGroupKey(resolveSessionOrigin(menuChildToSessionRow(fromStore)));
        }
    }
    // On a hard refresh only the web bucket is loaded, so a session opened from
    // any other folder (IM, embed, or the admin-only API folder) isn't in any
    // bucket or the menu store. Fetch its detail and classify its origin folder
    // so the sidebar stays in sync with the chat pane instead of snapping back
    // to "my chats". Only switch when that folder is actually present.
    if (!bucketKey) {
        try {
            const res: any = await getSession(sessionId);
            const candidate = originGroupKey(resolveSessionOrigin({
                id: sessionId,
                im_platform: res?.data?.im_platform || '',
                description: res?.data?.description || '',
                user_id: res?.data?.user_id || '',
            }));
            if (res?.success && sessionBuckets.value[candidate]) {
                bucketKey = candidate;
            }
        } catch {
            // Fall through: leave the default bucket active on lookup failure.
        }
    }
    if (token !== bucketRequestToken || route.params.chatid !== sessionId || activeSessionBucketKey.value !== activeKey) return;
    if (bucketKey && sessionBuckets.value[bucketKey]) await switchSessionBucket(bucketKey);
};

const initSessionBuckets = async (token: number) => {
    const defs = rebuildBucketDefinitions();
    bucketOrder.value = defs.map((def) => def.key);
    const buckets: Record<string, SidebarSessionBucket> = {};
    for (const def of defs) {
        buckets[def.key] = createEmptyBucket(def);
    }
    sessionBuckets.value = buckets;

    // 首屏：拉 web 会话 + 轻量探测各渠道 count（不拉完整列表）；有会话的渠道才展示文件夹
    const channelKeys = defs.map((def) => def.key).filter((key) => isChannelBucketKey(key));
    await Promise.all([
        loadBucketPage('web'),
        probeChannelBucketCounts(channelKeys, token),
    ]);

    if (token === bucketRequestToken) {
        sessionListBooting.value = false;
        await ensureBucketFillsViewport('web');
    }
};

// 滚动到底时为当前筛选来源加载下一页
const checkScrollBottom = async () => {
    const container = scrollContainer.value;
    const key = activeSessionBucketKey.value;
    const bucket = sessionBuckets.value[key];
    if (uiStore.sidebarCollapsed || !container || !bucket || !bucketHasMore(bucket) || bucket.loading || bucket.failed) return;

    const { scrollTop, scrollHeight, clientHeight } = container;
    const hasOverflow = scrollHeight > clientHeight + 1;
    if (!hasOverflow) {
        await ensureBucketFillsViewport(key);
        return;
    }

    const isNearBottom = scrollHeight - (scrollTop + clientHeight) < 100;
    if (!isNearBottom) return;

    await loadBucketPage(key);
};

const handleScroll = debounce(checkScrollBottom, 200);

async function loadCurrentKbInfo(kbId: string) {
    if (!kbId || !isInKnowledgeBase.value) {
        currentKbName.value = ''
        currentKbInfo.value = null
        return
    }
    const data = await chatResources.fetchKnowledgeBaseById(kbId)
    if (data) {
        currentKbName.value = data.name || ''
        currentKbInfo.value = data
    } else {
        currentKbInfo.value = null
    }
}

const loadSessionOriginMeta = async (token: number) => {
    const [im, embed] = await Promise.allSettled([listAllIMChannels(), listAllEmbedChannels()]);
    if (token !== bucketRequestToken) return;
    imPlatforms.value = configuredPlatforms(im.status === 'fulfilled' ? im.value?.data || [] : []);
    const names: Record<string, string> = {};
    for (const channel of embed.status === 'fulfilled' ? embed.value?.data || [] : []) {
        if (channel?.id && channel?.name) names[channel.id] = channel.name;
    }
    embedChannelNames.value = names;
};

const handleSessionMutation = (event: Event) => {
    const detail = (event as CustomEvent<SessionMutationDetail>).detail;
    const patch = detail?.patch;
    if (!detail?.sessionId || !patch) return;
    if ('archived_at' in patch || 'folder_id' in patch || (patch.title && webFilters.value.keyword.trim())) {
        resetWebBucket();
        return;
    }
    updateSessionInBuckets(detail.sessionId, { ...patch, ...(patch.title ? { isNoTitle: false } : {}) });
};

const reloadSessionScope = async () => {
    const token = ++bucketRequestToken;
    ++webRequestToken;
    clearTimeout(webSearchTimer);
    webSearchTimer = undefined;
    sessionBuckets.value = {};
    usemenuStore.clearMenuArr();
    activeSessionBucketKey.value = DEFAULT_SESSION_BUCKET_KEY;
    webFilters.value = { archived: false, keyword: '' };
    foldedSections.value = new Set();
    shareSession.value = null;
    sessionFolders.value = [];
    folderDialog.value = null;
    folderBusy.value = false;
    foldersFailed.value = false;
    sessionListBooting.value = Boolean(authStore.effectiveTenantId && authStore.currentUserId);
    if (!sessionListBooting.value) return;
    void loadSessionFolders(token);
    await loadSessionOriginMeta(token);
    if (token !== bucketRequestToken) return;
    await initSessionBuckets(token);
    if (token !== bucketRequestToken) return;
    await syncActiveBucketFromChat(route.params.chatid as string | undefined);
};

watch(sessionScopeKey, () => void reloadSessionScope());
watch(() => uiStore.sidebarCollapsed, (collapsed) => {
    if (!collapsed) void ensureBucketFillsViewport(activeSessionBucketKey.value);
});

onMounted(() => {
    sessionActivity.restore();
    void sessionActivity.refresh();
    sessionActivityTimer = setInterval(() => { void sessionActivity.refresh(); }, 5000);
    const routeName = typeof route.name === 'string' ? route.name : (route.name ? String(route.name) : '')
    currentpath.value = routeName;
    if (route.params.chatid) {
        currentSecondpath.value = `chat/${route.params.chatid}`;
    }

    window.addEventListener(SESSION_MUTATION_EVENT, handleSessionMutation);

    editorResources.ensureSystemInfo().then(() => {
        if (editorResources.systemInfo?.edition === 'lite') {
            authStore.setLiteMode(true)
        }
    }).catch(() => { })

    void loadCurrentKbInfo((route.params as any)?.kbId as string);
    void reloadSessionScope();
    // 若组织列表未加载则拉取一次，用于侧栏「待审批」角标
    if (deploymentCapabilities.isSupported('organizations') && orgStore.organizations.length === 0) {
        orgStore.fetchOrganizations();
    }
});

onUnmounted(() => {
    ++bucketRequestToken;
    clearTimeout(webSearchTimer);
    clearInterval(sessionActivityTimer);
    clearTimeout(forkRevealTimer);
    sessionActivity.clear();
    window.removeEventListener(SESSION_MUTATION_EVENT, handleSessionMutation);
});

watch([() => route.name, () => route.params], (newvalue, oldvalue) => {
    const nameStr = typeof newvalue[0] === 'string' ? (newvalue[0] as string) : (newvalue[0] ? String(newvalue[0]) : '')
    currentpath.value = nameStr;
    if (newvalue[1].chatid) {
        currentSecondpath.value = `chat/${newvalue[1].chatid}`;
    } else {
        currentSecondpath.value = "";
    }

    // 创建新会话时 creatChat 会先 updataMenuChildren，再跳转 chat/:id。
    // 侧栏实际渲染 sessionBuckets，需按 buckets 判断是否缺失，不能把 menuStore 当真相来源。
    const newChatId = (newvalue[1] as any)?.chatid as string | undefined;
    if (nameStr === 'chat' && newChatId) {
        ensureSessionInSidebar(newChatId);
        void syncActiveBucketFromChat(newChatId);
    }

    // 路由变化时更新图标状态和知识库信息（不涉及对话列表）
    getIcon(nameStr);

    // 如果切换了知识库，更新知识库名称但不重新加载对话列表
    if (newvalue[1].kbId !== oldvalue?.[1]?.kbId) {
        loadCurrentKbInfo((newvalue[1] as any)?.kbId as string);
    }
});
let knowledgeIcon = ref('zhishiku-green.svg');
let prefixIcon = ref('prefixIcon.svg');
let logoutIcon = ref('logout.svg');
let settingIcon = ref('setting.svg');
let agentIcon = ref('agent.svg');
let artifactIcon = ref('artifact.svg');
let toolboxIcon = ref('toolbox.svg');
let automationIcon = ref('automation.svg');
let organizationIcon = ref('organization.svg');
let pathPrefix = ref(route.name)
const getIcon = (path: string) => {
    // 根据当前路由状态更新所有图标
    const kbActiveState = getIconActiveState('knowledge-bases');
    const creatChatActiveState = getIconActiveState('creatChat');
    const settingsActiveState = getIconActiveState('settings');
    const agentsActiveState = route.name === 'agentList';
    const artifactsActiveState = route.name === 'artifactLibrary';
    const organizationsActiveState = route.name === 'organizationList';

    // 知识库图标：只在知识库页面显示绿色
    knowledgeIcon.value = kbActiveState.isKbActive ? 'zhishiku-green.svg' : 'zhishiku.svg';

    // 智能体图标：只在智能体页面显示绿色
    agentIcon.value = agentsActiveState ? 'agent-green.svg' : 'agent.svg';

    // 产物图标：只在产物页面显示绿色
    artifactIcon.value = artifactsActiveState ? 'artifact-green.svg' : 'artifact.svg';

    toolboxIcon.value = route.name === 'toolbox' ? 'toolbox-green.svg' : 'toolbox.svg';
    automationIcon.value = route.name === 'automationList' ? 'automation-green.svg' : 'automation.svg';

    // 组织图标：只在组织页面显示绿色
    organizationIcon.value = organizationsActiveState ? 'organization-green.svg' : 'organization.svg';

    // 对话图标：只在对话创建页面显示绿色，其他情况显示默认
    prefixIcon.value = creatChatActiveState.isCreatChatActive ? 'prefixIcon-green.svg' : 'prefixIcon.svg';

    // 设置图标：只在设置页面显示绿色
    settingIcon.value = settingsActiveState.isSettingsActive ? 'setting-green.svg' : 'setting.svg';

    // 退出图标：始终显示默认
    logoutIcon.value = 'logout.svg';
}
getIcon(typeof route.name === 'string' ? route.name as string : (route.name ? String(route.name) : ''))
const handleMenuClick = async (path: string) => {
    if (path === 'knowledge-bases') {
        // 知识库菜单项：如果在知识库内部，跳转到当前知识库文件页；否则跳转到知识库列表
        const kbId = await getCurrentKbId()
        if (kbId) {
            router.push(`/platform/knowledge-bases/${kbId}`)
        } else {
            router.push('/platform/knowledge-bases')
        }
    } else if (path === 'agents') {
        router.push('/platform/agents')
    } else if (path === 'evaluation') {
        router.push('/platform/evaluation')
    } else if (path === 'organizations') {
        // 组织菜单项：跳转到组织列表
        router.push('/platform/organizations')
    } else if (path === 'settings') {
        // 设置菜单项：打开设置弹窗并跳转路由
        uiStore.openSettings()
        router.push('/platform/settings')
    } else {
        gotopage(path)
    }
}

// 处理退出登录确认
const handleLogout = () => {
    gotopage('logout')
}

const getCurrentKbId = async (): Promise<string | null> => {
    const kbId = (route.params as any)?.kbId as string
    if (isInKnowledgeBase.value && kbId) {
        return kbId
    }
    return null
}

const gotopage = async (path: string) => {
    pathPrefix.value = path;
    // 处理退出登录
    if (path === 'logout') {
        try {
            // 调用后端API注销
            await logoutApi();
        } catch (error) {
            // 即使API调用失败，也继续执行本地清理
            console.error('注销API调用失败:', error);
        }
        // 清理所有状态和本地存储
        authStore.logout();
        MessagePlugin.success(t('menu.logoutSuccess'));
        router.push('/sso');
        return;
    } else {
        if (path === 'creatChat') {
            // 如果在知识库详情页，跳转到全局对话创建页
            if (isInKnowledgeBase.value) {
                router.push('/platform/creatChat')
            } else {
                // 如果不在知识库内，进入对话创建页
                router.push(`/platform/creatChat`)
            }
        } else {
            router.push(`/platform/${path}`);
        }
    }
    getIcon(path)
}

const getImgSrc = (url: string) => {
    return new URL(`/src/assets/img/${url}`, import.meta.url).href;
}

const mouseenteMenu = (path: string) => {
}
const mouseleaveMenu = (path: string) => {
}

let sidebarResizeStartWidth = 0
const startSidebarResize = () => {
    sidebarResizeStartWidth = uiStore.sidebarDisplayWidth
    uiStore.sidebarResizing = true
}
const resizeSidebar = (delta: number, keyboard: boolean) => {
    if (keyboard && uiStore.sidebarCollapsed && delta > 0) {
        uiStore.expandSidebar()
    } else if (keyboard && uiStore.sidebarWidth === SIDEBAR_MIN_WIDTH && delta < 0) {
        uiStore.collapseSidebar()
    } else {
        uiStore.resizeSidebar(sidebarResizeStartWidth + delta)
    }
}


</script>
<style lang="less" scoped>
.aside_box {
    // 侧栏水平栅格：图标列与文案列统一对齐（菜单 / 会话分组 / 会话行）
    --sidebar-inset-x: 10px;
    --sidebar-icon-size: 18px;
    --sidebar-channel-icon: 14px;
    --sidebar-icon-gap: 8px;
    --sidebar-text-inset: calc(var(--sidebar-inset-x) + var(--sidebar-icon-size) + var(--sidebar-icon-gap)); // 36px

    min-width: 0;
    width: var(--sidebar-width, 260px);
    flex-shrink: 0;
    padding: 8px 4px 6px;
    background: var(--td-bg-color-sidebar);
    box-sizing: border-box;
    /* Avoid 100vh because <html> carries a `zoom` multiplier for font-size
       control; 100vh is evaluated against the unscaled viewport and then
       scaled, so at "large" the sidebar would extend past the window. The
       ancestor chain (html/body/#app/.main) is already height: 100%. */
    height: 100%;
    overflow: visible;
    display: flex;
    flex-direction: column;
    border-right: 1px solid var(--td-component-stroke);
    box-shadow: 1px 0 0 rgba(0, 0, 0, 0.02);
    transition: width 0.25s ease, min-width 0.25s ease;
    position: relative;

    > :deep(.panel-resize-handle--right::before) {
        left: auto;
        right: -24px;
        width: 28px;
        transform: translateY(-50%);
    }

    // macOS Wails 桌面：红绿灯位于 HiddenInset 标题栏区域，需让出顶部空间
    html.wails-desktop & {
        padding-top: 30px;
    }

    &--resizing {
        transition: none;
    }

    &.aside_box--collapsed {
        min-width: 48px;
        width: 48px;
        padding: 8px 0;
        overflow: visible;

        .menu_box {
            align-items: center;
        }

        .menu_item {
            justify-content: center;
            width: 32px;
            height: 32px;
            padding: 0;
            margin: 0 auto 6px;
            border-radius: var(--app-radius-sm);

            .menu_item-box {
                justify-content: center;
                width: auto;
            }

            .menu_icon {
                margin-right: 0;
                justify-content: center;
            }
        }

        .menu_item_active {
            border-radius: var(--app-radius-sm);
        }

        .menu_bottom {
            align-items: center;
        }
        .menu_top {
            margin-right: 0;
            padding-right: 0;
        }
    }

    .sidebar-header {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: 6px;
        height: 39px;
        margin: 0 0 4px;
        flex-shrink: 0;
        padding: 0 2px 0 var(--sidebar-inset-x);
    }

    .sidebar-brand {
        display: flex;
        align-items: center;
        gap: 8px;
        min-width: 0;
        color: var(--td-text-color-primary);
        text-decoration: none;
        border-radius: var(--app-radius-xs);

        &:focus-visible {
            outline: 2px solid var(--td-brand-color);
            outline-offset: 3px;
        }
    }

    .sidebar-brand-mark {
        display: block;
        width: 28px;
        height: 28px;
        flex-shrink: 0;
    }

    .sidebar-brand-name {
        display: flex;
        align-items: baseline;
        gap: 2px;
        font-family: var(--app-font-family);
        white-space: nowrap;
        line-height: 1;

        strong {
            font-size: var(--app-text-2xl);
            font-weight: 700;
            letter-spacing: -0.025em;
        }

        > span {
            font-size: var(--app-text-sm);
            font-weight: 400;
        }
    }

    .sidebar-brand--compact .sidebar-brand-name {
        flex-direction: column;
        align-items: flex-start;
        gap: 4px;

        > span {
            font-size: var(--app-text-2xs);
            letter-spacing: 0.14em;
            color: var(--td-text-color-secondary);
        }
    }

    .sidebar-toggle {
        display: flex;
        align-items: center;
        justify-content: center;
        width: 28px;
        height: 28px;
        flex-shrink: 0;
        cursor: pointer;
        color: var(--td-text-color-secondary);
        border-radius: var(--app-radius-xs);
        transition: background-color var(--app-motion-base) ease;
        box-sizing: border-box;

        &:hover {
            background: var(--td-bg-color-container-hover);
            color: var(--td-text-color-primary);
        }
    }

    .menu_top {
        flex: 1;
        display: flex;
        flex-direction: column;
        overflow-y: auto;
        overflow-x: hidden;
        min-height: 0;
        // 抵消 .aside_box 的右内边距，让滚动条贴近面板右缘；
        // 等量 padding 补回，保证列表文字位置不变。
        margin-right: -4px;
        padding-right: 4px;

        // Claude 风格细滚动条：默认透明，悬浮时显示一条圆角细灰条
        scrollbar-width: thin;
        scrollbar-color: transparent transparent;
        transition: scrollbar-color var(--app-motion-base) ease;

        &::-webkit-scrollbar {
            width: 6px;
        }

        &::-webkit-scrollbar-track {
            background: transparent;
        }

        &::-webkit-scrollbar-thumb {
            background-color: transparent;
            border-radius: var(--app-radius-sm);
            transition: background-color var(--app-motion-base) ease;
        }

        &:hover {
            scrollbar-color: var(--td-scrollbar-color) transparent;

            &::-webkit-scrollbar-thumb {
                background-color: var(--td-scrollbar-color);
            }
        }

        &::-webkit-scrollbar-thumb:hover {
            background-color: var(--td-scrollbar-hover-color);
        }
    }

    .menu_bottom {
        flex-shrink: 0;
        display: flex;
        flex-direction: column;
    }

    .menu_box {
        display: flex;
        flex-direction: column;

        // 「新对话」吸顶：作为滚动容器(.menu_top)的直接子级，滚动时钉在顶部，
        // 知识库/智能体/共享空间及历史列表一起从其下方滚走。背景遮挡滚动内容。
        &--sticky {
            position: sticky;
            top: 0;
            z-index: 2;
            background: var(--td-bg-color-sidebar);
        }
    }


    .active-upload {
        color: var(--td-brand-color);
    }

    .menu_item_active {
        border-radius: var(--app-radius-xs);
        background: var(--td-bg-color-secondarycontainer) !important;

        .menu_icon,
        .menu_title {
            color: var(--td-brand-color) !important;
        }
    }

    .menu_item_c_active {

        .menu_icon,
        .menu_title {
            color: var(--td-text-color-primary);
        }
    }

    .menu_item {
        cursor: pointer;
        display: flex;
        align-items: center;
        justify-content: space-between;
        height: 34px;
        padding: 6px 8px 6px var(--sidebar-inset-x);
        box-sizing: border-box;
        margin-bottom: 1px;
        border-radius: var(--app-radius-xs);
        transition: background-color var(--app-motion-base) ease;

        .menu_item-box {
            display: flex;
            align-items: center;
        }

        &:hover {
            border-radius: var(--app-radius-xs);
            background: var(--td-bg-color-container-hover);

            .menu_icon,
            .menu_title {
                color: var(--td-text-color-primary);
            }
        }
    }

    .menu_icon {
        display: flex;
        align-items: center;
        justify-content: center;
        flex: 0 0 var(--sidebar-icon-size);
        width: var(--sidebar-icon-size);
        height: var(--sidebar-icon-size);
        margin-right: var(--sidebar-icon-gap);
        color: var(--td-text-color-secondary);

        .icon {
            width: 18px;
            height: 18px;
            overflow: hidden;
        }

        // 图形几乎占满画布的图标缩小显示，否则会比其他图标大一圈
        &.menu_icon--zhishiku .icon,
        &.menu_icon--organization .icon,
        .icon.icon--toggle {
            width: 16px;
            height: 16px;
        }
    }

    .menu_title {
        color: var(--td-text-color-primary);
        text-overflow: ellipsis;
        font-family: var(--app-font-family);
        font-size: var(--app-text-base);
        font-style: normal;
        font-weight: 500;
        line-height: 20px;
        overflow: hidden;
        white-space: nowrap;
        max-width: 120px;
        flex: 1;
    }

    .submenu {
        position: relative;
        font-family: var(--app-font-family);
        font-size: var(--app-text-base);
        font-style: normal;
        min-width: 0;
        padding-top: 3px;
    }

    :deep(.submenu_pin_icon) {
        color: inherit;
        font-size: var(--app-text-sm);
        margin-right: 4px;
        vertical-align: middle;
        flex-shrink: 0;
    }

    .submenu_source_icon {
        width: 14px;
        height: 14px;
        margin-right: 0px;
        vertical-align: middle;
        object-fit: contain;
        flex-shrink: 0;
        // 默认淡化处理，避免未选中状态下彩色图标与灰色标题不协调；
        // 悬浮或选中时恢复彩色，交互时才引人注意。
        filter: grayscale(1);
        opacity: 0.55;
        transition: filter var(--app-motion-fast) ease, opacity var(--app-motion-fast) ease;
    }

    :deep(.submenu_item:hover .submenu_source_icon),
    :deep(.submenu_item_active .submenu_source_icon) {
        filter: none;
        opacity: 1;
    }

    // 列表行统一栅格：左缘 inset-x + 图标槽 18px + 间距 8px → 文案列与主菜单文字对齐
    .session-list-row {
        display: flex;
        align-items: center;
        gap: var(--sidebar-icon-gap);
        padding: 0 8px 0 var(--sidebar-inset-x);
        min-width: 0;
        box-sizing: border-box;
    }

    .session-list-row__icon {
        flex: 0 0 var(--sidebar-icon-size);
        width: var(--sidebar-icon-size);
        height: var(--sidebar-icon-size);
        display: inline-flex;
        align-items: center;
        justify-content: center;
        flex-shrink: 0;
    }

    .session-list-row__body {
        flex: 1 1 auto;
        min-width: 0;
        overflow: hidden;
    }

    // 聊天区分组标题 / 会话行：与「聊天」节标题同列左对齐，不再预留图标槽
    .session-list-row--flat {
        padding-left: var(--sidebar-inset-x);
        gap: 0;
    }

    .session-list-loading {
        display: flex;
        align-items: center;
        min-height: 26px;
        color: var(--td-text-color-placeholder);
    }

    .timeline_header {
        font-family: var(--app-font-family);
        font-size: var(--app-text-xs);
        font-weight: 600;
        color: var(--td-text-color-disabled);
        padding-top: 4px;
        padding-bottom: 1px;
        margin-top: 0;
        line-height: 16px;
        user-select: none;
    }

    .timeline_header-label {
        white-space: nowrap;
    }

    .session-list-scope-header {
        display: flex;
        justify-content: flex-end;
        margin: 0 8px 4px var(--sidebar-inset-x);

        :deep(.session-source-filter--inline) {
            min-width: 0;
            max-width: 100%;
        }
    }

    .session-history-controls {
        margin: 4px 8px 10px var(--sidebar-inset-x);
        display: flex;
        gap: 6px;
        :deep(.t-input__wrap) { min-width: 0; flex: 1; }
    }

    .session-section + .session-section { margin-top: 9px; }

    .session-section-header { display: flex; align-items: center; }
    .session-section-chevron { font-size: var(--app-text-md); }

    .session-section-toggle,
    .session-archive-link {
        display: flex;
        align-items: center;
        gap: 6px;
        min-width: 0;
        min-height: 28px;
        padding: 0 8px 0 var(--sidebar-inset-x);
        border: 0;
        border-radius: var(--app-radius-sm);
        background: transparent;
        color: var(--td-text-color-secondary);
        font: inherit;
        text-align: start;
        cursor: pointer;

        &:hover,
        &[aria-pressed="true"] { background: var(--td-bg-color-container-hover); }
        &:focus-visible { outline: 1px solid var(--td-brand-color); outline-offset: -1px; }
    }

    .session-section-toggle {
        flex: 1;
        font-size: var(--app-text-xs);
        font-weight: 600;
    }

    @media (hover: hover) and (pointer: fine) {
        .session-section-header:not(:hover):not(:has(:focus-visible)) .session-section-chevron {
            display: none;
        }
    }

    .session-archive-link {
        width: 100%;
        min-height: 34px;
        margin-top: 8px;
    }

    .session-section-empty, .session-project-error {
        margin: 0;
        padding: 3px 8px 3px var(--sidebar-inset-x);
        color: var(--td-text-color-secondary);
        font-size: var(--app-text-xs);
    }

    .session-load-more { margin-left: var(--sidebar-inset-x); }

    .submenu_item_p {
        padding: 0;
        box-sizing: border-box;
        min-width: 0;
        overflow: hidden;

        &.session-chat-row {
            margin-bottom: 1px;
        }

        &.session-chat-row--nested {
            margin-left: calc(var(--sidebar-inset-x) + 6px);
            border-left: 1px solid var(--td-component-stroke);
        }

        &.session-chat-row .session-list-row {
            height: 34px;
            padding-right: 4px;
            border-radius: var(--app-radius-sm);
            transition: background var(--app-motion-fast) ease, color var(--app-motion-fast) ease;
        }

        &.session-chat-row--revealed {
            animation: session-fork-enter 280ms ease-out both;
        }

        &.session-chat-row:hover .session-list-row {
            background: var(--td-bg-color-container-hover);

            :deep(.menu-more) {
                color: var(--td-text-color-primary);
            }

        }

        &.session-chat-row--active .session-list-row {
            background: var(--td-bg-color-container-hover);

            :deep(.submenu_item) {
                color: var(--td-brand-color);
            }

            :deep(.menu-more) {
                color: var(--td-text-color-primary);
            }
        }

        &.session-chat-row--with-details .session-list-row {
            height: auto;
            min-height: 34px;
            padding-top: 4px;
            padding-bottom: 4px;
        }
    }

    // SessionSidebarRow 为子组件，需 :deep 才能让标题省略号生效
    :deep(.submenu_item) {
        cursor: pointer;
        display: flex;
        align-items: center;
        color: var(--td-text-color-primary);
        font-weight: 400;
        font-size: var(--app-text-base);
        line-height: 20px;
        height: 100%;
        width: 100%;
        padding: 0;
        position: relative;
        min-width: 0;
        background: transparent;

        .menu-more-wrap {
            transition: opacity var(--app-motion-base) ease;
            flex-shrink: 0;
        }

        .menu-more {
            display: inline-block;
            font-weight: bold;
            color: var(--td-brand-color);
        }

    }

}

.menu_item-box {
    display: flex;
    align-items: center;
    width: 100%;
    position: relative;
}

/* Empty state when there are no sessions. */
.submenu_empty {
    padding: 24px 14px;
    text-align: center;
    font-size: var(--app-text-sm);
    color: var(--td-text-color-placeholder);
    user-select: none;
}

// 顶部 sidebar-header 右侧的图标按钮组（搜索 + 折叠），与折叠按钮风格一致
.sidebar-header-actions {
    display: flex;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
}

.aside_box--collapsed .assistant-sidebar-entry {
    display: flex;
    width: 32px;
    height: 32px;
    margin: 0 auto 6px;
}

.header-icon-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    flex-shrink: 0;
    cursor: pointer;
    border-radius: var(--app-radius-sm);
    color: var(--td-text-color-secondary);
    transition: background-color var(--app-motion-base) ease, color var(--app-motion-base) ease;
    box-sizing: border-box;

    &:hover {
        background: var(--td-bg-color-container-hover);
        color: var(--td-text-color-primary);
    }

    &.is-active {
        background: var(--td-bg-color-container-hover);
        color: var(--td-brand-color);
    }

    &--round {
        border: 0;
        background: transparent;
        padding: 0;
        border-radius: 50%;
    }

    .header-icon-img {
        width: 18px;
        height: 18px;
        display: block;
    }
}

.menu_item--theme .menu_icon {
    color: var(--td-text-color-secondary);
}

.menu_item--theme:hover .menu_icon {
    color: var(--td-text-color-primary);
}

// 深色 tooltip 内容：标签 + 浅灰快捷键内联
.cmdk-tip {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    white-space: nowrap;

    .cmdk-tip-label {
        font-size: var(--app-text-md);
    }

    .cmdk-tip-keys {
        font-size: var(--app-text-md);
        opacity: 0.6;
        letter-spacing: 0.5px;
    }
}

.menu-toolbox-stack {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    margin-left: auto;
}

.menu-toolbox-stack__item {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    height: 20px;
    box-sizing: border-box;
    border: 1px solid var(--td-component-stroke);
    border-radius: 50%;
    background: var(--td-bg-color-container);
    color: var(--td-text-color-secondary);
    rotate: var(--stack-rotate, 0deg);
    --stack-spring: cubic-bezier(0.34, 1.56, 0.64, 1);
    animation: menu-toolbox-stack-in 420ms var(--stack-spring) both;
    animation-delay: var(--stack-delay, 0ms);
    transition:
        margin var(--app-motion-slow) var(--stack-spring),
        rotate var(--app-motion-slow) var(--stack-spring),
        translate var(--app-motion-slow) var(--stack-spring),
        color var(--app-motion-base) ease,
        box-shadow var(--app-motion-base) ease;
    transition-delay: var(--stack-delay, 0ms);

    & + & {
        margin-left: -6px;
    }

    &:nth-child(1) { z-index: 3; --stack-rotate: -10deg; }
    &:nth-child(2) { z-index: 2; --stack-delay: 50ms; }
    &:nth-child(3) { z-index: 1; --stack-rotate: 10deg; --stack-delay: 100ms; }
}

.menu-toolbox-stack__status {
    position: absolute;
    right: -1px;
    bottom: -1px;
    width: 6px;
    height: 6px;
    border-radius: var(--app-radius-pill);
    box-shadow: 0 0 0 1.5px var(--td-bg-color-container);

    &.is-connected {
        background: var(--td-success-color);
    }

    &.is-offline {
        background: var(--td-warning-color);
    }
}

@keyframes menu-toolbox-stack-in {
    from {
        opacity: 0;
        scale: 0.4;
    }
}

.menu_item:hover .menu-toolbox-stack__item {
    color: var(--td-text-color-primary);
    rotate: 0deg;
    translate: 0 -1px;
    box-shadow: 0 2px 6px rgba(0, 0, 0, 0.08);
}

.menu_item:hover .menu-toolbox-stack__item + .menu-toolbox-stack__item {
    margin-left: 3px;
}

@media (prefers-reduced-motion: reduce) {
    .menu-toolbox-stack__item {
        animation: none;
        transition: color var(--app-motion-base) ease;
    }
}

.menu-pending-badge {
    min-width: 18px;
    height: 18px;
    padding: 0 5px;
    margin-left: 6px;
    border-radius: 9px;
    background: rgba(250, 173, 20, 0.2);
    color: var(--td-warning-color);
    font-size: var(--app-text-sm);
    font-weight: 600;
    line-height: 18px;
    text-align: center;
    flex-shrink: 0;
}

.menu_box {
    position: relative;
}

@keyframes session-fork-enter {
    from { opacity: 0; transform: translateX(-10px); }
    to { opacity: 1; transform: translateX(0); }
}

@media (prefers-reduced-motion: reduce) {
    .aside_box .submenu_item_p.session-chat-row--revealed {
        animation: none;
    }
}
</style>
<style lang="less">
// Dark mode: 滚动条在深色背景下需要更亮的颜色才看得见
html[theme-mode="dark"] .aside_box .menu_top:hover {
    scrollbar-color: rgba(255, 255, 255, 0.22) transparent;
}

html[theme-mode="dark"] .aside_box .menu_top:hover::-webkit-scrollbar-thumb {
    background-color: rgba(255, 255, 255, 0.22);
}

html[theme-mode="dark"] .aside_box .menu_top::-webkit-scrollbar-thumb:hover {
    background-color: rgba(255, 255, 255, 0.38);
}

// Dark mode: invert the top search icon button image to match text color
html[theme-mode="dark"] .aside_box .header-icon-img {
    filter: invert(1);
    opacity: 0.55;
}

html[theme-mode="dark"] .aside_box .header-icon-btn:hover .header-icon-img {
    opacity: 0.9;
}

// Dark mode: make SVG icons match text color (loaded via <img>, currentColor won't work)
html[theme-mode="dark"] .aside_box .menu_icon img.icon {
    filter: invert(1);
    opacity: 0.55;
}

// Hover state: brighter icon like text
html[theme-mode="dark"] .aside_box .menu_item:hover .menu_icon img.icon {
    opacity: 0.9;
}

// menu_item_c_active: text is primary, so icon should match
html[theme-mode="dark"] .aside_box .menu_item_c_active .menu_icon img.icon {
    opacity: 0.9;
}

// Active (green) icons should not be inverted
html[theme-mode="dark"] .aside_box .menu_item_active .menu_icon img.icon {
    filter: none;
    opacity: 1;
}

// 下拉菜单样式已统一至 @/assets/dropdown-menu.less

// 退出登录确认框样式
:deep(.t-popconfirm) {
    .t-popconfirm__content {
        background: var(--td-bg-color-container);
        border: 1px solid var(--td-component-stroke);
        border-radius: var(--app-radius-sm);
        box-shadow: var(--td-shadow-3);
        padding: 12px 16px;
        font-size: var(--app-text-base);
        color: var(--td-text-color-primary);
        max-width: 200px;
    }

    .t-popconfirm__arrow {
        border-bottom-color: var(--td-component-stroke);
    }

    .t-popconfirm__arrow::after {
        border-bottom-color: var(--td-bg-color-container);
    }

    .t-popconfirm__buttons {
        margin-top: 8px;
        display: flex;
        justify-content: flex-end;
        gap: 8px;
    }

    .t-button--variant-outline {
        border-color: var(--td-component-border);
        color: var(--td-text-color-secondary);
    }

    .t-button--theme-danger {
        background-color: var(--td-error-color);
        border-color: var(--td-error-color);
    }

    .t-button--theme-danger:hover {
        background-color: var(--td-error-color);
        border-color: var(--td-error-color);
    }
}
</style>
