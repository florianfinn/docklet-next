// Source: docklet-next/issues/844
// Revision: 4085e2fc9bea02a0bf98188b63b37a79547579d1
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original env lifecycle effect, inode, restore and revision fence proofs.

package project

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"testing"

	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func TestEnvLifecycleUpdateRestore(t *testing.T) {
	f, _ := envSnapshot(t, "", "# keep\r\nTAG='1.0.0'\r\n", "registry.example.com/app:${TAG}", "true")
	f.establishBaseline()
	before, err := os.Stat(filepath.Join(f.project.Path, ".env"))
	require.NoError(t, err)
	result := f.wait(f.admit(f.intent("version")))
	require.Equal(t, activityDTO.StatusSuccess, result.Status)
	require.Equal(t, "# keep\r\nTAG='1.1.0'\r\n", lifecycleFile(t, f, ".env"))
	after, err := os.Stat(filepath.Join(f.project.Path, ".env"))
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after))
	require.Equal(t, before.Mode(), after.Mode())
	points := lifecyclePoints(t, f)
	require.Len(t, points, 1)
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: points[0].ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	restored := f.wait(f.admit(intent))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status)
	require.Equal(t, "# keep\r\nTAG='1.0.0'\r\n", lifecycleFile(t, f, ".env"))
}
func TestEnvLifecycleRevisionFence(t *testing.T) {
	for _, file := range []string{".env", "compose.yaml"} {
		t.Run(file, func(t *testing.T) {
			f, _ := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
			f.establishBaseline()
			intent := f.intent("version")
			original := lifecycleFile(t, f, file)
			f.onPull = func() {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, file), []byte(original+"# raced\n"), 0600))
			}
			result := f.wait(f.admit(intent))
			require.Equal(t, activityDTO.StatusFailed, result.Status)
			require.Equal(t, "update.target-changed", result.ImageLifecycle.Code)
			require.Equal(t, original+"# raced\n", lifecycleFile(t, f, file))
			require.Zero(t, f.deploys)
			_, moved := f.tags["registry.example.com/app:1.1.0"]
			require.False(t, moved)
		})
	}
}

// Persist the exact crash boundary without allowing a worker to settle the receipt.
func TestEnvCrashBoundaryStartupAndDeliberateRestore(t *testing.T) {
	f, _ := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
	current := f.establishBaseline()
	intent := f.intent("version")
	dormant := activity.NewRuntimeService(f.activity, activity.RuntimeResolverFunc(func(_ context.Context, target activity.RuntimeTarget) (activity.RuntimeResolvedTarget, error) {
		return activity.RuntimeResolvedTarget{Target: target}, nil
	}))
	admitted, err := dormant.Admit(t.Context(), activity.RuntimeCommand{Store: f.binding, Key: uuid.NewString(), Actor: user.Actor{ID: "operator", Username: "operator"}, Operation: activity.RuntimeUpdateProject, Target: activity.RuntimeTarget{Kind: "stack", ID: f.project.ID}, Options: activity.RuntimeOptions{Lifecycle: intent}})
	require.NoError(t, err)
	desired, err := lifecycleVersionFiles(current, intent.Selections)
	require.NoError(t, err)
	current.RunID = admitted.ActivityID
	store := f.service.lifecycleStore()
	point, err := store.Prepare(t.Context(), current, admitted.ActivityID, "", "settled")
	require.NoError(t, err)
	require.NoError(t, f.service.lifecyclePinPoint(t.Context(), point, current, desired))
	require.NoError(t, store.Effect(t.Context(), admitted.ActivityID))
	require.NoError(t, f.service.lifecycleWrite(t.Context(), f.project, current, desired, user.Actor{ID: "operator"}))
	restarted := activity.NewRuntimeService(activity.NewActivityService(f.db, f.settings), nil)
	require.NoError(t, restarted.InitializeLocalStartup(t.Context(), f.binding))
	require.NoError(t, f.service.ReconcileImageLifecycle(t.Context()))
	var row activity.RuntimeReceipt
	require.NoError(t, f.db.First(&row, "run_id = ?", admitted.ActivityID).Error)
	require.NotNil(t, row.ExecutorResultCode)
	require.Equal(t, "runtime.interrupted", *row.ExecutorResultCode)
	require.Equal(t, "TAG=1.1.0\n", lifecycleFile(t, f, ".env"))
	require.Zero(t, f.deploys)
	require.Len(t, lifecyclePoints(t, f), 1)
	_, fresh, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	restore, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: point.ID, ExpectedRevision: fresh.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	result := f.wait(f.admit(restore))
	require.Equal(t, activityDTO.StatusSuccess, result.Status)
	require.Equal(t, "TAG=1.0.0\n", lifecycleFile(t, f, ".env"))
	require.Equal(t, "registry.example.com/app:1.0.0", f.workloads["app"].Reference)
}

// Restore and recovery retain the confined writer for stacks without env-write opt-in.
func TestNonOptedRestoreLinkedProjectsPath(t *testing.T) {
	f := newLifecycleFixture(t)
	linked := filepath.Join(t.TempDir(), "projects")
	require.NoError(t, os.Symlink(filepath.Dir(f.project.Path), linked))
	require.NoError(t, f.settings.SetStringSetting(t.Context(), "projectsDirectory", linked))
	f.root = linked
	f.project.Path = filepath.Join(linked, filepath.Base(f.project.Path))
	require.NoError(t, f.db.Model(f.project).Update("path", f.project.Path).Error)
	requireEnvRefusal(t, checkEnvPath(f.project.Path, false), "variable-external")
	f.establishBaseline()
	result := f.wait(f.admit(f.intent("version")))
	require.Equal(t, activityDTO.StatusSuccess, result.Status, "%+v", result.ImageLifecycle)
	points := lifecyclePoints(t, f)
	require.Len(t, points, 1)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("OTHER=changed\n"), 0600))
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: points[0].ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	restored := f.wait(f.admit(intent))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status, "%+v", restored.ImageLifecycle)
	require.NotContains(t, lifecycleFile(t, f, ".env"), "OTHER=changed")
}
