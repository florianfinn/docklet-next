// Source: docklet-next/issues/703
// Revision: 5a6d591d1f6e0dbc2052ff01e8c938cbfa7326bc
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original stop acknowledgement migration upgrade test.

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

// A10: existing stop intents survive migration 010 as legacy rows (empty
// generation); generations of one container coexist and repeat inserts are no-ops.
func TestStopAcknowledgementMigrationKeepsIntents(t *testing.T) {
	for _, hub := range []bool{false, true} {
		t.Run(map[bool]string{false: "agent", true: "hub"}[hub], func(t *testing.T) {
			initialize := database.Initialize
			if hub {
				initialize = database.InitializeHub
			}
			path := filepath.Join(t.TempDir(), "upgrade.db")
			pool, err := sqlitestore.Open(t.Context(), path, true, false)
			require.NoError(t, err)
			files, err := fs.Sub(resources.FS, "migrations/sqlite")
			require.NoError(t, err)
			provider, err := goose.NewProvider(goose.DialectSQLite3, pool, files)
			require.NoError(t, err)
			_, err = provider.UpTo(t.Context(), 9)
			require.NoError(t, err)
			_, err = pool.ExecContext(t.Context(), `INSERT INTO runtime_stop_intents(container_id,container_name,project_id,recorded_at) VALUES('stopped','app','project','2026-11-03 10:30:00')`)
			require.NoError(t, err)
			require.NoError(t, pool.Close())

			db, err := initialize(t.Context(), sqlitestore.URL(path), database.MigrationOptions{})
			require.NoError(t, err)
			actual, err := db.SQLDB()
			require.NoError(t, err)
			require.Equal(t, [][]string{{"stopped", "", "app", "project"}}, sqlRows(t, actual, "SELECT container_id,started_at,container_name,project_id FROM runtime_stop_intents"))
			for _, generation := range []string{"2026-11-03T10:00:00Z", "2026-11-03T10:00:00Z", "2026-11-03T11:00:00Z"} {
				_, err = actual.ExecContext(t.Context(), `INSERT INTO runtime_stop_intents VALUES('stopped',?,'app','project',CURRENT_TIMESTAMP) ON CONFLICT DO NOTHING`, generation)
				require.NoError(t, err)
			}
			require.NoError(t, db.Close())
			db, err = initialize(t.Context(), sqlitestore.URL(path), database.MigrationOptions{})
			require.NoError(t, err)
			defer db.Close()
			actual, err = db.SQLDB()
			require.NoError(t, err)
			require.Equal(t, [][]string{{""}, {"2026-11-03T10:00:00Z"}, {"2026-11-03T11:00:00Z"}}, sqlRows(t, actual, "SELECT started_at FROM runtime_stop_intents ORDER BY started_at"))
		})
	}
}
