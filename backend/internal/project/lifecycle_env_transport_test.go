// Source: docklet-next/issues/844
// Revision: 4085e2fc9bea02a0bf98188b63b37a79547579d1
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original executor-local env write proof over real Direct and Edge.

package project

import (
	"context"
	"crypto/rand"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/contract"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEnvExecutorWriteDirectEdge(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		t.Run(map[bool]string{false: "Direct", true: "Edge"}[isEdge], func(t *testing.T) {
			f, _ := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
			f.establishBaseline()
			intent := f.intent("version")
			adapter := activity.NewRuntimeServiceAdapter(f.service, nil)
			receiver, err := activity.NewRuntimeReceiver(f.runtime, adapter)
			require.NoError(t, err)
			token := rand.Text()
			handler, err := activity.NewRuntimeReceiverHTTP(receiver, &auth.AuthService{}, &config.Config{AgentMode: true, AgentToken: token}, time.Minute)
			require.NoError(t, err)
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			tunnels := edge.NewTunnelRegistry()
			endpoint := server.URL
			if isEdge {
				tunnels.Register("remote", systemProtectionTunnel(t, handler, token))
				endpoint = "edge://example"
			}
			sender, err := activity.NewRuntimeSender(activity.RuntimeRemoteTarget{EnvironmentID: "remote", Endpoint: endpoint, Token: token, Edge: isEdge, AgentContractVersion: contract.AgentHubVersion}, func(ctx context.Context, _ string, _ *string, _ string, _ string) (context.Context, context.CancelFunc, error) {
				return ctx, func() {}, nil
			}, server.Client(), tunnels)
			require.NoError(t, err)

			hub := newLifecycleFixture(t)
			dormant := activity.NewRuntimeService(hub.activity, activity.RuntimeResolverFunc(func(_ context.Context, target activity.RuntimeTarget) (activity.RuntimeResolvedTarget, error) {
				return activity.RuntimeResolvedTarget{Target: target}, nil
			}))
			binding := hub.binding
			binding.ManagerID, binding.RegistrationID, binding.ExecutorGeneration = f.binding.ManagerID, f.binding.RegistrationID, f.binding.ExecutorGeneration
			binding.EnvironmentID = "remote"
			command := activity.RuntimeCommand{Store: binding, Key: uuid.NewString(), Actor: user.Actor{ID: "operator", Username: "operator"}, Operation: activity.RuntimeUpdateProject, Target: activity.RuntimeTarget{Kind: "stack", ID: f.project.ID, Name: new("example-stack")}, Options: activity.RuntimeOptions{Lifecycle: intent}}
			admitted, err := dormant.Admit(t.Context(), command)
			require.NoError(t, err)
			var row activity.RuntimeReceipt
			require.NoError(t, hub.db.First(&row, "run_id = ?", admitted.ActivityID).Error)
			envelope := activityDTO.RuntimeExecutionEnvelope{Identity: activityDTO.RuntimeRunIdentity{RuntimeExecutorIdentity: activityDTO.RuntimeExecutorIdentity{ManagerID: f.binding.ManagerID, RegistrationID: f.binding.RegistrationID, ExecutorGeneration: f.binding.ExecutorGeneration}, RunID: row.RunID, RequestDigest: row.RequestDigest}, Operation: command.Operation, Target: command.Target, Options: command.Options, Attribution: activityDTO.RuntimeAttribution{ID: "operator", Username: "operator"}}
			_, err = sender.Execute(t.Context(), envelope)
			require.NoError(t, err)
			outcome, err := f.runtime.WaitLocal(t.Context(), activity.RuntimeRunReference{Store: f.binding, RunID: row.RunID})
			require.NoError(t, err)
			require.Equal(t, activityDTO.StatusSuccess, outcome.Status)
			require.Equal(t, "TAG=1.1.0\n", lifecycleFile(t, f, ".env"))
			require.Equal(t, "STACK_INPUT=original\n", lifecycleFile(t, hub, ".env"))
		})
	}
}
