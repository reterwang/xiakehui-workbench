\set ON_ERROR_STOP on
BEGIN;

LOCK TABLE schema_migrations IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF (SELECT count(*) FROM schema_migrations) <> 1
        OR NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version = 154 AND NOT dirty)
        OR NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'data_sources' AND column_name = 'feishu_user_id')
        OR NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'feishu_wiki_oauth_grants' AND column_name = 'client_fingerprint')
        OR to_regclass('session_folders') IS NOT NULL
        OR to_regclass('session_shares') IS NOT NULL
        OR EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'sessions' AND column_name IN ('archived_at', 'folder_id'))
    THEN
        RAISE EXCEPTION 'Not the legacy Feishu-only version 154; no changes applied';
    END IF;
END $$;

\ir ../../migrations/versioned/000154_session_management.up.sql
COMMIT;
