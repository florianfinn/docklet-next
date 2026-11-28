// Source: docklet-next/docs/design/runtime-history.md
// Revision: 5eaf8dc68982b3a1ca96dc3ba25e27d1e6ec18e4
// Retrieved: 2026-11-28
// License: Apache-2.0
// Deviations: Original out-of-order stop and stale cleanup coverage.

package runtimeintent

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/stretchr/testify/require"
)

func TestStopIntentNewestWinsAndCleanupKeepsNewerRow(t *testing.T) {
	db, err := database.Initialize(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "intents.db")), database.MigrationOptions{})
	require.NoError(t, err)
	defer db.Close()
	older := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	newer := older.Add(time.Minute)
	// A stop listed before a restart finishes after a newer acknowledgement of that restart.
	require.NoError(t, Record(t.Context(), db, []Row{{ContainerID: "app", ContainerName: "example-app"}}, newer))
	require.NoError(t, Record(t.Context(), db, []Row{{ContainerID: "app", ContainerName: "example-app"}, {ContainerID: "web"}}, older))
	var rows []Row
	require.NoError(t, db.Order("container_id").Find(&rows).Error)
	require.Len(t, rows, 2)
	require.True(t, rows[0].RecordedAt.Equal(newer), rows[0].RecordedAt)
	require.True(t, rows[1].RecordedAt.Equal(older), rows[1].RecordedAt)
	// Cleanup that read the older row leaves a newer one in place and removes an unchanged one.
	require.NoError(t, Retire(t.Context(), db, Row{ContainerID: "app", RecordedAt: older}))
	require.NoError(t, Retire(t.Context(), db, rows[1]))
	rows = nil
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "app", rows[0].ContainerID)
}
