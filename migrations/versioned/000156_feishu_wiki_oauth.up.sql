ALTER TABLE data_sources ADD COLUMN IF NOT EXISTS feishu_user_id VARCHAR(36) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS feishu_wiki_oauth_grants (
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    client_fingerprint TEXT NOT NULL,
    tenant_key TEXT NOT NULL,
    open_id TEXT NOT NULL,
    account_name TEXT NOT NULL,
    access_token TEXT NOT NULL,
    refresh_token TEXT NOT NULL,
    access_expires_at TIMESTAMPTZ NOT NULL,
    refresh_expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, user_id, client_id)
);

UPDATE data_sources SET status = 'paused', error_message = '飞书账号授权已失效，请在数据源第二步重新授权'
WHERE type = 'feishu' AND deleted_at IS NULL AND status <> 'paused' AND feishu_user_id = '';
