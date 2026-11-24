package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/stretchr/testify/require"
)

func TestSQLiteSessionSharingMigration(t *testing.T) {
	chdirAndRestore(t, sqliteRepoRoot(t))
	db := openSQLiteDB(t, filepath.Join(t.TempDir(), "shares.db")+"?_foreign_keys=on")
	driver, err := sqlite3migrate.WithInstance(db, &sqlite3migrate.Config{})
	require.NoError(t, err)
	migrations, err := migrate.NewWithDatabaseInstance("file://migrations/sqlite", "sqlite3", driver)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = migrations.Close() })
	checkSessionSharingMigration(t, db, migrations, 72)
}

func TestPostgresSessionSharingMigration(t *testing.T) {
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	chdirAndRestore(t, sqliteRepoRoot(t))
	migrations, err := migrate.New("file://migrations/versioned", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = migrations.Close() })
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	checkSessionSharingMigration(t, db, migrations, 155)
}

func checkSessionSharingMigration(t *testing.T, db *sql.DB, migrations *migrate.Migrate, version uint) {
	t.Helper()
	const cleanFixtures = `DELETE FROM sessions WHERE id IN ('share-migration', 'share-cascade');
		DELETE FROM session_folders WHERE id = 'share-project'; DELETE FROM tenants WHERE id = 990155;`
	execute := func(query string) {
		t.Helper()
		_, err := db.Exec(query)
		require.NoError(t, err)
	}
	countIs := func(query string, want int) {
		t.Helper()
		var count int
		require.NoError(t, db.QueryRow(query).Scan(&count))
		require.Equal(t, want, count)
	}
	require.NoError(t, ignoreNoChange(migrations.Migrate(version-1)))
	execute(cleanFixtures)
	t.Cleanup(func() { _, _ = db.Exec(cleanFixtures) })
	execute(`INSERT INTO tenants (id, name, business) VALUES (990155, 'Sharing migration', 'test');
		INSERT INTO session_folders (id, tenant_id, user_id, name) VALUES ('share-project', 990155, 'alice', 'Project');
		INSERT INTO sessions (id, tenant_id, user_id, title, folder_id, is_pinned)
		VALUES ('share-migration', 990155, 'alice', 'Keep the original', 'share-project', true),
		       ('share-cascade', 990155, 'alice', 'Foreign key check', 'share-project', false);`)
	require.NoError(t, migrations.Migrate(version))
	countIs(`SELECT COUNT(*) FROM session_folders WHERE id = 'share-project' AND pinned_at IS NULL AND archived_at IS NULL`, 1)
	execute(`UPDATE session_folders SET pinned_at = '2026-01-01 10:00:00', archived_at = '2026-01-02 10:00:00' WHERE id = 'share-project';
		INSERT INTO session_shares (id, session_id, owner_id, snapshot, created_at) VALUES
		('share-id', 'share-migration', 'alice', '{}', '2026-01-01 10:00:00'),
		('share-cascade-id', 'share-cascade', 'alice', '{}', '2026-01-01 10:00:00');`)
	_, err := db.Exec(`INSERT INTO session_shares (id, session_id, owner_id, snapshot, created_at)
		VALUES ('duplicate', 'share-migration', 'alice', '{}', '2026-01-01 10:00:00')`)
	require.Error(t, err)
	execute(`DELETE FROM sessions WHERE id = 'share-cascade'`)
	countIs(`SELECT COUNT(*) FROM session_shares WHERE id = 'share-cascade-id'`, 0)
	require.NoError(t, migrations.Migrate(version-1))
	_, err = db.Exec("SELECT 1 FROM session_shares")
	require.Error(t, err)
	_, err = db.Exec("SELECT archived_at FROM session_folders")
	require.Error(t, err)
	countIs(`SELECT COUNT(*) FROM sessions WHERE id = 'share-migration' AND folder_id = 'share-project' AND is_pinned = true`, 1)
	require.NoError(t, migrations.Migrate(version))
	countIs(`SELECT COUNT(*) FROM session_shares`, 0)
	countIs(`SELECT COUNT(*) FROM session_folders WHERE id = 'share-project' AND pinned_at IS NULL AND archived_at IS NULL`, 1)
}
