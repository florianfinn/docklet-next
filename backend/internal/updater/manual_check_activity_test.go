// Source: docklet-next/docs/design/runtime-control.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the activity of a slow manual update check.

package updater

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	dto "github.com/florianfinn/docklet-next/types/activity"
)

func TestSlowManualCheckKeepsItsActivityAndCanBeCancelled(t *testing.T) {
	db, err := database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	activities := activity.NewActivityService(db, nil)
	s := &UpdaterService{}
	s.deps.Activity = activities
	status := func() dto.Status {
		var row activity.Activity
		require.NoError(t, db.Order("created_at DESC").Take(&row).Error)
		return row.Status
	}

	_, complete := s.manualCheckActivity(t.Context(), "0", "shop", "project", "check_project_update")
	require.NoError(t, db.Model(&activity.Activity{}).Where("1 = 1").Update("started_at", time.Now().Add(-time.Hour)).Error)
	_, err = activities.FailAbandonedActivities(t.Context())
	require.NoError(t, err)
	require.Equal(t, dto.StatusRunning, status())
	complete(nil)
	require.Equal(t, dto.StatusSuccess, status())
	require.NoError(t, db.Where("1 = 1").Delete(&activity.Activity{}).Error)

	ctx, complete := s.manualCheckActivity(t.Context(), "0", "shop", "project", "check_project_update")
	var row activity.Activity
	require.NoError(t, db.Take(&row).Error)
	require.True(t, activities.RequestCancel(row.ID))
	require.Error(t, ctx.Err(), "the check itself stops")
	complete(errors.Join(errors.New("registry read"), ctx.Err()))
	require.Equal(t, dto.StatusCancelled, status())
}
