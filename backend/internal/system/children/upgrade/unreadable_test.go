// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 unreadable Compose input refusal across the remote self-update path.

package upgrade

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	core "github.com/florianfinn/docklet-next/backend/internal/selfupdate"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/system"
	"github.com/stretchr/testify/require"
)

// runUnreadableComposeHelper runs the real helper against a supported layout whose
// compose file the process cannot read.
func runUnreadableComposeHelper(t *testing.T, data string, op core.Operation) {
	t.Helper()
	root := t.TempDir()
	service, variable := "hub", "HUB_IMAGE"
	if op.Role == "agent" {
		service, variable = "agent", "DOCKLET_AGENT_IMAGE"
	}
	current := repository(op.Role) + ":1.0.0"
	env, compose := filepath.Join(root, ".env"), filepath.Join(root, "compose.yaml")
	require.NoError(t, os.WriteFile(env, []byte(variable+"="+current+"\n"), 0o640))
	require.NoError(t, os.WriteFile(compose, fmt.Appendf(nil, "services:\n  %s:\n    image: ${%s}\n", service, variable), 0))
	t.Cleanup(func() { _ = os.Chmod(compose, 0o640) })
	replay := core.Replay{Project: "example", Service: service, WorkingDir: root, ConfigFiles: []string{compose}, EnvFile: env, Variable: variable, CurrentReference: current}
	request := core.Request{OpID: op.OpID, Role: op.Role, OldContainerID: op.OldContainerID, Replay: replay, TargetReference: op.TargetRef, TargetVersion: op.TargetVersion, Deadline: op.Deadline, AppUID: os.Geteuid(), AppGID: os.Getegid()}
	path := core.RequestPath(data, op.OpID)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, core.WriteJSON(path, request))
	err := (core.Helper{}).Run(t.Context(), data, op.OpID)
	require.True(t, core.HasCode(err, core.CodeFileUnreadable), "%v", err)
	require.NoFileExists(t, env+".docklet-previous."+op.OpID)
}

// BE1.7: an agent operation refused with update.self-file-unreadable keeps the
// code in the fleet target and the settled run over Direct and Edge.
func TestRemoteUnreadableRefusalReachesFleetTargetAndActivity(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode 000 is readable by root")
	}
	updateStamp(t)
	for _, edge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[edge], func(t *testing.T) {
			f := newUpdateTransport(t, edge)
			configureUpdateFeed(t, f)
			f.currentContract.Store(true)
			f.hub.Stop()
			hub := restartHub(t, f, true)
			_, err := hub.StartFleet(t.Context(), dto.FleetUpdateRequest{TargetVersion: "1.0.1"}, "operator", "operator")
			require.NoError(t, err)
			select {
			case <-f.daemon.created:
			case <-time.After(10 * time.Second):
				t.Fatal("agent helper was not started")
			}
			hub.Stop()
			f.agent.Stop()
			op, err := f.agent.store.Read(t.Context())
			require.NoError(t, err)
			require.NotNil(t, op)
			runUnreadableComposeHelper(t, f.agent.data, *op)
			done, err := f.agent.observer().Advance(t.Context())
			require.NoError(t, err)
			require.True(t, done)
			settled, err := f.agent.store.Read(t.Context())
			require.NoError(t, err)
			require.False(t, settled.RefusedHubLayout(settled.OldContainerID), "the refusal is not remembered")

			hub = restartHub(t, f, true)
			require.Eventually(t, func() bool { return readPlan(t, hub).Phase == "settled" }, 10*time.Second, 50*time.Millisecond)
			hub.Stop()
			projected, err := hub.FleetStatus(t.Context())
			require.NoError(t, err)
			require.Len(t, projected.Agents, 1)
			target := projected.Agents[0]
			require.Equal(t, "failed-pre-effect", target.Outcome)
			require.Equal(t, core.CodeFileUnreadable, target.Code)
			var run activity.Activity
			require.NoError(t, f.db.First(&run, "id=?", target.RunID).Error)
			require.Equal(t, activityDTO.StatusFailed, run.Status)
			require.Equal(t, core.CodeFileUnreadable, run.MessageCode)
		})
	}
}
