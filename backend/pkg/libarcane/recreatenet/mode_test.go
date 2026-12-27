// Source: docklet-next/docs/design/runtime-control.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for the network mode of a replacement container.

package recreatenet

import (
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
)

func TestReplacementNamesAnAttachedNetwork(t *testing.T) {
	moved := map[string]*network.EndpointSettings{"proxy": {NetworkID: "id-proxy"}, "frontend": {NetworkID: "id-frontend"}}
	bridge := map[string]*network.EndpointSettings{"bridge": {}}
	for _, tc := range []struct {
		name       string
		mode, want container.NetworkMode
		endpoints  map[string]*network.EndpointSettings
	}{
		{"attached", "proxy", "proxy", moved},
		{"moved away", "old", "frontend", moved},
		{"moved from the bridge", "bridge", "frontend", moved},
		{"moved from the default", "default", "frontend", moved},
		{"network ID", "id-proxy", "proxy", moved},
		{"default on the bridge", "default", "bridge", bridge},
		{"empty on the bridge", "", "bridge", bridge},
		{"host", "host", "host", moved},
		{"none", "none", "none", moved},
		{"other container", "container:vpn", "container:vpn", moved},
		{"nothing attached", "old", "old", nil},
		{"unknown endpoint", "old", "x", map[string]*network.EndpointSettings{"x": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := &container.HostConfig{NetworkMode: tc.mode, Privileged: true}
			got := Host(host, &network.NetworkingConfig{EndpointsConfig: tc.endpoints})
			require.Equal(t, tc.want, got.NetworkMode)
			require.True(t, got.Privileged)
			require.Equal(t, tc.mode, host.NetworkMode, "the original stays unchanged")
		})
	}
	require.Nil(t, Host(nil, nil))
	require.Equal(t, container.NetworkMode("old"), Host(&container.HostConfig{NetworkMode: "old"}, nil).NetworkMode)
}
