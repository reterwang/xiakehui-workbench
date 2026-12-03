import assert from 'node:assert/strict'
import test from 'node:test'
import type { FeishuConnectionStatus } from '../api/feishu'
import { feishuConnectionMessages } from '../i18n/feishuConnection.ts'
import { feishuPermissionGroups, feishuPermissionNotices } from './feishuPermissions.ts'

test('permission groups keep actual grants, app availability and unverified status separate', () => {
  const status: FeishuConnectionStatus = {
    enabled: true, authorized: true, account_name: 'Fixture', browser: false, cli_ready: true, cli_version: 'fixture',
    authorization_complete: false,
    scopes: ['docx:document:create', 'drive:file:download', 'im:message:read', 'im:message:delete', 'offline_access'],
    required_scopes: ['docx:document:create', 'docx:document:readonly', 'drive:file:download', 'drive:file:upload', 'wiki:node:read'],
    available_user_scopes: ['docx:document:create', 'im:message:read', 'im:message:read', 'calendar:calendar:read',
      'approval:instance:read', 'mindnotes:node:read', 'example:feature:read', 'offline_access'],
    application_missing_scopes: ['drive:file:download'], missing_scopes: ['docx:document:readonly'],
  }
  const groups = feishuPermissionGroups(status)
  assert.deepEqual(groups.map(group => [group.key, group.granted]), [
    ['docs', 1], ['drive', 0], ['wiki', 0], ['mindnote', 0], ['im', 1], ['calendar', 0], ['approval', 0], ['other', 0],
  ])
  const entries = groups.flatMap(group => group.entries)
  assert.deepEqual(entries.map(entry => entry.state), [
    'granted', 'personal', 'application', 'unverified', 'unverified', 'personal', 'granted', 'personal', 'personal', 'personal',
  ])
  assert.equal(entries.filter(entry => entry.scope === 'im:message:read').length, 1)
  assert.ok(entries.every(entry => entry.scope !== 'im:message:delete' && entry.scope !== 'offline_access'))
  for (const { key } of groups) {
    assert.ok(Object.hasOwn(feishuConnectionMessages.zh.scope.groups, key), key)
    assert.ok(Object.hasOwn(feishuConnectionMessages.en.scope.groups, key), key)
  }
  assert.ok(feishuPermissionGroups({ ...status, authorized: false }).every(group => group.granted === 0))
  assert.deepEqual(feishuPermissionGroups({ ...status, available_user_scopes: undefined }).map(group => group.key),
    ['docs', 'drive', 'wiki'])
})

test('only a trusted Feishu tool result with a valid request can render an authorization link', () => {
  const requestID = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'
  const action = { kind: 'user_scope', scope: 'docx:document:create', request_id: requestID, href: 'https://example.test' }
  const result = (feishu_permission: object) => ({ type: 'tool_call', tool_name: 'call_feishu_cli', success: false,
    tool_data: { feishu_permission } })
  const notice = result(action)
  assert.deepEqual(feishuPermissionNotices([notice, notice]), [{
    key: requestID, kind: 'user_scope', scope: action.scope, href: `/platform/toolbox/feishu?authorization=${requestID}`,
  }])
  assert.deepEqual(feishuPermissionNotices([
    { ...notice, type: 'answer' }, { ...notice, tool_name: 'web_fetch' }, { ...notice, success: true },
    result({ ...action, request_id: 'malformed-id' }), result({ ...action, scope: 'im:message:read' }),
  ]), [])
  const informational = feishuPermissionNotices([
    result({ ...action, kind: 'app_scope', scope: 'calendar:calendar:read' }),
    result({ ...action, kind: 'resource_access' }),
  ])
  assert.deepEqual(informational.map(item => [item.kind, item.href]), [['app_scope', undefined], ['resource_access', undefined]])
})
