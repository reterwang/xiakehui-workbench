package database

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSQLiteModelAccountVisibilityUpgrade(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 69))
	dbPath := filepath.Join(t.TempDir(), "models.db")
	opts := MigrationOptions{SQLiteDBPath: dbPath}
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", opts))
	db := openSQLiteDB(t, dbPath)
	const insertModel = `INSERT INTO models (id, tenant_id, name, type, source, parameters, enabled, is_builtin)
		VALUES (?, ?, ?, 'KnowledgeQA', 'remote', '{}', ?, ?)`
	_, err := db.Exec(insertModel, "legacy", 1, "Existing model", true, true)
	require.NoError(t, err)
	_, err = db.Exec(insertModel, "legacy-disabled", 2, "Disabled model", false, false)
	require.NoError(t, err)
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 70))
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", opts))
	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, 70, version)
	require.False(t, dirty)
	_, err = db.Exec(insertModel, "new", 2, "New model", true, false)
	require.NoError(t, err)
	for _, tt := range []struct {
		id, mode string
		enabled  bool
		builtin  bool
	}{
		{"legacy", types.ModelAccountVisibilityAll, true, true},
		{"legacy-disabled", types.ModelAccountVisibilityAll, false, false},
		{"new", types.ModelAccountVisibilityInclude, true, false},
	} {
		var visibility types.ModelAccountVisibility
		var enabled, builtin bool
		require.NoError(t, db.QueryRow("SELECT account_visibility, enabled, is_builtin FROM models WHERE id = ?", tt.id).
			Scan(&visibility, &enabled, &builtin))
		require.Equal(t, types.ModelAccountVisibility{Mode: tt.mode, UserIDs: []string{}}, visibility)
		require.Equal(t, tt.enabled, enabled)
		require.Equal(t, tt.builtin, builtin)
	}
	down, err := os.ReadFile(filepath.Join(repoRoot, "migrations", "sqlite", "000070_model_account_visibility.down.sql"))
	require.NoError(t, err)
	_, err = db.Exec(string(down))
	require.NoError(t, err)
	var remaining, columns int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM models WHERE id IN ('legacy', 'legacy-disabled', 'new')").Scan(&remaining))
	require.Equal(t, 3, remaining)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM pragma_table_info('models') WHERE name = 'account_visibility'").Scan(&columns))
	require.Zero(t, columns)
}
