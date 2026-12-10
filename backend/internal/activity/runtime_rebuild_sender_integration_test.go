// Source: docklet-next/docs/design/image-drift-and-rebuild.md
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original Rebuild and deploy agent contract gate proofs for M56 (#817).

package activity_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/stretchr/testify/require"
)

func TestRebuildDeploySenderAdmittedSession(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		for _, version := range []int{-1, 0, 30, 31} {
			for _, policy := range []string{"build", "never"} {
				t.Run(fmt.Sprintf("%s/%d/%s", map[bool]string{false: "direct", true: "edge"}[isEdge], version, policy), func(t *testing.T) {
					f := newRemoteIntegration(t, isEdge)
					f.agent.project("example-project", "example-project", "name: example_stack\nservices:\n  app:\n    image: registry.example.com/app:1\n")
					f.agent.http.setLabels(map[string]string{"com.docker.compose.project": "example_stack", "com.docker.compose.service": "app", "com.docker.compose.container-number": "1", "com.docker.compose.config-hash": "example-hash"})
					access := func(ctx context.Context, id string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
						if version != 0 {
							endpoint, admitted := f.endpoint, version
							if version == -1 {
								endpoint += "/replacement"
								admitted = 31
							}
							ctx = remenv.WithAgentAdmission(ctx, endpoint, admitted)
						}
						ctx = edge.WithSessionCredential(ctx, "example-key", f.token, nil)
						if isEdge {
							tunnel, ok := f.tunnels.Get(id).Get()
							require.True(t, ok)
							ctx = edge.WithSessionTunnel(ctx, tunnel)
						}
						return ctx, func() {}, nil
					}
					sender, err := activity.NewRuntimeSender(activity.RuntimeRemoteTarget{EnvironmentID: f.store.EnvironmentID, Endpoint: f.endpoint, Token: f.token, Edge: isEdge, AgentContractVersion: 31}, access, nil, f.tunnels)
					require.NoError(t, err)
					command := f.command(activity.RuntimeDeployProject, activity.RuntimeTarget{Kind: "stack", ID: "example-project"})
					command.Options.Deploy = &projecttypes.DeployOptions{PullPolicy: policy}
					admitted, err := f.hub.Admit(t.Context(), command)
					require.NoError(t, err)
					var row activity.RuntimeReceipt
					require.NoError(t, f.db.First(&row, "run_id = ?", admitted.ActivityID).Error)
					envelope := activitytypes.RuntimeExecutionEnvelope{
						Identity:  activitytypes.RuntimeRunIdentity{RuntimeExecutorIdentity: activitytypes.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration}, RunID: row.RunID, RequestDigest: row.RequestDigest},
						Operation: command.Operation, Target: activitytypes.RuntimeTarget{Kind: *row.TargetKind, ID: *row.TargetID, Name: row.TargetName}, Options: command.Options, Attribution: activitytypes.RuntimeAttribution{ID: command.Actor.ID, Username: command.Actor.Username},
					}
					_, err = sender.Execute(t.Context(), envelope)
					if policy == "build" && version < 31 {
						var refused *activity.RuntimeExecutionRefused
						require.ErrorAs(t, err, &refused)
						require.Equal(t, activitytypes.CodeRebuildUnsupportedAgent, refused.Code)
						require.True(t, (activitytypes.RuntimeExecutionRefusal{Code: refused.Code}).Safe())
						require.Zero(t, f.executeCalls.Load())
						return
					}
					require.NoError(t, err)
					result, err := f.agent.waitLocal(row.RunID)
					require.NoError(t, err)
					require.Equal(t, activitytypes.StatusSuccess, result.Status, f.agent.debugEvents())
					require.EqualValues(t, 1, f.executeCalls.Load())
					require.NotNil(t, f.receivedDeployPolicy.Load())
					require.Equal(t, policy, *f.receivedDeployPolicy.Load())
				})
			}
		}
	}
}
