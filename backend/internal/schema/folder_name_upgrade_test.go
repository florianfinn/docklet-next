// Source: docklet-next/docs/design/stack-root-layout.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original upgrade test for stacks that share a folder name.

package schema

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/florianfinn/docklet-next/backend/resources"
)

// Migration 011 rebuilds the projects table. Stacks, tags and indexes survive, and only the path stays unique.
func TestFolderNameMigrationKeepsStacksAndTags(t *testing.T) {
	for name, initialize := range map[string]func(*testing.T, string) *database.DB{
		"hub": func(t *testing.T, path string) *database.DB {
			db, err := database.InitializeHub(t.Context(), sqlitestore.URL(path), database.MigrationOptions{})
			require.NoError(t, err)
			return db
		},
		"agent": func(t *testing.T, path string) *database.DB {
			db, err := database.Initialize(t.Context(), sqlitestore.URL(path), database.MigrationOptions{})
			require.NoError(t, err)
			return db
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "upgrade.db")
			pool, err := sqlitestore.Open(t.Context(), path, true, false)
			require.NoError(t, err)
			files, err := fs.Sub(resources.FS, "migrations/sqlite")
			require.NoError(t, err)
			provider, err := goose.NewProvider(goose.DialectSQLite3, pool, files)
			require.NoError(t, err)
			_, err = provider.UpTo(t.Context(), 10)
			require.NoError(t, err)
			insert := `INSERT INTO projects VALUES(?,1700000000000001,1700000000000002,?,?,?,'running','reason',3,2,'compose','["a"]','["b"]',1,1700000000000003)`
			_, err = pool.ExecContext(t.Context(), insert, "one", "app", "app", "/projects/media/app")
			require.NoError(t, err)
			_, err = pool.ExecContext(t.Context(), insert, "two", "app", "app", "/projects/games/app")
			require.Error(t, err, "the former rule")
			_, err = pool.ExecContext(t.Context(), insert, "bare", "bare", nil, "/projects/bare")
			require.NoError(t, err)
			_, err = pool.ExecContext(t.Context(), `INSERT INTO project_tags VALUES('one','ui-tag','ui','red'),('one','file-tag','compose','blue'),('bare','ui-tag','ui','red')`)
			require.NoError(t, err)
			const rows, tags = "SELECT * FROM projects ORDER BY id", "SELECT * FROM project_tags ORDER BY project_id,name"
			const indexes = "SELECT name,sql FROM sqlite_schema WHERE type='index' AND tbl_name IN ('projects','project_tags') AND sql IS NOT NULL ORDER BY name"
			rowsBefore, tagsBefore, indexesBefore := sqlRows(t, pool, rows), sqlRows(t, pool, tags), sqlRows(t, pool, indexes)
			require.Len(t, rowsBefore, 2)
			require.Len(t, tagsBefore, 3)
			require.NoError(t, pool.Close())

			db := initialize(t, path)
			defer db.Close()
			actual, err := db.SQLDB()
			require.NoError(t, err)
			require.Equal(t, rowsBefore, sqlRows(t, actual, rows))
			require.Equal(t, tagsBefore, sqlRows(t, actual, tags))
			require.Equal(t, indexesBefore, sqlRows(t, actual, indexes))
			require.Empty(t, sqlRows(t, actual, "PRAGMA foreign_key_check"))
			require.Empty(t, sqlRows(t, actual, "SELECT name FROM sqlite_schema WHERE name IN ('projects_next','project_tags_kept')"))
			_, err = actual.ExecContext(t.Context(), insert, "two", "app", "app", "/projects/games/app")
			require.NoError(t, err)
			_, err = actual.ExecContext(t.Context(), insert, "three", "app", "app", "/projects/games/app")
			require.Error(t, err, "the path stays unique")
			_, err = actual.ExecContext(t.Context(), "DELETE FROM projects WHERE id='one'")
			require.NoError(t, err)
			require.Equal(t, [][]string{{"bare"}}, sqlRows(t, actual, "SELECT project_id FROM project_tags"), "tags still go with their stack")
		})
	}
}
