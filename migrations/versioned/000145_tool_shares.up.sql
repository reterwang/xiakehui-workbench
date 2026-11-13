-- 技能和 MCP 按共享空间授权，源配置和凭据保持原归属。
CREATE TABLE tool_shares (
    id VARCHAR(36) PRIMARY KEY,
    organization_id VARCHAR(36) NOT NULL REFERENCES organizations(id),
    resource_type VARCHAR(16) NOT NULL CHECK (resource_type IN ('skill', 'mcp')),
    resource_id VARCHAR(36) NOT NULL,
    source_tenant_id BIGINT NOT NULL REFERENCES tenants(id),
    shared_by_user_id VARCHAR(36) NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (organization_id, resource_type, resource_id, source_tenant_id)
);
CREATE INDEX idx_tool_shares_resource ON tool_shares(resource_type, resource_id, source_tenant_id);
