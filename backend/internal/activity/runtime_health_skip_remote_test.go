// Source: docklet-next/issues/765
// Revision: 7f2b85eccf3c79af1fa8795a456e7497628c36bb
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original Direct/Edge SDK settlement consumer proofs.
package activity_test

import (
	"github.com/google/uuid"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
)

func TestRuntimeHealthSkipDirectEdgeSettlement(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge], func(t *testing.T) {
			f := newRemoteIntegration(t, isEdge)
			f.agent.project("example-project", "example-project", deployProgressCompose)
			f.agent.http.setLabels(deployProgressLabels())
			entered := make(chan struct{})
			startEntered, startRelease := make(chan struct{}), make(chan struct{})
			var startOnce sync.Once
			releaseStart := func() { startOnce.Do(func() { close(startRelease) }) }
			defer releaseStart()
			var once sync.Once
			f.agent.http.mu.Lock()
			f.agent.http.onCall = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start") {
					close(startEntered)
					select {
					case <-startRelease:
					case <-r.Context().Done():
					}
					return false
				}
				if !strings.HasSuffix(r.URL.Path, "/json") || strings.HasSuffix(r.URL.Path, "/containers/json") {
					return false
				}
				var rows []activity.Activity
				if f.agent.db.Where("status = ?", "running").Find(&rows).Error != nil {
					return false
				}
				for _, row := range rows {
					if row.Metadata["healthWait"] != nil {
						once.Do(func() { close(entered) })
						<-r.Context().Done()
						return true
					}
				}
				return false
			}
			f.agent.http.mu.Unlock()
			c := f.command(activity.RuntimeDeployProject, activity.RuntimeTarget{Kind: "stack", ID: "example-project"})
			c.Options.Deploy = &projecttypes.DeployOptions{PullPolicy: "never"}
			admitted, err := f.hub.Admit(t.Context(), c)
			require.NoError(t, err)
			ref := activity.RuntimeRunReference{Store: f.store, RunID: admitted.ActivityID}
			t.Cleanup(func() { _, _ = f.control.Cancel(t.Context(), ref, c.Actor); _, _ = f.agent.waitLocal(ref.RunID) })
			_, err = f.control.Start(t.Context(), ref, c.Options)
			require.NoError(t, err)
			require.NoError(t, f.control.WaitDispatch(t.Context(), ref.RunID))
			select {
			case <-startEntered:
			case <-time.After(10 * time.Second):
				t.Fatal("Start barrier not reached")
			}
			before, err := f.control.SkipHealthWait(t.Context(), ref)
			require.NoError(t, err)
			require.Equal(t, "not-waiting", before.Reason)
			releaseStart()
			select {
			case <-entered:
			case <-time.After(10 * time.Second):
				t.Fatal("eligibility barrier not reached")
			}
			answer, err := f.control.SkipHealthWait(t.Context(), ref)
			require.NoError(t, err)
			require.Equal(t, "accepted", answer.Result)
			settled, err := f.agent.waitLocal(ref.RunID)
			require.NoError(t, err)
			require.Equal(t, activitytypes.StatusSuccess, settled.Status)
			_, err = f.control.Refresh(t.Context(), ref)
			require.NoError(t, err)
			detail, err := f.hub.GetRuntimeHubDetail(t.Context(), ref)
			require.NoError(t, err)
			require.Equal(t, activitytypes.StatusSuccess, detail.Activity.Status)
			require.NotContains(t, detail.Activity.Metadata, "healthWait")
			require.Equal(t, "skipped", deployServiceRow(t, detail.Activity.Metadata, "app")["health"])
			var warnings []activitytypes.Message
			for _, m := range detail.Messages {
				if m.Code == "deploy.health-wait-skipped" {
					warnings = append(warnings, m)
				}
			}
			require.Len(t, warnings, 1)
			require.Equal(t, activitytypes.MessageLevelWarning, warnings[0].Level)
			require.NotEmpty(t, warnings[0].Payload["awaitingVerification"])
			answer, err = f.control.SkipHealthWait(t.Context(), ref)
			require.NoError(t, err)
			require.Equal(t, "accepted", answer.Result)
			calls := f.skipCalls.Load()
			require.NoError(t, f.control.Startup(t.Context()))
			require.Equal(t, calls, f.skipCalls.Load(), "startup must not replay a skip")
			restarted, err := f.hub.GetRuntimeHubDetail(t.Context(), ref)
			require.NoError(t, err)
			found := false
			for _, m := range restarted.Messages {
				if m.Code == "deploy.health-wait-skipped" {
					found = true
					require.Equal(t, activitytypes.MessageLevelWarning, m.Level)
				}
			}
			require.True(t, found, "startup retains the terminal warning")
		})
	}
}

func TestRuntimeHealthSkipOldConnection(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge], func(t *testing.T) {
			f := newRemoteIntegration(t, isEdge)
			id := activitytypes.RuntimeRunIdentity{RuntimeExecutorIdentity: activitytypes.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration}, RunID: uuid.NewString(), RequestDigest: strings.Repeat("a", 64)}
			for _, version := range []int64{29, 0} {
				f.admittedContract.Store(version)
				answer, err := f.sender.SkipHealthWait(t.Context(), id)
				require.NoError(t, err)
				require.Zero(t, f.skipCalls.Load())
				require.Equal(t, "unsupported-agent", answer.Reason)
			}
		})
	}
}
