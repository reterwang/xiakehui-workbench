-- 系统管理员创建的历史智能体归入平台内置，保留原ID、来源空间和配置。
ALTER TABLE custom_agents ADD COLUMN platform_provided BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE custom_agents SET platform_provided = TRUE
WHERE is_builtin = FALSE AND deleted_at IS NULL AND EXISTS (
 SELECT 1 FROM users u WHERE u.id = custom_agents.created_by
 AND u.is_system_admin = TRUE AND u.deleted_at IS NULL
);
CREATE INDEX idx_custom_agents_platform_provided ON custom_agents(platform_provided) WHERE deleted_at IS NULL;
