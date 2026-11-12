-- 仅固定系统管理员配置来源；保留历史资源与基础设施绑定。
CREATE TABLE IF NOT EXISTS platform_infrastructures (
    id BIGINT PRIMARY KEY,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id)
);
