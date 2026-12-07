// Source: docklet-next/docs/design/images-updates.md
// Revision: 8a0cee3e7059c6fa3fd5981ace68a7380a5e107b
// Retrieved: 2026-12-07
// License: Apache-2.0
// Deviations: Original proof that a verified stack update acknowledges its installed update checks.

package project

import (
	"strings"
	"testing"
	"time"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const lifecycleServiceImage = "registry.example.com/app:1.0.0"

// lifecycleServiceUpdateRow stores a stack service check shaped like CheckProjectUpdates writes it.
func lifecycleServiceUpdateRow(t *testing.T, f *lifecycleFixture, projectID, latest string) {
	t.Helper()
	current := lifecycleOldID
	row := imageupdate.ImageUpdateRecord{ID: "project::" + projectID + "::app", ProjectID: projectID, ServiceName: "app", PolicyKey: imageref.UpdatePolicyKey(lifecycleServiceImage, nil), Repository: "registry.example.com/app", Tag: "1.0.0", CurrentVersion: "1.0.0", CheckTime: time.Now().UTC().Add(-time.Minute), Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &current, LatestDigest: &latest, HasUpdate: true, UpdateType: imageupdate.UpdateTypeDigest}
	require.NoError(t, f.db.Save(&row).Error)
}

func lifecycleServiceUpdatePending(t *testing.T, f *lifecycleFixture, projectID string) bool {
	t.Helper()
	var row imageupdate.ImageUpdateRecord
	require.NoError(t, f.db.First(&row, "id = ?", "project::"+projectID+"::app").Error)
	return row.HasUpdate
}

// lifecycleStackSummary projects the stored checks like the stack list does.
func lifecycleStackSummary(t *testing.T, f *lifecycleFixture) bool {
	t.Helper()
	var rows []imageupdate.ImageUpdateRecord
	require.NoError(t, f.db.Where("project_id = ?", f.project.ID).Find(&rows).Error)
	info := BuildConfiguredUpdateInfo(f.project.ID, []compose.ServiceConfig{{Name: "app", Image: lifecycleServiceImage}}, nil, rows)
	require.Contains(t, info.ServiceUpdates, "app")
	require.NotNil(t, info.ServiceUpdates["app"].UpdateInfo)
	require.Equal(t, info.HasUpdate, info.ServiceUpdates["app"].UpdateInfo.HasUpdate)
	return info.HasUpdate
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
			lifecycleServiceUpdateRow(t, f, f.project.ID, latest)
			require.True(t, lifecycleStackSummary(t, f))
			updated := f.wait(f.admit(f.intent("rebuild")))
			require.Equal(t, activityDTO.StatusSuccess, updated.Status)
			require.True(t, updated.ImageLifecycle.Verified)
			require.Equal(t, scenario == "newer-candidate", lifecycleServiceUpdatePending(t, f, f.project.ID))
			require.Equal(t, scenario == "newer-candidate", lifecycleStackSummary(t, f))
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
	lifecycleServiceUpdateRow(t, f, f.project.ID, lifecycleOldID)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	restore, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: points[0].ID, ExpectedRevision: current.SavedRevision})
	require.NoError(t, err)
	restored := f.wait(f.admit(restore))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status)
	require.True(t, restored.ImageLifecycle.Verified)
	require.True(t, lifecycleServiceUpdatePending(t, f, f.project.ID))
}

// Another stack on the same tag still runs the old image, so its check stays.
func TestLifecycleVerifiedUpdateKeepsOtherStackCheck(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	lifecycleServiceUpdateRow(t, f, f.project.ID, lifecycleNewID)
	lifecycleServiceUpdateRow(t, f, "other-stack", lifecycleNewID)
	updated := f.wait(f.admit(f.intent("rebuild")))
	require.Equal(t, activityDTO.StatusSuccess, updated.Status)
	require.True(t, updated.ImageLifecycle.Verified)
	require.False(t, lifecycleServiceUpdatePending(t, f, f.project.ID))
	require.True(t, lifecycleServiceUpdatePending(t, f, "other-stack"))
}

// onAcknowledgementRead runs once right after the acknowledgement reads this
// stack's service checks, on the reader's own connection or transaction.
func onAcknowledgementRead(t *testing.T, f *lifecycleFixture, hook func(*gorm.DB)) *bool {
	t.Helper()
	fired := new(bool)
	require.NoError(t, f.db.Callback().Query().After("gorm:query").Register("test:acknowledgement-read", func(d *gorm.DB) {
		sql := d.Statement.SQL.String()
		if *fired || d.Statement.Table != "image_updates" || !strings.Contains(sql, "id IN") || !strings.Contains(sql, "project_id") {
			return
		}
		*fired = true
		hook(d.Session(&gorm.Session{NewDB: true}))
	}))
	return fired
}

// A stack check that observed the old container and saves its pending row while
// the acknowledgement runs must not leave the installed update pending.
func TestLifecycleAcknowledgementClearsCheckSavedMeanwhile(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	lifecycleServiceUpdateRow(t, f, f.project.ID, lifecycleNewID)
	fired := onAcknowledgementRead(t, f, func(tx *gorm.DB) {
		require.NoError(t, tx.Model(&imageupdate.ImageUpdateRecord{}).Where("id = ?", "project::"+f.project.ID+"::app").Update("check_time", time.Now().UTC()).Error)
	})
	updated := f.wait(f.admit(f.intent("rebuild")))
	require.Equal(t, activityDTO.StatusSuccess, updated.Status)
	require.True(t, updated.ImageLifecycle.Verified)
	require.True(t, *fired)
	require.False(t, lifecycleServiceUpdatePending(t, f, f.project.ID))
	require.False(t, lifecycleStackSummary(t, f))
}

// Another pull may move the tag after verification; only the image the stack
// runs acknowledges a check, never what the tag names now.
func TestLifecycleAcknowledgementIgnoresMovedTag(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	moved := "sha256:" + strings.Repeat("f1", 32)
	lifecycleServiceUpdateRow(t, f, f.project.ID, moved)
	fired := onAcknowledgementRead(t, f, func(*gorm.DB) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.tags[moved] = moved
		f.tags[lifecycleServiceImage] = moved
	})
	updated := f.wait(f.admit(f.intent("rebuild")))
	require.Equal(t, activityDTO.StatusSuccess, updated.Status)
	require.True(t, updated.ImageLifecycle.Verified)
	require.True(t, *fired)
	require.True(t, lifecycleServiceUpdatePending(t, f, f.project.ID))
}
