-- 平台公共工具默认进入所有共享空间；不添加来源空间成员关系。
ALTER TABLE tool_shares ADD COLUMN is_platform_default BOOLEAN NOT NULL DEFAULT FALSE;

-- 用户确认仅选择 root 的个人默认空间，不改变全局基础配置来源。
CREATE TABLE platform_tool_sources (
    id BIGINT PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id)
);
INSERT INTO platform_tool_sources (id, tenant_id)
SELECT 1, u.tenant_id FROM users u
JOIN tenants t ON t.id = u.tenant_id AND t.deleted_at IS NULL
WHERE u.username = 'root' AND u.is_system_admin = TRUE AND u.is_active = TRUE AND u.deleted_at IS NULL AND u.tenant_id > 0
ORDER BY u.created_at, u.id LIMIT 1
ON CONFLICT (id) DO NOTHING;

WITH source AS (
    SELECT p.tenant_id, u.id AS actor FROM platform_tool_sources p
    JOIN tenants t ON t.id = p.tenant_id AND t.deleted_at IS NULL
    JOIN users u ON u.tenant_id = p.tenant_id
    WHERE p.id = 1 AND u.is_system_admin = TRUE AND u.is_active = TRUE AND u.deleted_at IS NULL
    ORDER BY u.created_at, u.id LIMIT 1
), resources AS (
    SELECT 'mcp' AS kind, m.id, m.tenant_id FROM mcp_services m WHERE m.is_builtin = FALSE AND m.deleted_at IS NULL
    UNION ALL SELECT 'skill', s.id, s.tenant_id FROM tenant_skill_catalog s WHERE s.deleted_at IS NULL
)
INSERT INTO tool_shares (id, organization_id, resource_type, resource_id, source_tenant_id, shared_by_user_id, is_platform_default)
SELECT md5(o.id || r.kind || r.id || s.tenant_id::text), o.id, r.kind, r.id, s.tenant_id, s.actor, TRUE
FROM source s JOIN resources r ON r.tenant_id = s.tenant_id
CROSS JOIN organizations o WHERE o.deleted_at IS NULL
ON CONFLICT (organization_id, resource_type, resource_id, source_tenant_id)
DO UPDATE SET is_platform_default = TRUE;
