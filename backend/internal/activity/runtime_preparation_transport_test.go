// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 Direct and Edge progress reads through the real receiver, tunnel and sender (B1.3 agent, B1.6).

package activity_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func preparationSender(t *testing.T, hub *activationFixture, env string, version int) *activity.RuntimeSender {
	t.Helper()
	var row environment.Environment
	require.NoError(t, hub.services.db.First(&row, "id = ?", env).Error)
	sender, err := activity.NewRuntimeSender(activity.RuntimeRemoteTarget{EnvironmentID: env, Endpoint: row.ApiUrl, Token: *row.AccessToken, Edge: row.IsEdge, AgentContractVersion: version}, hub.env.AgentAccess, &http.Client{Timeout: 30 * time.Second}, hub.registry)
	require.NoError(t, err)
	return sender
}

// The hub forwards the key in Resolve and reads the agent record over the actual
// Direct HTTP receiver and the actual Edge tunnel; a v33 peer gets neither.
func TestPreparationProgressDirectAndEdge(t *testing.T) {
	for _, transport := range []string{"direct", "edge"} {
		t.Run(transport, func(t *testing.T) {
			hub := activationApp(t, false, "")
			agent := activationApp(t, true, uuid.NewString())
			env := activationRemote(t, hub, agent, transport)
			info, err := hub.env.CheckAgentCompatibility(t.Context(), env)
			require.NoError(t, err)
			sender := preparationSender(t, hub, env, info.AgentContractVersion)
			identity, err := sender.Register(t.Context(), activitytypes.RuntimeRegistration{ManagerID: "example-manager", RegistrationID: env})
			require.NoError(t, err)
			activationOperation(agent.services, activity.RuntimeDeployProject)
			target := activity.RuntimeTarget{Kind: "stack", ID: "example-project"}
			lifecycle := &dto.LifecycleRequest{ExpectedRevision: strings.Repeat("a", 64)}

			// A keyed Resolve registers the agent record even when its preflight refuses.
			key := uuid.NewString()
			_, err = sender.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Registration: identity, Target: target, Lifecycle: lifecycle, PreparationKey: key})
			require.Error(t, err, "the fixture stack has no update baseline")
			got, err := sender.Preparation(t.Context(), identity, target.ID, key)
			require.NoError(t, err)
			require.True(t, got.Available, "the agent decoded the key and kept the record")

			// The production hub port reads the same record.
			got, err = hub.http.ReadRemotePreparationForTest(t.Context(), env, identity, target.ID, key)
			require.NoError(t, err)
			require.True(t, got.Available)

			// Rows written on the agent arrive unchanged.
			rowsKey := uuid.NewString()
			handle := agent.receiver.BeginPreparationForTest(t.Context(), rowsKey, identity, target.ID)
			require.NotNil(t, handle)
			handle.Seed([]string{"app", "db", "cache"})
			handle.Report("app", dto.PreparationUpdate)
			handle.Report("db", dto.PreparationFailed)
			got, err = sender.Preparation(t.Context(), identity, target.ID, rowsKey)
			require.NoError(t, err)
			require.Equal(t, []dto.PreparationService{{Name: "app", State: dto.PreparationUpdate}, {Name: "db", State: dto.PreparationFailed}, {Name: "cache", State: dto.PreparationWaiting}}, got.Services)

			// B1.3 (agent): another target or registration reads the absent shape.
			for _, swap := range []func(activitytypes.RuntimeExecutorIdentity, string) (activitytypes.RuntimeExecutorIdentity, string){
				func(id activitytypes.RuntimeExecutorIdentity, _ string) (activitytypes.RuntimeExecutorIdentity, string) {
					return id, "other-project"
				},
				func(id activitytypes.RuntimeExecutorIdentity, target string) (activitytypes.RuntimeExecutorIdentity, string) {
					id.ExecutorGeneration = uuid.NewString()
					return id, target
				},
				func(id activitytypes.RuntimeExecutorIdentity, target string) (activitytypes.RuntimeExecutorIdentity, string) {
					id.ManagerID = "other-manager"
					return id, target
				},
				func(id activitytypes.RuntimeExecutorIdentity, target string) (activitytypes.RuntimeExecutorIdentity, string) {
					id.RegistrationID = "other-registration"
					return id, target
				},
			} {
				otherIdentity, otherTarget := swap(identity, target.ID)
				got, err = sender.Preparation(t.Context(), otherIdentity, otherTarget, rowsKey)
				require.NoError(t, err)
				require.False(t, got.Available)
				require.Empty(t, got.Services)
			}

			// B1.6: a peer admitted at v33 is never sent the key and never asked.
			legacy := preparationSender(t, hub, env, 33)
			legacyKey := uuid.NewString()
			_, err = legacy.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Registration: identity, Target: target, Lifecycle: lifecycle, PreparationKey: legacyKey})
			require.Error(t, err)
			got, err = sender.Preparation(t.Context(), identity, target.ID, legacyKey)
			require.NoError(t, err)
			require.False(t, got.Available, "the key was stripped before the request")
			got, err = legacy.Preparation(t.Context(), identity, target.ID, rowsKey)
			require.NoError(t, err)
			require.False(t, got.Available)
		})
	}
}
