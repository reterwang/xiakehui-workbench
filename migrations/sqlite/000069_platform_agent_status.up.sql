ALTER TABLE custom_agents ADD COLUMN platform_disabled BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE custom_agents AS agent
SET platform_disabled = TRUE
WHERE agent.deleted_at IS NULL
  AND (agent.platform_provided OR (
    agent.id IN ('builtin-smart-reasoning', 'builtin-wiki-researcher', 'builtin-data-analyst', 'builtin-quick-answer')
    AND agent.tenant_id = (SELECT tenant_id FROM platform_infrastructures WHERE id = 1)
  ))
  AND EXISTS (
    SELECT 1 FROM tenant_disabled_shared_agents AS disabled
    JOIN users AS admin ON admin.tenant_id = disabled.tenant_id
    WHERE admin.username = 'root' AND admin.is_system_admin AND admin.deleted_at IS NULL
      AND disabled.agent_id = agent.id AND disabled.source_tenant_id = disabled.tenant_id
  );

DELETE FROM tenant_disabled_shared_agents AS disabled
WHERE disabled.source_tenant_id = disabled.tenant_id
  AND EXISTS (SELECT 1 FROM users AS admin WHERE admin.tenant_id = disabled.tenant_id
      AND admin.username = 'root' AND admin.is_system_admin AND admin.deleted_at IS NULL)
  AND EXISTS (SELECT 1 FROM custom_agents AS agent WHERE agent.id = disabled.agent_id AND agent.platform_disabled);
