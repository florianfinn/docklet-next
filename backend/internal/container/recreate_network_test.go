// Source: docklet-next/docs/design/runtime-control.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for fixed addresses and moved networks across every recreate path.

package container

import (
	"net/netip"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"

	images "github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	dto "github.com/florianfinn/docklet-next/types/container"
	"github.com/florianfinn/docklet-next/types/user"
)

var fixedAddress, fixedAddress6 = netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("2001:db8::10")

// movedContainer has a fixed address on "lan" and was created on another network.
func movedContainer(info container.InspectResponse) container.InspectResponse {
	host := *info.HostConfig
	host.NetworkMode = "former"
	info.HostConfig = &host
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"lan": {NetworkID: "lan-id", IPAddress: fixedAddress, IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: fixedAddress, IPv6Address: fixedAddress6}},
	}}
	return info
}

func requireFixedAddress(t *testing.T, host container.HostConfig, endpoints map[string]*network.EndpointSettings) {
	t.Helper()
	require.Len(t, endpoints, 1)
	require.NotNil(t, endpoints["lan"].IPAMConfig)
	require.Equal(t, fixedAddress, endpoints["lan"].IPAMConfig.IPv4Address)
	require.Equal(t, fixedAddress6, endpoints["lan"].IPAMConfig.IPv6Address)
	require.Equal(t, container.NetworkMode("lan"), host.NetworkMode, "the mode names the attached network")
}

func TestEveryDurableRecreateKeepsTheFixedAddress(t *testing.T) {
	for _, path := range []string{"update", "edit", "redeploy"} {
		t.Run(path, func(t *testing.T) {
			s, d, _, db := updateFixture(t)
			d.containers[updateOldID] = movedContainer(d.containers[updateOldID])
			var err error
			switch path {
			case "update":
				err = s.ExecuteContainerImage(updateContext(t), updateOldID, "app", false, user.Actor{})
			case "edit":
				_, err = s.EditContainer(updateContext(t), updateOldID, dto.Edit{}, user.Actor{})
			case "redeploy":
				cfg, cfgErr := settings.NewSettingsService(t.Context(), db)
				require.NoError(t, cfgErr)
				t.Cleanup(func() { _ = cfg.Stop(t.Context()) })
				s.settingsService = cfg
				s.imageService = images.NewImageService(db, s.dockerService, registry.NewContainerRegistryService(db, nil, nil, nil), nil, nil, nil, cfg, nil)
				_, err = s.RedeployContainer(updateContext(t), updateOldID, user.Actor{})
			}
			require.NoError(t, err)
			replacement := d.containers[updateNewID]
			requireFixedAddress(t, *replacement.HostConfig, replacement.NetworkSettings.Networks)
			if path != "update" {
				return
			}
			require.NoError(t, s.ExecuteContainerImage(updateContext(t), updateNewID, "app", true, user.Actor{}))
			restored := d.containers[updateRestoreID]
			requireFixedAddress(t, *restored.HostConfig, restored.NetworkSettings.Networks)
		})
	}
}

func TestDirectRecreateAndItsRestoreKeepTheFixedAddress(t *testing.T) {
	d := &recordingDaemon{failStart: "new-id"}
	info := movedContainer(container.InspectResponse{ID: "old-id", Name: "/web", State: &container.State{Running: true}, Config: &container.Config{Image: "app:latest"}, HostConfig: &container.HostConfig{AutoRemove: true}})
	require.Error(t, recreateWithoutRun(t, d, info))
	require.Len(t, d.creates, 2, "the replacement and the rebuilt original")
	for i := range d.creates {
		requireFixedAddress(t, d.creates[i], d.networks[i].EndpointsConfig)
	}
}
