// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original contract 28 agent registration regression through the real Direct and Edge fixture.

package bootstrap

import (
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/types/features"
	"github.com/stretchr/testify/require"
)

// Contract 29 only adds the optional rebuild advice, so a released contract 28 agent
// stays online with ordinary inventory and module access on both transports.
func TestContract28AgentStaysRegisteredRealDirectAndEdge(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		t.Run(mode, func(t *testing.T) {
			x := newM27ModuleFixture(t, mode, false)
			require.NoError(t, x.hubSettings.UpdateSetting(t.Context(), features.ProxySettingKey, "true"))
			require.NoError(t, x.agentSettings.UpdateSetting(t.Context(), features.ProxySettingKey, "true"))
			x.version.Store(28)
			info, err := x.hosts.CheckAgentCompatibility(t.Context(), "example")
			require.NoError(t, err)
			require.Equal(t, 28, info.AgentContractVersion)
			var status string
			require.NoError(t, x.f.db.Model(&environment.Environment{}).Where("id = ?", "example").Select("status").Scan(&status).Error)
			require.Equal(t, string(environment.EnvironmentStatusOnline), status, "a released contract 28 agent is not marked for update")
			require.Empty(t, x.hosts.ModuleReason(t.Context(), "example", features.Proxy))
			_, code, err := x.hosts.ProxyRequest(t.Context(), "example", "GET", "/api/environments/0/containers", nil)
			require.NoError(t, err)
			require.Equal(t, 200, code, "ordinary inventory reaches a contract 28 agent")

			// Control: the same version with another surface is refused.
			x.wrongFingerprint.Store(true)
			_, _ = x.hosts.CheckAgentCompatibility(t.Context(), "example")
			require.NoError(t, x.f.db.Model(&environment.Environment{}).Where("id = ?", "example").Select("status").Scan(&status).Error)
			require.Equal(t, string(environment.EnvironmentStatusUpdateRequired), status)
		})
	}
}
