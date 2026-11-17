-- root 接收空间资料时使用独立复制任务，不修改源空间成员关系。
CREATE TABLE workspace_root_copies (
 id VARCHAR(36) PRIMARY KEY,
 source_tenant_id BIGINT NOT NULL,
 target_tenant_id BIGINT NOT NULL,
 root_user_id VARCHAR(36) NOT NULL,
 previous_owner_id VARCHAR(36) NOT NULL,
 actor_id VARCHAR(36) NOT NULL,
 mappings TEXT NOT NULL,
 status VARCHAR(20) NOT NULL,
 completed INTEGER NOT NULL DEFAULT 0,
 attempt INTEGER NOT NULL DEFAULT 1,
 error TEXT NOT NULL DEFAULT '',
 created_at TIMESTAMP NOT NULL,
 updated_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_workspace_root_copies_source ON workspace_root_copies(source_tenant_id, created_at);
