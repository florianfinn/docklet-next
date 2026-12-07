// Source: docklet-next/docs/design/images-updates.md
// Revision: 8a0cee3e7059c6fa3fd5981ace68a7380a5e107b
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original proof that a verified stack update acknowledges its installed update checks.

package project

import (
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func lifecycleServiceUpdateRow(t *testing.T, f *lifecycleFixture, latest string) imageupdate.ImageUpdateRecord {
	t.Helper()
	current := lifecycleOldID
	row := imageupdate.ImageUpdateRecord{ID: "project::" + f.project.ID + "::app", ProjectID: f.project.ID, ServiceName: "app", Repository: "registry.example.com/app", Tag: "1.0.0", CheckTime: time.Now().UTC().Add(-time.Minute), Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &current, LatestDigest: &latest, HasUpdate: true, UpdateType: imageupdate.UpdateTypeDigest}
	require.NoError(t, f.db.Save(&row).Error)
	return row
}

func lifecycleServiceUpdatePending(t *testing.T, f *lifecycleFixture) bool {
	t.Helper()
	var row imageupdate.ImageUpdateRecord
	require.NoError(t, f.db.First(&row, "id = ?", "project::"+f.project.ID+"::app").Error)
	return row.HasUpdate
}

// A verified stack update acknowledges the service's stored update check for the
// installed candidate before the run settles, so the terminal refresh reads it.
func TestLifecycleVerifiedUpdateAcknowledgesServiceUpdateCheck(t *testing.T) {
	for _, scenario := range []string{"installed", "newer-candidate"} {
		t.Run(scenario, func(t *testing.T) {
			f := newLifecycleFixture(t)
			f.establishBaseline()
			latest := lifecycleNewID
			if scenario == "newer-candidate" {
				latest = "sha256:" + "f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0"
			}
			lifecycleServiceUpdateRow(t, f, latest)
			updated := f.wait(f.admit(f.intent("rebuild")))
			require.Equal(t, activityDTO.StatusSuccess, updated.Status)
			require.True(t, updated.ImageLifecycle.Verified)
			require.Equal(t, scenario == "newer-candidate", lifecycleServiceUpdatePending(t, f))
		})
	}
}

// A restore installs no update candidate and leaves stored update checks alone.
func TestLifecycleRestoreKeepsServiceUpdateCheck(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	updated := f.wait(f.admit(f.intent("rebuild")))
	require.Equal(t, activityDTO.StatusSuccess, updated.Status)
	points := lifecyclePoints(t, f)
	require.Len(t, points, 1)
	// The restored tag resolves to this preview's candidate, so only the kind guard keeps it.
	lifecycleServiceUpdateRow(t, f, lifecycleOldID)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	restore, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: points[0].ID, ExpectedRevision: current.SavedRevision})
	require.NoError(t, err)
	restored := f.wait(f.admit(restore))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status)
	require.True(t, restored.ImageLifecycle.Verified)
	require.True(t, lifecycleServiceUpdatePending(t, f))
}
