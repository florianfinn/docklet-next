// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the notice of an update that met a restore on an agent.

package activity_test

import (
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/stretchr/testify/require"
)

// A scheduled update on an agent whose volumes stay busy: real adapter, real transport, real notice.
func TestNoticeOfASkippedUpdateNamesTheBusyVolume(t *testing.T) {
	f := newRemoteIntegration(t, false, func(agent *runtimeServicesFixture) {
		agent.adapter.UseVolumes(func([]string) (func(), bool) { return nil, false })
		activity.ShortVolumeWait(agent.adapter)
	})
	target := activity.RuntimeTarget{Kind: "stack", ID: "example-project"}
	f.agent.project(target.ID, target.ID, "name: example_stack\nservices:\n  app:\n    image: registry.example.com/app:1\n")
	command := bindNoticeRemote(t, f, f.command(activity.RuntimeUpdateProject, target), "scheduled")
	admitted, err := f.hub.Admit(t.Context(), command)
	require.NoError(t, err)
	ref := activity.RuntimeRunReference{Store: f.store, RunID: admitted.ActivityID}
	_, err = f.control.Start(t.Context(), ref, command.Options)
	require.NoError(t, err)
	require.NoError(t, f.control.WaitDispatch(t.Context(), ref.RunID))
	snapshot, err := f.control.Wait(t.Context(), ref, nil)
	require.NoError(t, err)
	require.Equal(t, activitytypes.StatusFailed, snapshot.Status)
	require.Equal(t, "runtime.volume-busy", snapshot.ImageLifecycle.Code)
	var rows []notificationoutbox.Row
	require.NoError(t, f.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "runtime.volume-busy", rows[0].Payload["reason"])
}
