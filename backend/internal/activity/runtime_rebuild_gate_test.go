// Source: docklet-next/docs/design/image-drift-and-rebuild.md
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original Rebuild and deploy agent contract gate proofs for M56 (#817).

package activity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// B5: the hub sends the build deploy policy only over a freshly admitted session of contract 31
// or later; stale target metadata cannot open the gate, and a refusal sends nothing.
func TestRebuildDeploySenderAdmittedSession(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		for _, version := range []int{-1, 0, 30, 31} {
			for _, policy := range []string{"build", "never"} {
				name := map[bool]string{false: "direct", true: "edge"}[isEdge] + "/" + strconv.Itoa(version) + "/" + policy
				t.Run(name, func(t *testing.T) {
					var calls atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						calls.Add(1)
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, `{}`)
					}))
					defer server.Close()
					access := func(ctx context.Context, _ string, _ *string, _, _ string) (context.Context, context.CancelFunc, error) {
						// Target metadata advertises v31; admission observes the actual session.
						if version != 0 {
							endpoint, admittedVersion := server.URL, version
							if version == -1 {
								endpoint += "/replacement"
								admittedVersion = 31
							}
							ctx = remenv.WithAgentAdmission(ctx, endpoint, admittedVersion)
						}
						return ctx, func() {}, nil
					}
					sender, err := NewRuntimeSender(RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), Edge: isEdge, AgentContractVersion: 31}, access, server.Client(), nil)
					require.NoError(t, err)
					envelope := activitytypes.RuntimeExecutionEnvelope{
						Identity:  activitytypes.RuntimeRunIdentity{RuntimeExecutorIdentity: activitytypes.RuntimeExecutorIdentity{ManagerID: "example-manager", RegistrationID: "example-registration", ExecutorGeneration: uuid.NewString()}, RunID: uuid.NewString(), RequestDigest: strings.Repeat("a", 64)},
						Operation: "deploy-project",
						Options:   activitytypes.RuntimeOptions{Deploy: &projecttypes.DeployOptions{PullPolicy: policy}},
					}
					_, err = sender.Execute(t.Context(), envelope)
					var refused *RuntimeExecutionRefused
					if policy == "build" && version < 31 {
						require.True(t, errors.As(err, &refused), "%v", err)
						require.Equal(t, activitytypes.CodeRebuildUnsupportedAgent, refused.Code)
						require.True(t, (activitytypes.RuntimeExecutionRefusal{Code: refused.Code}).Safe())
						require.Zero(t, calls.Load())
						return
					}
					require.False(t, errors.As(err, &refused) && refused.Code == activitytypes.CodeRebuildUnsupportedAgent, "%v", err)
					if !isEdge {
						require.EqualValues(t, 1, calls.Load())
					}
				})
			}
		}
	}
}

// A refused gate certifies that no effect was admitted, so the run settles with that code.
func TestRebuildRefusalIsAGateCode(t *testing.T) {
	require.Equal(t, activitytypes.CodeRebuildUnsupportedAgent, runtimeRefusedGateCode("refused", string(activitytypes.CodeRebuildUnsupportedAgent)))
	require.Empty(t, runtimeRefusedGateCode("refused", "runtime.failed"))
}
