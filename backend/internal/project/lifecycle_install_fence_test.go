// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original proof that verified stack lifecycles stamp their running images against older stack checks (#803).

package project

import (
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

// staleServiceCheck is a stack check row that observed the old image A with candidate B.
func staleServiceCheck(f *lifecycleFixture) imageupdate.ImageUpdateRecord {
	current, latest := lifecycleOldID, lifecycleNewID
	return imageupdate.ImageUpdateRecord{ID: "project::" + f.project.ID + "::app", ProjectID: f.project.ID, ServiceName: "app", PolicyKey: imageref.UpdatePolicyKey(lifecycleServiceImage, nil), Repository: "registry.example.com/app", Tag: "1.0.0", CurrentVersion: "1.0.0", CheckTime: time.Now().UTC(), Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &current, LatestDigest: &latest, HasUpdate: true, UpdateType: imageupdate.UpdateTypeDigest}
}

// A check that observed A before a verified update saves after it (#803): the
// acknowledgement stays and the stack list offers no update.
func TestLifecycleStaleCheckSavedAfterVerifiedUpdate(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	lifecycleServiceUpdateRow(t, f, f.project.ID, lifecycleNewID)
	fence := f.updates.ProjectInstallFence(f.project.ID)
	updated := f.wait(f.admit(f.intent("rebuild")))
	require.Equal(t, activityDTO.StatusSuccess, updated.Status)
	require.True(t, updated.ImageLifecycle.Verified)
	require.False(t, lifecycleServiceUpdatePending(t, f, f.project.ID))

	got, err := f.updates.SaveProjectChecks(t.Context(), f.project.ID, fence, []imageupdate.ImageUpdateRecord{staleServiceCheck(f)})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.False(t, got[0].HasUpdate, "the check answer carries the acknowledgement")
	require.False(t, lifecycleServiceUpdatePending(t, f, f.project.ID))
	require.False(t, lifecycleStackSummary(t, f))
}

// A verified restore stamps the image it runs again without acknowledging: a
// check that began before the update and observed that image keeps its
// candidate, and a check that observed the update's image is fenced.
func TestLifecycleRestoreStampsRunningImage(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	fence := f.updates.ProjectInstallFence(f.project.ID)
	require.True(t, f.wait(f.admit(f.intent("rebuild"))).ImageLifecycle.Verified)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	points := lifecyclePoints(t, f)
	require.NotEmpty(t, points)
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, PointID: points[0].ID, ReplaceConfiguration: true})
	require.NoError(t, err)
	restored := f.wait(f.admit(intent))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status)
	require.True(t, restored.ImageLifecycle.Verified)
	f.mu.Lock()
	running := f.workloads["app"].ImageID
	f.mu.Unlock()
	require.Equal(t, lifecycleOldID, running, "the restore runs the earlier image again")

	sawUpdate := staleServiceCheck(f)
	sawUpdate.CurrentDigest = new(lifecycleNewID)
	_, err = f.updates.SaveProjectChecks(t.Context(), f.project.ID, fence, []imageupdate.ImageUpdateRecord{sawUpdate})
	require.NoError(t, err)
	_, err = f.updates.SaveProjectChecks(t.Context(), f.project.ID, fence, []imageupdate.ImageUpdateRecord{staleServiceCheck(f)})
	require.NoError(t, err)
	require.True(t, lifecycleServiceUpdatePending(t, f, f.project.ID), "the restored image A has candidate B again")
	var row imageupdate.ImageUpdateRecord
	require.NoError(t, f.db.First(&row, "id = ?", "project::"+f.project.ID+"::app").Error)
	require.Equal(t, lifecycleOldID, *row.CurrentDigest)
}
