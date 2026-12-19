// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 drift confirmation intent and old-agent gate tests.

package activity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// BW1.7/BW2.4: the M64 confirmations are part of the intent; commands without them keep
// their earlier digest; malformed digests are invalid.
func TestRuntimeDriftConfirmationInIdentity(t *testing.T) {
	f := b1Fixture(t)
	canonical := func(options projecttypes.DeployOptions) (runtimeCanonicalCommandInternal, error) {
		command := f.command()
		command.Operation = RuntimeRedeployProject
		command.Options.Deploy = &options
		return runtimeCanonicalizeInternal(command)
	}
	entry := projecttypes.ImageDriftAcceptance{Service: "app", RunningImageRefs: []string{"registry.example.com/app:2"}}
	none, err := canonical(projecttypes.DeployOptions{ImageDriftAccepted: []projecttypes.ImageDriftAcceptance{entry}})
	require.NoError(t, err)
	require.Equal(t, runtimeDigestInternal([5]any{"", false, false, false, [][2]any{{"app", []string{"registry.example.com/app:2"}}}}), none.optionsDigest, "v34-shaped consent keeps its encoding")
	unavailable, err := canonical(projecttypes.DeployOptions{ImageDriftAccepted: []projecttypes.ImageDriftAcceptance{entry}, DriftUnavailableAccepted: strings.Repeat("b", 64)})
	require.NoError(t, err)
	require.NotEqual(t, none.digest, unavailable.digest)
	require.NotEqual(t, none.gateKey, unavailable.gateKey)
	withDigest := entry
	withDigest.RunningImageRefsDigest = strings.Repeat("c", 64)
	full, err := canonical(projecttypes.DeployOptions{ImageDriftAccepted: []projecttypes.ImageDriftAcceptance{withDigest}})
	require.NoError(t, err)
	require.NotEqual(t, none.digest, full.digest)
	for _, bad := range []projecttypes.DeployOptions{{DriftUnavailableAccepted: "ABC"}, {ImageDriftAccepted: []projecttypes.ImageDriftAcceptance{{Service: "app", RunningImageRefs: []string{"r/a:1"}, RunningImageRefsDigest: strings.Repeat("Z", 64)}}}} {
		_, err := canonical(bad)
		require.Error(t, err)
	}
}

// BW1.8: a contract 34 agent never receives a drift confirmation; the hub refuses before dispatch.
func TestRuntimeSenderDriftConfirmationNeedsContract35(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge], func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
			defer server.Close()
			access := func(ctx context.Context, _ string, _ *string, _ string, _ string) (context.Context, context.CancelFunc, error) {
				return ctx, func() {}, nil
			}
			target := RuntimeRemoteTarget{EnvironmentID: "example-remote", Endpoint: server.URL, Token: uuid.NewString(), Edge: isEdge, AgentContractVersion: runtimeConfirmationContract - 1}
			sender, err := NewRuntimeSender(target, access, server.Client(), nil)
			require.NoError(t, err)
			for _, options := range []activitytypes.RuntimeOptions{
				{Deploy: &projecttypes.DeployOptions{DriftUnavailableAccepted: strings.Repeat("a", 64)}},
				{Deploy: &projecttypes.DeployOptions{ImageDriftAccepted: []projecttypes.ImageDriftAcceptance{{Service: "app", RunningImageRefs: []string{"r/a:1"}, RunningImageRefsDigest: strings.Repeat("a", 64)}}}},
				{Lifecycle: &updaterDTO.LifecycleIntent{Request: updaterDTO.LifecycleRequest{DriftUnavailableAccepted: strings.Repeat("a", 64)}}},
			} {
				_, err = sender.Execute(t.Context(), activitytypes.RuntimeExecutionEnvelope{Options: options})
				require.ErrorIs(t, err, remenv.ErrAgentUpdateRequired)
			}
			_, err = sender.Resolve(t.Context(), activitytypes.RuntimeTargetRequest{Lifecycle: &updaterDTO.LifecycleRequest{DriftUnavailableAccepted: strings.Repeat("a", 64)}})
			require.ErrorIs(t, err, remenv.ErrAgentUpdateRequired)
			require.Zero(t, calls.Load(), "refused before any request reaches the agent")
		})
	}
}
