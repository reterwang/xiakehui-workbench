import { test } from 'node:test'
import assert from 'node:assert/strict'
import { platformScopedURL } from './platformScope'

test('platform tenant scope never changes normal, shared, model or chat endpoints', () => {
  const page = 'https://example.com/platform/settings?section=platform-management&target_tenant=42'
  assert.equal(platformScopedURL('/api/v1/agents/a', page), '/api/v1/system/admin/platform/tenants/42/agents/a')
  assert.equal(platformScopedURL('/api/v1/tenants/1/members', page), '/api/v1/system/admin/platform/tenants/42/members')
  for (const path of ['/api/v1/agent-chat/s', '/api/v1/sessions/s', '/api/v1/models', '/api/v1/organizations']) assert.equal(platformScopedURL(path, page), path)
  assert.equal(platformScopedURL('/api/v1/agents/a', 'https://example.com/platform/settings?section=models&target_tenant=42'), '/api/v1/agents/a')
  assert.equal(platformScopedURL('/api/v1/agents/a', page.replace('42', '-1')), '/api/v1/agents/a')
})
