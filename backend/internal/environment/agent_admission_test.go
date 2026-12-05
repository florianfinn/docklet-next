// Source: docklet-next/issues/765
// Revision: 12f580067033ec5236c098c50f891a46d6908554
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original coverage of the connection-bound admission verdict produced by AgentAccess.

package environment

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	"github.com/florianfinn/docklet-next/types/contract"
	"github.com/florianfinn/docklet-next/types/version"
	"github.com/stretchr/testify/require"
)

// The health-skip sender trusts only the verdict AgentAccess attaches for the session that carries the
// request: the admitted endpoint with the version that session reported, on Direct and Edge.
func TestAgentAccessAttachesSessionAdmission(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		for _, agent := range []struct {
			version     int
			fingerprint string
		}{{29, contract.AgentHubV29Fingerprint}, {contract.AgentHubVersion, contract.AgentHubFingerprint}} {
			t.Run(fmt.Sprintf("%s/v%d", mode, agent.version), func(t *testing.T) {
				f := newAgentFixture(t, mode, version.Info{AgentContractVersion: agent.version, AgentContractFingerprint: agent.fingerprint})
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				env, err := f.service.GetEnvironmentByID(ctx, f.id)
				require.NoError(t, err)
				requestCtx, cleanup, err := f.service.AgentAccess(ctx, f.id, env.AccessToken, "POST", "/api/environments/0/runtime-runs/example-run/skip-health-wait")
				require.NoError(t, err)
				defer cleanup()
				require.Equal(t, agent.version >= 30, remenv.AgentAdmissionAllows(requestCtx, env.ApiUrl, 30))
				require.True(t, remenv.AgentAdmissionAllows(requestCtx, env.ApiUrl, agent.version))
				require.False(t, remenv.AgentAdmissionAllows(requestCtx, env.ApiUrl+"/other", contract.MinimumAgentVersion))
			})
		}
	}
}
