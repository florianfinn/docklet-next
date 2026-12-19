// Source: docklet-next/issues/825
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Typed drift admission and cancellation regression tests.

package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func TestImageDriftCancellation(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		f := driftFixture(t)
		model, _, err := f.service.loadComposeProjectForProject(t.Context(), f.project, nil)
		require.NoError(t, err)
		var ctx context.Context
		var cancel context.CancelFunc
		if deadline {
			ctx, cancel = context.WithDeadline(t.Context(), time.Unix(1, 0))
		} else {
			ctx, cancel = context.WithCancel(t.Context())
		}
		cancel()
		_, err = f.service.imageDrift(ctx, f.project, model)
		if deadline {
			require.ErrorIs(t, err, context.DeadlineExceeded)
		} else {
			require.ErrorIs(t, err, context.Canceled)
		}
	}
}

func TestImageDriftTypedGuardErrors(t *testing.T) {
	// The selection scope is the guard's own step: its raw error becomes a typed refusal.
	f := driftFixture(t)
	model, _, err := f.service.loadComposeProjectForProject(t.Context(), f.project, nil)
	require.NoError(t, err)
	_, err = f.service.imageDriftAcceptedScope(t.Context(), model, []string{"missing-service"})
	require.Error(t, err)
	lifecycleCode(t, err, "update.invalid-target")
}

// Project and Compose prerequisite errors reach Deploy, Redeploy and source
// edits unchanged: a broken Compose file is not an update-support refusal.
func TestImageDriftGuardKeepsPrerequisiteErrors(t *testing.T) {
	for _, name := range []string{"missing", "archived", "model", "profile"} {
		t.Run(name, func(t *testing.T) {
			f := driftFixture(t)
			id := f.project.ID
			var selection []string
			var want error
			switch name {
			case "missing":
				id = "missing-project"
				_, want = f.service.getMutableProject(t.Context(), id)
			case "archived":
				require.NoError(t, f.db.Model(&Project{}).Where("id = ?", id).Update("is_archived", true).Error)
				_, want = f.service.getMutableProject(t.Context(), id)
			case "model":
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services: [invalid"), 0600))
				_, _, want = f.service.loadComposeProjectForProject(t.Context(), f.project, nil)
			case "profile":
				selection = []string{"missing-service"}
				_, _, want = f.service.loadComposeProjectForProject(t.Context(), f.project, nil, selection...)
			}
			require.Error(t, want)
			got := f.service.requireImageDriftAccepted(t.Context(), id, selection, nil, "")
			require.Error(t, got)
			require.Equal(t, want.Error(), got.Error())
			if name == "archived" {
				require.ErrorIs(t, got, common.ErrProjectArchived)
			}
		})
	}
}

// A lifecycle update of a service whose ordinary dependency drifted is refused
// with the drift code before the baseline gate, which would refuse it anyway
// with a less specific code (#825 item 1, decision K-8).
func TestLifecycleUpdateRefusesDriftedDependency(t *testing.T) {
	f := driftFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(driftSource+"  sibling:\n    image: registry.example.com/side:1\n    depends_on: [app]\n"), 0600))
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	_, err = f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, Services: []string{"sibling"}})
	lifecycleCode(t, err, "compose.image-drift")
	require.Zero(t, f.deploys)
}
