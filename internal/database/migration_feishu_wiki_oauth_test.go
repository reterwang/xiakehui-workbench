package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func testFeishuWikiOAuthMigration(t *testing.T, db *sql.DB, migration string) {
	t.Helper()
	tx, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	if strings.HasPrefix(migration, "versioned/") {
		_, err = tx.Exec(`CREATE SCHEMA feishu_wiki_migration_test;
			SET LOCAL search_path TO feishu_wiki_migration_test;
			CREATE TABLE tenants (id BIGINT PRIMARY KEY);
			CREATE TABLE users (id VARCHAR(36) PRIMARY KEY);`)
		require.NoError(t, err)
	}
	_, err = tx.Exec(`CREATE TEMP TABLE data_sources (
		id TEXT PRIMARY KEY, type TEXT, status TEXT, config TEXT, error_message TEXT, deleted_at TEXT
	)`)
	require.NoError(t, err)
	const config = `{"credentials":{"app_id":"cli_fixture","app_secret":"enc:v1:fixture"},` +
		`"resource_ids":["12345:parent"]}`
	cases := []struct {
		id, kind, before, after string
		deleted                 bool
	}{
		{"legacy", "feishu", "active", "paused", false},
		{"broken", "feishu", "error", "paused", false},
		{"manually-paused", "feishu", "paused", "paused", false},
		{"deleted", "feishu", "active", "active", true},
		{"drive", "feishu_drive", "active", "active", false},
		{"lark", "lark", "active", "active", false},
	}
	for _, source := range cases {
		var deletedAt any
		if source.deleted {
			deletedAt = "2026-11-24"
		}
		_, err = tx.Exec("INSERT INTO data_sources VALUES ($1,$2,$3,$4,'',$5)",
			source.id, source.kind, source.before, config, deletedAt)
		require.NoError(t, err)
	}
	root := sqliteRepoRoot(t)
	up, err := os.ReadFile(filepath.Join(root, "migrations", migration+".up.sql"))
	require.NoError(t, err)
	_, err = tx.Exec(string(up))
	require.NoError(t, err)
	for _, source := range cases {
		var state, binding, storedConfig, message string
		row := tx.QueryRow("SELECT status,feishu_user_id,config,error_message FROM data_sources WHERE id=$1", source.id)
		require.NoError(t, row.Scan(&state, &binding, &storedConfig, &message))
		require.Equal(t, source.after, state, source.id)
		require.Equal(t, config, storedConfig, source.id)
		require.Empty(t, binding, source.id)
		if source.before != source.after {
			require.Contains(t, message, "重新授权", source.id)
		} else {
			require.Empty(t, message, source.id)
		}
	}
	var count int
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM feishu_wiki_oauth_grants").Scan(&count))
	require.Zero(t, count)
	down, err := os.ReadFile(filepath.Join(root, "migrations", migration+".down.sql"))
	require.NoError(t, err)
	_, err = tx.Exec(string(down))
	require.NoError(t, err)
}

func TestSQLiteFeishuWikiOAuthMigration(t *testing.T) {
	db := openSQLiteDB(t, filepath.Join(t.TempDir(), "feishu-wiki-oauth.db"))
	testFeishuWikiOAuthMigration(t, db, "sqlite/000073_feishu_wiki_oauth")
}

func TestPostgresFeishuWikiOAuthMigration(t *testing.T) {
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to run PostgreSQL migration tests")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	testFeishuWikiOAuthMigration(t, db, "versioned/000156_feishu_wiki_oauth")
}
