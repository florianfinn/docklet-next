// Source: docklet-next/docs/design/container-origin-recreate.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the networks of a self-updated container.

package upgrade

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestSelfUpdateKeepsTheNetworksOfAMovedContainer(t *testing.T) {
	address := netip.MustParseAddr("192.0.2.10")
	var created struct {
		HostConfig       container.HostConfig
		NetworkingConfig network.NetworkingConfig
	}
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/create"):
			if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusConflict) // Ends the update; the request is all that matters here.
			_, _ = w.Write([]byte(`{"message":"synthetic refusal"}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer engine.Close()
	c, err := client.New(client.WithHost(strings.Replace(engine.URL, "http://", "tcp://", 1)), client.WithAPIVersion("1.49"))
	require.NoError(t, err)
	defer func() { _ = c.Close() }()

	err = UpgradeContainer(t.Context(), c, container.InspectResponse{
		ID: "0123456789abcdef", Name: "/docklet-hub", Config: &container.Config{Image: "registry.example.com/docklet/hub:1.0.0"},
		HostConfig: &container.HostConfig{NetworkMode: "former"},
		NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"lan": {NetworkID: "lan-id", IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: address}},
		}},
	}, "registry.example.com/docklet/hub:1.0.1", "", nil)
	require.ErrorContains(t, err, "synthetic refusal")
	require.Equal(t, container.NetworkMode("lan"), created.HostConfig.NetworkMode)
	require.Equal(t, address, created.NetworkingConfig.EndpointsConfig["lan"].IPAMConfig.IPv4Address)
}
