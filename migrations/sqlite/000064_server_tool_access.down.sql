-- 存在同租户同名资源时，旧版索引无法恢复；迁移应整体失败并保留当前数据。
DROP INDEX IF EXISTS uq_tenant_skill_catalog_creator_name;
CREATE UNIQUE INDEX uq_tenant_skill_catalog_name ON tenant_skill_catalog(tenant_id,name) WHERE deleted_at IS NULL;
-- 只移除本批字段；不恢复或扩大历史共享授权。
ALTER TABLE tenant_skill_catalog DROP COLUMN created_by;
ALTER TABLE tenant_skill_catalog DROP COLUMN platform_provided;
ALTER TABLE tenant_skill_catalog DROP COLUMN enabled;
ALTER TABLE mcp_services DROP COLUMN created_by;
ALTER TABLE mcp_services DROP COLUMN platform_provided;
