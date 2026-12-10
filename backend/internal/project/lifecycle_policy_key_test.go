// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original proof that an acknowledged stack update row takes the deployed definition's policy key (#825).

package project

import (
	"testing"
	"time"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/updater/labels"
)

func patternTagLabels(tc patternTagCase) map[string]string {
	out := map[string]string{labels.LabelUpdateStrategy: "tag"}
	if tc.Pattern != "" {
		out[labels.LabelUpdateTagPattern] = tc.Pattern
	}
	return out
}

func storedAppRow(t *testing.T, f *lifecycleFixture) imageupdate.ImageUpdateRecord {
	t.Helper()
	var row imageupdate.ImageUpdateRecord
	require.NoError(t, f.db.First(&row, "id = ?", "project::"+f.project.ID+"::app").Error)
	return row
}

// versionUpdated runs a verified version update from oldRef to newRef with a
// stored check of the old definition whose candidate is the installed image.
func versionUpdated(t *testing.T, tc patternTagCase) (*lifecycleFixture, string, string) {
	t.Helper()
	f, oldRef, newRef, _, _ := newPatternTagStack(t, tc)
	current := f.establishBaseline()
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, Services: []string{"app"}})
	require.NoError(t, err)
	require.Len(t, intent.Selections, 1)
	require.Equal(t, "version", intent.Selections[0].Kind)
	expected := intent.Selections[0].ImageID
	f.onPull = func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for ref, id := range f.tags {
			if id == lifecycleNewID {
				f.tags[ref] = expected
			}
		}
		f.tags[expected] = expected
	}
	old := lifecycleOldID
	row := imageupdate.ImageUpdateRecord{ID: "project::" + f.project.ID + "::app", ProjectID: f.project.ID, ServiceName: "app", PolicyKey: imageref.UpdatePolicyKey(oldRef, patternTagLabels(tc)), Repository: "registry.example.com/app", Tag: tc.CurrentTag, CurrentVersion: tc.CurrentTag, LatestVersion: new(tc.NextTag), CheckTime: time.Now().UTC().Add(-time.Minute), Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: &old, LatestDigest: &expected, HasUpdate: true, UpdateType: "tag"}
	require.NoError(t, f.db.Save(&row).Error)
	out := f.wait(f.admit(intent))
	require.Equal(t, activityDTO.StatusSuccess, out.Status, out.Error)
	require.True(t, out.ImageLifecycle.Verified)
	return f, oldRef, newRef
}

// After a verified version update the acknowledged row carries the new
// definition's key, so the stack reads current without another check (#825 item 19).
func TestLifecycleVersionUpdateAcknowledgesNewPolicyKey(t *testing.T) {
	for _, tc := range patternTagCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			f, oldRef, newRef := versionUpdated(t, tc)
			lbl := patternTagLabels(tc)
			row := storedAppRow(t, f)
			require.False(t, row.HasUpdate)
			require.Equal(t, imageref.UpdatePolicyKey(newRef, lbl), row.PolicyKey)
			require.NotEqual(t, imageref.UpdatePolicyKey(oldRef, lbl), row.PolicyKey, "the case changes the key")
			info := BuildConfiguredUpdateInfo(f.project.ID, []compose.ServiceConfig{{Name: "app", Image: newRef, Labels: lbl}}, nil, []imageupdate.ImageUpdateRecord{row})
			require.NotNil(t, info.ServiceUpdates["app"].UpdateInfo, "the summary reads the acknowledged row, not unknown")
			// The web matches the row by its reference; it names the installed tag.
			require.Equal(t, newRef, info.ServiceUpdates["app"].UpdateInfo.ImageRef)
			require.False(t, info.HasUpdate)
		})
	}
}

// A digest update under the same tag keeps the key it already had.
func TestLifecycleDigestUpdateKeepsPolicyKey(t *testing.T) {
	f := newLifecycleFixture(t)
	f.establishBaseline()
	lifecycleServiceUpdateRow(t, f, f.project.ID, lifecycleNewID)
	require.True(t, f.wait(f.admit(f.intent("rebuild"))).ImageLifecycle.Verified)
	row := storedAppRow(t, f)
	require.False(t, row.HasUpdate)
	require.Equal(t, imageref.UpdatePolicyKey(lifecycleServiceImage, nil), row.PolicyKey)
	require.False(t, lifecycleStackSummary(t, f))
}

// A verified restore stamps but never acknowledges: a row whose candidate is
// the restored image keeps its key and its update.
func TestLifecycleRestoreKeepsPolicyKey(t *testing.T) {
	tc := patternTagCases(t)[0]
	f, _, _ := versionUpdated(t, tc)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	points := lifecyclePoints(t, f)
	require.NotEmpty(t, points)
	old, saved := lifecycleOldID, "example-saved-key"
	row := storedAppRow(t, f)
	row.PolicyKey, row.LatestDigest, row.HasUpdate = saved, &old, true
	require.NoError(t, f.db.Save(&row).Error)
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, PointID: points[0].ID, ReplaceConfiguration: true})
	require.NoError(t, err)
	restored := f.wait(f.admit(intent))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status, restored.Error)
	require.True(t, restored.ImageLifecycle.Verified)
	f.mu.Lock()
	running := f.workloads["app"].ImageID
	f.mu.Unlock()
	require.Equal(t, lifecycleOldID, running, "the restore runs the candidate of the row")
	after := storedAppRow(t, f)
	require.Equal(t, saved, after.PolicyKey)
	require.True(t, after.HasUpdate)
}
