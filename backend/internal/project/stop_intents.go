// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original owning-host container and Compose stop-intent producers; a stack stop also acknowledges already exited members.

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

// RecordContainerStopIntent stores a single-container stop stamped with at, taken before the
// Docker stop, so a start after the stop request ends the intent.
func (s *ProjectService) RecordContainerStopIntent(ctx context.Context, id, name, composeProject string, at time.Time) error {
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
	return runtimeintent.Record(ctx, s.db, []runtimeintent.Row{{ContainerID: id, ContainerName: strings.TrimPrefix(name, "/"), ProjectID: projectID}}, at)
}

// projectStopIntents lists the containers a stack stop or down leaves intentionally stopped:
//   - active containers Compose stop acts on: the project label, a config-hash label,
//     oneoff=False and a selected service (Compose v5 stop filters);
//   - every already stopped member the stack lists, by the listing's own membership rule,
//     so stopping acknowledges a failed job, hook or orphan shown in the stack.
//
// Down removes a wider set; removed ids lose their intent at the next sample. Callers
// stamp the rows with the time taken before this listing, so any later start ends them.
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
	rows := []runtimeintent.Row{}
	add := func(c container.Summary) {
		if slices.ContainsFunc(rows, func(r runtimeintent.Row) bool { return r.ContainerID == c.ID }) {
			return
		}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		rows = append(rows, runtimeintent.Row{ContainerID: c.ID, ContainerName: name, ProjectID: p.ID})
	}
	for _, c := range list.Items {
		_, hashed := c.Labels["com.docker.compose.config-hash"]
		if c.Labels["com.docker.compose.project"] == composeName && hashed && c.Labels["com.docker.compose.oneoff"] == "False" && slices.Contains(services, c.Labels["com.docker.compose.service"]) {
			add(c)
		}
	}
	for _, c := range members {
		if c.State == "exited" || c.State == "dead" || c.State == "created" {
			add(c)
		}
	}
	return rows, nil
}
