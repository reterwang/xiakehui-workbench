package database

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDocumentAssetsMigrationUpgradeDowngradeAndMultiDocumentResource(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "assets.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec("CREATE TABLE mcp_endpoints (id TEXT PRIMARY KEY)").Error)
	up, err := os.ReadFile("../../migrations/sqlite/000075_document_assets.up.sql")
	require.NoError(t, err)
	down, err := os.ReadFile("../../migrations/sqlite/000075_document_assets.down.sql")
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Exec(string(up)).Error)
		for _, doc := range []string{"a", "b"} {
			require.NoError(t, db.Exec(`INSERT INTO document_assets
 (document_id,resource_id,tenant_id,knowledge_base_id,kind,basis,document_fingerprint)
 VALUES (?, 'same-image', 1, 'kb', 'image', 'source', 'v1')`, doc).Error)
		}
		var count int64
		require.NoError(t, db.Table("document_assets").Count(&count).Error)
		require.EqualValues(t, 2, count)
		require.NoError(t, db.Exec(string(down)).Error)
	}
}
