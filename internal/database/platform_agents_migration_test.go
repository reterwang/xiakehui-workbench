package database

import (
	"database/sql"
	"os"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/require"
)

func TestPlatformProvidedAgentsPostgresMigration(t *testing.T) {
	dsn := os.Getenv("WEKNORA_PLATFORM_AGENTS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL database weknora_platform_agents_test")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	var name string
	require.NoError(t, db.QueryRow("SELECT current_database()").Scan(&name))
	require.Equal(t, "weknora_platform_agents_test", name, "refuse non-test database")
	chdirAndRestore(t, sqliteRepoRoot(t))
	m, err := migrate.New("file://migrations/versioned", dsn)
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	require.NoError(t, m.Migrate(147))
	_, err = db.Exec(`INSERT INTO users(id,username,email,password_hash,is_system_admin) VALUES
 ('admin1','admin1','admin1@example.invalid','test-only',TRUE),
 ('admin2','admin2','admin2@example.invalid','test-only',TRUE),
 ('user','user','user@example.invalid','test-only',FALSE);
 INSERT INTO custom_agents(id,name,tenant_id,created_by,config) VALUES
 ('a','管理员一',10,'admin1','{"model_id":"unchanged"}'),
 ('b','管理员二',30,'admin2','{}'),('c','普通用户',20,'user','{}'),('d','未知来源',10,'','{}');`)
	require.NoError(t, err)
	snapshot := func() string {
		var value string
		require.NoError(t, db.QueryRow(`SELECT md5(string_agg(row_to_json(s)::text,'' ORDER BY id)) FROM
   (SELECT id,name,tenant_id,created_by,config,is_builtin FROM custom_agents) s`).Scan(&value))
		return value
	}
	before := snapshot()
	for i := 0; i < 2; i++ {
		require.NoError(t, m.Steps(1))
		version, dirty, err := m.Version()
		require.NoError(t, err)
		require.EqualValues(t, 148, version)
		require.False(t, dirty)
		require.Equal(t, before, snapshot(), "历史ID、空间、创建者、配置与固定内置标记保持不变")
		var ids string
		require.NoError(t, db.QueryRow("SELECT string_agg(id,',' ORDER BY id) FROM custom_agents WHERE platform_provided").Scan(&ids))
		require.Equal(t, "a,b", ids)
		if i == 0 {
			require.NoError(t, m.Steps(-1))
		}
	}
}
