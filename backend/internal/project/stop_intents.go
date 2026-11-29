// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original owning-host container and Compose stop-intent producers; M48 #703 start-generation acknowledgements including already stopped members.

package project

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"slices"
	"strings"
	"time"
)

// RecordContainerStopIntent acknowledges the start generation startedAt, read
// before the Docker stop, so any later start ends it.
func (s *ProjectService) RecordContainerStopIntent(ctx context.Context, id, name, composeProject, startedAt string) error {
	if startedAt == "" {
		return nil
	}
	// Docker has already stopped the container; finish its intent despite request cancellation.
	durable, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var stored Project
	projectID := ""
	if composeProject != "" {
		if err := s.db.WithContext(durable).Where("compose_project_name=? OR ((compose_project_name IS NULL OR compose_project_name='') AND name=?)", composeProject, composeProject).Find(&stored).Error; err != nil {
			return err
		}
		projectID = stored.ID
	}
	return runtimeintent.Record(ctx, s.db, []runtimeintent.Row{{ContainerID: id, StartedAt: startedAt, ContainerName: strings.TrimPrefix(name, "/"), ProjectID: projectID}}, time.Now().UTC())
}

// projectStopIntents reads, before a stack stop or down, the start generations
// the operation leaves intentionally stopped:
//   - containers Compose stop acts on (project label, config-hash label,
//     oneoff=False, selected service), in any state;
//   - members the stack listing shows (including working-directory
//     attribution) that are already stopped, so a failed job or hook is
//     acknowledged too.
//
// State and generation come from the same inspect. Members that vanish or
// fail to inspect get no row; the operation itself is unaffected.
func (s *ProjectService) projectStopIntents(ctx context.Context, p Project, composeName string, services []string) ([]runtimeintent.Row, error) {
	cli, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	list, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", "com.docker.compose.project")})
	if err != nil {
		return nil, err
	}
	members, err := s.projectContainers(ctx, p, list.Items)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	candidates := []string{}
	for _, c := range list.Items {
		_, hashed := c.Labels["com.docker.compose.config-hash"]
		if c.Labels["com.docker.compose.project"] == composeName && hashed && c.Labels["com.docker.compose.oneoff"] == "False" && slices.Contains(services, c.Labels["com.docker.compose.service"]) {
			active[c.ID] = true
			candidates = append(candidates, c.ID)
		}
	}
	for _, c := range members {
		if !active[c.ID] {
			candidates = append(candidates, c.ID)
		}
	}
	rows := []runtimeintent.Row{}
	for _, id := range candidates {
		inspected, err := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil || inspected.Container.State == nil || inspected.Container.State.StartedAt == "" {
			continue
		}
		state := inspected.Container.State.Status
		if !active[id] && state != container.StateExited && state != container.StateDead && state != container.StateCreated {
			continue
		}
		rows = append(rows, runtimeintent.Row{ContainerID: inspected.Container.ID, StartedAt: inspected.Container.State.StartedAt, ContainerName: strings.TrimPrefix(inspected.Container.Name, "/"), ProjectID: p.ID})
	}
	return rows, nil
}
