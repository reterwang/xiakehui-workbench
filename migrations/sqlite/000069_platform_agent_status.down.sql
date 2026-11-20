INSERT INTO tenant_disabled_shared_agents (tenant_id, agent_id, source_tenant_id)
SELECT DISTINCT admin.tenant_id, agent.id, admin.tenant_id
FROM users AS admin CROSS JOIN custom_agents AS agent
WHERE admin.username = 'root' AND admin.is_system_admin AND admin.deleted_at IS NULL
  AND agent.platform_disabled AND agent.deleted_at IS NULL
ON CONFLICT DO NOTHING;

ALTER TABLE custom_agents DROP COLUMN platform_disabled;
