package database

import (
	"database/sql"
	"os"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/require"
)

func TestServerToolsPostgresMigration(t *testing.T) {
	dsn := os.Getenv("WEKNORA_SERVER_TOOLS_MIGRATION_DSN")
	if dsn == "" {
		t.Skip("requires an isolated PostgreSQL test database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	var name string
	require.NoError(t, db.QueryRow("SELECT current_database()").Scan(&name))
	require.Equal(t, "weknora_tool_share_test", name, "refuse any non-test database")
	root := sqliteRepoRoot(t)
	chdirAndRestore(t, root)
	m, err := migrate.New("file://migrations/versioned", dsn)
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	require.NoError(t, m.Migrate(146))
	require.NoError(t, m.Steps(1))
	version, dirty, err := m.Version()
	require.NoError(t, err)
	require.Equal(t, uint(147), version)
	require.False(t, dirty)
	var columns int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM information_schema.columns WHERE table_name='tenant_skill_catalog' AND column_name IN ('created_by','platform_provided','enabled')").Scan(&columns))
	require.Equal(t, 3, columns)
	require.NoError(t, m.Steps(-1))
	require.NoError(t, m.Steps(1))
	version, dirty, err = m.Version()
	require.NoError(t, err)
	require.Equal(t, uint(147), version)
	require.False(t, dirty)
}
