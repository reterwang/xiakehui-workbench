ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN department_name TEXT NOT NULL DEFAULT '';
CREATE TABLE company_identities (
 provider TEXT NOT NULL,
 subject TEXT NOT NULL,
 wx_id TEXT NOT NULL DEFAULT '',
 user_id TEXT NOT NULL REFERENCES users(id),
 PRIMARY KEY(provider, subject),
 UNIQUE(user_id)
);
