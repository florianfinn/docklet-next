// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original protection of stopped containers that a run, restore or backup still needs.

package prune

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/florianfinn/docklet-next/types/scheduler"
	"github.com/florianfinn/docklet-next/types/system"
)

// ContainerGuard reports a stopped container that a run, restore or backup still needs.
type ContainerGuard func(ctx context.Context, id string, labels map[string]string) (bool, error)

func (s *Service) SetContainerGuard(inUse ContainerGuard) { s.containerInUse = inUse }

// neededNetworks lists networks, by ID and name, whose containers are only stopped for a moment.
// Docker counts such a network as unused, and its container could not start again without it.
func (s *Service) neededNetworks(ctx context.Context, dockerClient *client.Client) (map[string]bool, error) {
	needed := map[string]bool{}
	if s.containerInUse == nil {
		return needed, nil
	}
	listed, err := dockerClient.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	for _, c := range listed.Items {
		if c.State == container.StateRunning || c.State == container.StatePaused || c.State == container.StateRestarting || c.NetworkSettings == nil {
			continue
		}
		inUse, err := s.containerInUse(ctx, c.ID, c.Labels)
		if err != nil {
			return nil, err
		}
		if !inUse {
			continue
		}
		for name, endpoint := range c.NetworkSettings.Networks {
			needed[name] = true
			if endpoint != nil && endpoint.NetworkID != "" {
				needed[endpoint.NetworkID] = true
			}
		}
	}
	return needed, nil
}

// pruneNetworksAround removes unused networks one by one, because the daemon's own prune cannot
// leave out the needed ones.
func (s *Service) pruneNetworksAround(ctx context.Context, dockerClient *client.Client, options system.PruneNetworksOptions, result *system.PruneAllResult) error {
	plan := prunePlanInternal{Request: system.PruneAllRequest{Networks: &options}}
	if err := s.selectPruneNetworksInternal(ctx, dockerClient, &plan, map[string]bool{}); err != nil {
		return err
	}
	return s.executePrunePlanInternal(ctx, plan, scheduler.Run{}, result, false)
}

func (s *Service) pruneContainersInternal(ctx context.Context, options system.PruneContainersOptions, result *system.PruneAllResult) error {
	dockerClient, err := s.dockerClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to connect to Docker: %w", err)
	}

	// The daemon's own prune knows neither runs nor restores, so each container is checked and removed alone.
	listed, err := dockerClient.ContainerList(ctx, client.ContainerListOptions{All: true, Size: true, Filters: stoppedContainers()})
	if err != nil {
		return fmt.Errorf("failed to prune containers: %w", err)
	}
	plan := prunePlanInternal{Request: system.PruneAllRequest{Containers: &options}}
	usage := client.DiskUsageResult{}
	usage.Containers.Items = listed.Items
	if err := s.selectPruneContainersInternal(&plan, usage); err != nil {
		return err
	}
	return s.executePrunePlanInternal(ctx, plan, scheduler.Run{}, result, false)
}
