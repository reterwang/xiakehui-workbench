.bail on
PRAGMA foreign_keys = ON;
BEGIN IMMEDIATE;

CREATE TEMP TABLE feishu_bridge_check (valid INTEGER NOT NULL CHECK (valid = 1));
INSERT INTO feishu_bridge_check VALUES (
    (SELECT count(*) FROM schema_migrations) = 1
    AND EXISTS (SELECT 1 FROM schema_migrations WHERE version = 71 AND dirty = 0)
    AND EXISTS (SELECT 1 FROM pragma_table_info('data_sources') WHERE name = 'feishu_user_id')
    AND EXISTS (SELECT 1 FROM pragma_table_info('feishu_wiki_oauth_grants') WHERE name = 'client_fingerprint')
    AND NOT EXISTS (SELECT 1 FROM sqlite_schema WHERE name IN ('session_folders', 'session_shares'))
    AND NOT EXISTS (SELECT 1 FROM pragma_table_info('sessions') WHERE name IN ('archived_at', 'folder_id'))
);

.read migrations/sqlite/000071_session_management.up.sql
.read migrations/sqlite/000072_session_projects_sharing.up.sql
UPDATE schema_migrations SET version = 73 WHERE version = 71 AND dirty = 0;
DROP TABLE feishu_bridge_check;
COMMIT;
