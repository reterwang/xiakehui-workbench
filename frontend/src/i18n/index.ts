import { createI18n } from 'vue-i18n'
import { personalSkillCreateMessages } from './personalSkillCreate.ts'
import zhCN from './locales/zh-CN.ts'
import ruRU from './locales/ru-RU.ts'
import enUS from './locales/en-US.ts'
import koKR from './locales/ko-KR.ts'
import jaJP from './locales/ja-JP.ts'
import zhTW from './locales/zh-TW.ts'
import { BUILT_IN_DEFAULT, resolveDefaultLocale } from './resolveDefaultLocale.ts'
import { pluralRules } from './pluralizationRules.ts'
import { toolShareMessages } from './toolShare.ts'
import { mcpToolViewerMessages } from './mcpToolViewer.ts'
import { zloopConnectionMessages } from './zloopConnection.ts'
import { modelAccountVisibilityMessages } from './modelAccountVisibility.ts'
import { sessionManagementMessages } from './sessionManagement.ts'
import { feishuWikiUserMessages } from './feishuWikiUser.ts'
import { feishuConnectionMessages } from './feishuConnection.ts'
import { chatDraftMessages } from './chatDraft.ts'

const messages = {
  'zh-CN': { ...zhCN, toolShare: toolShareMessages.zh, mcpToolViewer: mcpToolViewerMessages['zh-CN'], zloopConnection: zloopConnectionMessages.zh, chatDraft: chatDraftMessages.zh, modelAccountVisibility: modelAccountVisibilityMessages.zh, sessionManagement: sessionManagementMessages.zh },
  'zh-TW': { ...zhTW, toolShare: toolShareMessages.zh, mcpToolViewer: mcpToolViewerMessages['zh-TW'], zloopConnection: zloopConnectionMessages.zh, chatDraft: chatDraftMessages.zh, modelAccountVisibility: modelAccountVisibilityMessages.zh, sessionManagement: sessionManagementMessages.zh },
  'en-US': { ...enUS, toolShare: toolShareMessages.en, mcpToolViewer: mcpToolViewerMessages['en-US'], zloopConnection: zloopConnectionMessages.en, chatDraft: chatDraftMessages.en, modelAccountVisibility: modelAccountVisibilityMessages.en, sessionManagement: sessionManagementMessages.en },
  'ru-RU': { ...ruRU, toolShare: toolShareMessages.en, mcpToolViewer: mcpToolViewerMessages['ru-RU'], zloopConnection: zloopConnectionMessages.en, chatDraft: chatDraftMessages.en, modelAccountVisibility: modelAccountVisibilityMessages.en, sessionManagement: sessionManagementMessages.en },
  'ko-KR': { ...koKR, toolShare: toolShareMessages.en, mcpToolViewer: mcpToolViewerMessages['ko-KR'], zloopConnection: zloopConnectionMessages.en, chatDraft: chatDraftMessages.en, modelAccountVisibility: modelAccountVisibilityMessages.en, sessionManagement: sessionManagementMessages.en },
  'ja-JP': { ...jaJP, toolShare: toolShareMessages.en, mcpToolViewer: mcpToolViewerMessages['ja-JP'], zloopConnection: zloopConnectionMessages.en, chatDraft: chatDraftMessages.en, modelAccountVisibility: modelAccountVisibilityMessages.en, sessionManagement: sessionManagementMessages.en }
}

// User's explicit past choice wins; otherwise use the deployment default.
const savedLocale = localStorage.getItem('locale') || resolveDefaultLocale(
  window.__RUNTIME_CONFIG__?.DEFAULT_LOCALE,
  import.meta.env.VITE_DEFAULT_LOCALE,
)

const i18n = createI18n({
  legacy: false,
  locale: savedLocale,
  fallbackLocale: BUILT_IN_DEFAULT,
  globalInjection: true,
  pluralRules,
  // Some translations intentionally embed `<strong>` markup (e.g. agent step summaries).
  // We render them via v-html with our own sanitization, so silence vue-i18n's HTML warning
  // to avoid flooding the console and slowing renders during history loads.
  warnHtmlMessage: false,
  messages: Object.fromEntries(Object.entries(messages).map(([locale, bundle]) => [
    locale, { ...bundle, personalSkillCreate: personalSkillCreateMessages[locale.startsWith('zh') ? 'zh' : 'en'], feishuWikiUser: feishuWikiUserMessages[locale as keyof typeof feishuWikiUserMessages], feishuConnection: feishuConnectionMessages[locale.startsWith('zh') ? 'zh' : 'en'] },
  ]))
})

export default i18n
