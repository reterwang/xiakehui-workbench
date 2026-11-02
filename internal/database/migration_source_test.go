package database

import (
	"testing"

	"github.com/golang-migrate/migrate/v4/source"
	"github.com/stretchr/testify/require"
)

// Check both migration registries without requiring a live PostgreSQL server.
// Independently merged migrations must not reuse a version in either dialect.
func TestMigrationSourcesHaveUniqueVersions(t *testing.T) {
	root := sqliteRepoRoot(t)
	// Match the runtime's relative migration URLs. A raw Windows absolute
	// path after file:// is parsed as a host/port rather than a file path.
	t.Chdir(root)
	for _, dialect := range []string{"sqlite", "versioned"} {
		t.Run(dialect, func(t *testing.T) {
			migrations, err := source.Open("file://migrations/" + dialect)
			require.NoError(t, err)
			require.NoError(t, migrations.Close())
		})
	}
}
