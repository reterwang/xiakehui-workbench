-- 统一服务器技能与个人工具归属；无法确定创建者的历史资源保持隔离。
ALTER TABLE tenant_skill_catalog ADD COLUMN created_by VARCHAR(36) NOT NULL DEFAULT '';
ALTER TABLE tenant_skill_catalog ADD COLUMN platform_provided BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tenant_skill_catalog ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT TRUE;
UPDATE tenant_skill_catalog SET created_by = COALESCE(
 (SELECT MIN(shared_by_user_id) FROM tool_shares s WHERE s.resource_type='skill' AND s.resource_id=tenant_skill_catalog.id HAVING COUNT(DISTINCT shared_by_user_id)=1),
 (SELECT MIN(u.id) FROM users u WHERE u.tenant_id=tenant_skill_catalog.tenant_id AND u.deleted_at IS NULL HAVING COUNT(*)=1), '');
UPDATE tenant_skill_catalog SET platform_provided=TRUE WHERE tenant_id IN (SELECT tenant_id FROM platform_tool_sources)
 OR EXISTS (SELECT 1 FROM users u WHERE u.id=tenant_skill_catalog.created_by AND u.is_system_admin=TRUE AND u.is_active=TRUE AND EXISTS
 (SELECT 1 FROM tool_shares s WHERE s.resource_type='skill' AND s.resource_id=tenant_skill_catalog.id AND s.shared_by_user_id=u.id));
ALTER TABLE mcp_services ADD COLUMN created_by VARCHAR(36) NOT NULL DEFAULT '';
ALTER TABLE mcp_services ADD COLUMN platform_provided BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE mcp_services SET created_by = COALESCE(
 (SELECT MIN(shared_by_user_id) FROM tool_shares s WHERE s.resource_type='mcp' AND s.resource_id=mcp_services.id HAVING COUNT(DISTINCT shared_by_user_id)=1),
 (SELECT MIN(u.id) FROM users u WHERE u.tenant_id=mcp_services.tenant_id AND u.deleted_at IS NULL HAVING COUNT(*)=1), '');
UPDATE mcp_services SET platform_provided=TRUE WHERE tenant_id IN (SELECT tenant_id FROM platform_tool_sources)
 OR EXISTS (SELECT 1 FROM users u WHERE u.id=mcp_services.created_by AND u.is_system_admin=TRUE AND u.is_active=TRUE AND EXISTS
 (SELECT 1 FROM tool_shares s WHERE s.resource_type='mcp' AND s.resource_id=mcp_services.id AND s.shared_by_user_id=u.id));

DROP INDEX IF EXISTS uq_tenant_skill_catalog_name;
CREATE UNIQUE INDEX uq_tenant_skill_catalog_creator_name ON tenant_skill_catalog(tenant_id,created_by,name) WHERE deleted_at IS NULL;
