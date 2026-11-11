-- 公司身份与平台身份分开保存，保留原用户ID及历史数据。
ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS department_name VARCHAR(255) NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS company_identities (
 provider VARCHAR(64) NOT NULL,
 subject VARCHAR(128) NOT NULL,
 wx_id VARCHAR(128) NOT NULL DEFAULT '',
 user_id VARCHAR(36) NOT NULL REFERENCES users(id),
 PRIMARY KEY(provider, subject),
 UNIQUE(user_id)
);
