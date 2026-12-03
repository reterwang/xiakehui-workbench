import assert from 'node:assert/strict'
import test from 'node:test'
import type { FeishuConnectionStatus } from '../api/feishu'
import { feishuPermissionGroups, feishuPermissionNotices } from './feishuPermissions.ts'

test('permission groups keep actual grants, app availability and unverified status separate', () => {
  const status: FeishuConnectionStatus = {
    enabled: true, authorized: true, account_name: 'Fixture', browser: false, cli_ready: true, cli_version: 'fixture',
    authorization_complete: false,
    scopes: ['docx:document:create', 'drive:file:download', 'im:message:read', 'offline_access'],
    required_scopes: ['docx:document:create', 'docx:document:readonly', 'drive:file:download', 'drive:file:upload', 'wiki:node:read'],
    application_missing_scopes: ['drive:file:download'], missing_scopes: ['docx:document:readonly'],
  }
  const groups = feishuPermissionGroups(status)
  assert.deepEqual(groups.map(group => [group.key, group.granted]), [['docs', 1], ['drive', 0], ['wiki', 0]])
  assert.deepEqual(groups.flatMap(group => group.entries.map(entry => entry.state)),
    ['granted', 'personal', 'application', 'unverified', 'unverified'])
  assert.equal(feishuPermissionGroups({ ...status, authorized: false })[0]?.granted, 0)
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
    result({ ...action, kind: 'app_scope' }), result({ ...action, kind: 'resource_access' }),
  ])
  assert.deepEqual(informational.map(item => [item.kind, item.href]), [['app_scope', undefined], ['resource_access', undefined]])
})
