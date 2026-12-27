// Source: getarcaneapp/arcane/backend/pkg/selfcontainer/container.go
// Revision: c688a0098201f21ed6a3a4e0be209aedabbf1a8d
// Retrieved: 2026-12-27
// License: BSD-3-Clause
// Deviations: Names the attached network instead of clearing the mode, also for the default bridge; resolves network IDs.

// Package recreatenet carries the network identity of a container over to its replacement.
package recreatenet

import (
	"maps"
	"slices"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// AttachedMode replaces a network mode that names none of the attached networks. Docker keeps the
// mode of the first start when a container moves to another network, and engines before API 1.44
// refuse a create whose mode and endpoints disagree. They also report "default" for the bridge.
func AttachedMode(mode container.NetworkMode, endpoints map[string]*network.EndpointSettings) container.NetworkMode {
	if len(endpoints) == 0 || mode.IsHost() || mode.IsNone() || mode.IsContainer() {
		return mode
	}
	name := string(mode)
	if mode == "" || mode.IsDefault() {
		name = network.NetworkBridge
	}
	if _, attached := endpoints[name]; attached {
		return container.NetworkMode(name)
	}
	names := slices.Sorted(maps.Keys(endpoints))
	for _, candidate := range names {
		if endpoint := endpoints[candidate]; endpoint != nil && endpoint.NetworkID != "" && endpoint.NetworkID == name {
			return container.NetworkMode(candidate)
		}
	}
	return container.NetworkMode(names[0])
}

// Host returns the host configuration with an attached network mode; the original stays unchanged.
func Host(host *container.HostConfig, networks *network.NetworkingConfig) *container.HostConfig {
	if host == nil || networks == nil {
		return host
	}
	copied := *host
	copied.NetworkMode = AttachedMode(host.NetworkMode, networks.EndpointsConfig)
	return &copied
}
