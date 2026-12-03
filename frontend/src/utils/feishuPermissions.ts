import type { FeishuConnectionStatus } from '../api/feishu'

const documentGroups: Record<string, string> = {
  docs: 'docs', docx: 'docs', markdown: 'markdown',
  drive: 'drive', space: 'drive', wiki: 'wiki', sheets: 'sheets', base: 'base', bitable: 'base',
  slides: 'slides', board: 'board', mindnote: 'mindnote', mindnotes: 'mindnote',
}

const businessGroups: Record<string, string> = {
  im: 'im', calendar: 'calendar', approval: 'approval', contact: 'contact', task: 'task',
  mail: 'mail', vc: 'meeting', minutes: 'meeting', attendance: 'attendance', okr: 'okr',
}

const groupOrder = new Set([...Object.values(documentGroups), ...Object.values(businessGroups), 'other'])

const resources: Record<string, string> = {
  'board:whiteboard:node': 'boardNode', 'docs:document.comment': 'comment',
  'docs:document.content': 'docContent', 'docs:document.media': 'media',
  'docs:permission.member': 'permissionMember', 'docs:permission.setting': 'permissionSetting',
  'docs:secure_label': 'secureLabel', 'drive:drive.metadata': 'driveMetadata',
  'drive:file:view_record': 'fileViewRecord', 'drive:quota_detail': 'driveQuota',
  'mindnote:node': 'mindnoteNode', 'sheets:spreadsheet.meta': 'spreadsheetMetadata', 'wiki:node': 'wikiNode',
  'wiki:space': 'wikiSpace', 'wiki:member': 'wikiMember',
  'base:appmode_block': 'appBlock', 'base:appmode_page': 'appPage',
  'calendar:calendar.event': 'calendarEvent', 'approval:instance': 'approvalInstance',
  'approval:approval': 'approvalDefinition', 'im:chat': 'chat',
  message: 'message', calendar: 'calendar',
  document: 'document', docs: 'document', file: 'file', folder: 'folder',
  spreadsheet: 'spreadsheet', presentation: 'presentation', app: 'baseApp', appmode: 'appMode',
  block: 'block', dashboard: 'dashboard', field: 'field', form: 'form', history: 'history',
  record: 'record', role: 'role', table: 'table', template: 'template', view: 'view',
  workflow: 'workflow', workspace: 'workspace',
}

const operations: Record<string, string> = {
  read: 'read', readonly: 'read', read_one: 'read', retrieve: 'retrieve', create: 'create',
  write_only: 'write', update: 'edit', copy: 'copy', delete: 'delete', move: 'move',
  download: 'download', upload: 'upload', export: 'export', import: 'import', shortcut: 'shortcut',
  screenshot: 'screenshot', auth: 'check', apply: 'apply', transfer: 'transfer',
  send_as_user: 'send',
}

const scopeFormat = /^[A-Za-z0-9_:.-]{1,180}$/
export const feishuConsentID = /^[A-Z2-7]{26}$/

function documentPermissionGroup(scope: string) {
  if (scope === 'search:docs:read') return 'docs'
  if (!scopeFormat.test(scope)) return undefined
  const domain = scope.split(':')[0] ?? ''
  return Object.hasOwn(documentGroups, domain) ? documentGroups[domain] : undefined
}

type Translate = (key: string, names: Record<string, string>) => string

export function feishuScopeLabel(scope: string, t: Translate) {
  if (scope === 'search:docs:read') return t('feishuConnection.scope.search', {})
  const parts = scope.split(':')
  const suffix = parts.at(-1) ?? ''
  const specific = parts.slice(0, -1).join(':')
  const relative = parts.slice(1, -1).join(':')
  const operation = Object.hasOwn(operations, suffix) ? operations[suffix] : undefined
  const resource = Object.hasOwn(resources, specific) ? resources[specific]
    : Object.hasOwn(resources, relative) ? resources[relative] : undefined
  if (!operation || !resource) return scope
  return t('feishuConnection.scope.label', {
    operation: t(`feishuConnection.scope.operations.${operation}`, {}),
    resource: t(`feishuConnection.scope.resources.${resource}`, {}),
  })
}

type PermissionState = 'granted' | 'personal' | 'application' | 'unverified'

export function feishuPermissionGroups(status: FeishuConnectionStatus | null) {
  const grouped = new Map<string, { key: string; granted: number; entries: { scope: string; state: PermissionState }[] }>()
  if (!status) return []
  const actual = new Set(status.authorized ? status.scopes : [])
  actual.delete('offline_access')
  const verified = !status.authorized || actual.size > 0
  const available = new Set(status.available_user_scopes)
  const appMissing = new Set(status.application_missing_scopes)
  const personalMissing = new Set(status.missing_scopes)
  for (const scope of new Set([...(status.required_scopes ?? []), ...available, ...appMissing, ...personalMissing])) {
    if (!scopeFormat.test(scope) || scope === 'offline_access') continue
    const domain = scope.split(':')[0] ?? ''
    const key = documentPermissionGroup(scope) ?? (Object.hasOwn(businessGroups, domain) ? businessGroups[domain] : 'other')
    const state = appMissing.has(scope) ? 'application' : actual.has(scope) ? 'granted'
      : verified && (available.has(scope) || personalMissing.has(scope)) ? 'personal' : 'unverified'
    const group = grouped.get(key) ?? { key, granted: 0, entries: [] }
    if (state === 'granted') group.granted++
    group.entries.push({ scope, state })
    grouped.set(key, group)
  }
  return [...groupOrder].flatMap(key => {
    const group = grouped.get(key)
    if (!group) return []
    group.entries.sort((left, right) => left.scope.localeCompare(right.scope))
    return [group]
  })
}

export function feishuPermissionNotices(events: readonly unknown[]) {
  const notices = new Map<string, { key: string; kind: string; scope?: string; href?: string }>()
  for (const value of events) {
    if (!value || typeof value !== 'object') continue
    const event = value as Record<string, unknown>
    if (event.type !== 'tool_call' || event.tool_name !== 'call_feishu_cli' || event.success !== false) continue
    const action = (event.tool_data as { feishu_permission?: Record<string, unknown> } | undefined)?.feishu_permission
    if (!action || typeof action.kind !== 'string') continue
    const scope = typeof action.scope === 'string' && documentPermissionGroup(action.scope) ? action.scope : undefined
    if (action.kind === 'user_scope' && scope && typeof action.request_id === 'string' && feishuConsentID.test(action.request_id)) {
      const key = action.request_id
      notices.set(key, { key, kind: action.kind, scope, href: `/platform/toolbox/feishu?authorization=${key}` })
    } else if (action.kind === 'app_scope' || action.kind === 'resource_access') {
      const key = `${action.kind}:${scope ?? ''}`
      notices.set(key, { key, kind: action.kind, scope })
    }
  }
  return [...notices.values()]
}
