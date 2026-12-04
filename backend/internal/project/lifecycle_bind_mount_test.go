// Source: docklet-next/docs/design/images-updates.md
// Revision: 7dc570cce82758446a1e944ed1a6b692bc1b5379
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original bind-mount stack update, restore and recovery regression tests.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	compose "github.com/compose-spec/compose-go/v2/types"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/internal/stability/stabilitytest"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

// A short bind mount loads with create_host_path=true, which compose-go omits
// from JSON; a stored or copied model then reads back as false.
const lifecycleBindMount = lifecycleOriginal + "    volumes:\n      - ./data:/data\n"

func TestLifecycleBindMountStackUpdatesAndRestores(t *testing.T) {
	for _, kind := range []string{"version", "rebuild"} {
		t.Run(kind, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(lifecycleBindMount), 0600))
			require.NoError(t, os.Mkdir(filepath.Join(f.project.Path, "data"), 0700))
			f.establishBaseline()
			updated := f.wait(f.admit(f.intent(kind)))
			require.NotNil(t, updated.ImageLifecycle)
			require.Equal(t, "", updated.ImageLifecycle.Code)
			require.Equal(t, activityDTO.StatusSuccess, updated.Status)
			require.True(t, updated.ImageLifecycle.Verified)

			points := lifecyclePoints(t, f)
			require.Len(t, points, 1)
			saved, err := life.Open(points[0].Payload)
			require.NoError(t, err)
			require.Equal(t, points[0].Revision, life.Hash(saved), "an opened point hashes like its stored revision, as recovery checks")

			_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
			require.NoError(t, err)
			restore, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: points[0].ID, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
			require.NoError(t, err)
			restored := f.wait(f.admit(restore))
			require.Equal(t, "", restored.ImageLifecycle.Code)
			require.Equal(t, activityDTO.StatusSuccess, restored.Status)
			require.Equal(t, lifecycleBindMount, lifecycleFile(t, f, "compose.yaml"))
		})
	}
}

func TestObservedBindMountStackRecoveryRestoresOwnPoint(t *testing.T) {
	f := newLifecycleFixture(t)
	f.service.UseObservationClock(&stackTestClock{Clock: stabilitytest.NewClock()})
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(lifecycleBindMount), 0600))
	require.NoError(t, os.Mkdir(filepath.Join(f.project.Path, "data"), 0700))
	f.establishBaseline()
	f.up = func(context.Context, *compose.Project) error {
		if f.deploys == 1 {
			return errors.New("synthetic deploy failure")
		}
		return nil
	}
	out := f.wait(f.admit(observedStackIntent(t, f, "scheduled", "rebuild")))
	requireStackRecovery(t, out, "restored", "")
	require.Equal(t, 2, f.deploys)
}
