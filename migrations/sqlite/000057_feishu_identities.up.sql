-- 飞书应用内的稳定身份绑定，不使用姓名或邮箱自动合并。
CREATE TABLE IF NOT EXISTS feishu_identities (
    client_id TEXT NOT NULL,
    tenant_key TEXT NOT NULL,
    open_id TEXT NOT NULL,
    user_id TEXT NOT NULL REFERENCES users(id),
    PRIMARY KEY (client_id, tenant_key, open_id),
    UNIQUE (user_id)
);
