// Source: docklet-next/docs/design/images-updates.md
// Revision: 8a0cee3e7059c6fa3fd5981ace68a7380a5e107b
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original proof that a stack check started before an installed update keeps the newer acknowledgement.

package updater

import (
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/stretchr/testify/require"
)

func TestSaveProjectUpdateRecordsKeepsNewerStoredRow(t *testing.T) {
	db := setupProjectTestDBInternal(t)
	started := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	acknowledged := started.Add(time.Minute)
	require.NoError(t, db.Create(&[]imageupdate.ImageUpdateRecord{
		{ID: "project::stack::app", ProjectID: "stack", ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", CheckTime: acknowledged, UpdateType: imageupdate.UpdateTypeDigest},
		{ID: "project::stack::db", ProjectID: "stack", ServiceName: "db", Repository: "registry.example.com/db", Tag: "16", CheckTime: started.Add(-time.Hour), HasUpdate: true},
		{ID: "project::stack::gone", ProjectID: "stack", ServiceName: "gone", Repository: "registry.example.com/gone", Tag: "1", CheckTime: acknowledged},
		{ID: "project::other::app", ProjectID: "other", ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", CheckTime: started, HasUpdate: true},
	}).Error)
	// The check observed the old workload before the update was acknowledged.
	effective, err := saveProjectUpdateRecordsInternal(db.DB, "stack", []imageupdate.ImageUpdateRecord{
		{ID: "project::stack::app", ProjectID: "stack", ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", CheckTime: started, HasUpdate: true, UpdateType: imageupdate.UpdateTypeDigest},
		{ID: "project::stack::db", ProjectID: "stack", ServiceName: "db", Repository: "registry.example.com/db", Tag: "16", CheckTime: started},
	})
	require.NoError(t, err)
	require.Len(t, effective, 2)
	var rows []imageupdate.ImageUpdateRecord
	require.NoError(t, db.Order("id").Find(&rows).Error)
	byID := map[string]imageupdate.ImageUpdateRecord{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	require.Len(t, byID, 3, "the removed service's row is deleted")
	require.False(t, byID["project::stack::app"].HasUpdate, "the newer acknowledgement wins")
	require.True(t, byID["project::stack::app"].CheckTime.Equal(acknowledged))
	require.False(t, byID["project::stack::db"].HasUpdate, "an older stored row is replaced")
	require.True(t, byID["project::other::app"].HasUpdate, "other projects are untouched")
	for _, record := range effective {
		require.False(t, record.HasUpdate)
	}
}
