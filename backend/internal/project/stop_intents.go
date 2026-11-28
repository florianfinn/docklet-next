// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original owning-host container and Compose stop-intent producers; a stack stop also acknowledges already exited members.

package project

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	"github.com/moby/moby/client"
	"slices"
	"strings"
	"time"
)

func (s *ProjectService) RecordContainerStopIntent(ctx context.Context, id, name, composeProject string) error {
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
	return runtimeintent.Record(ctx, s.db, []runtimeintent.Row{{ContainerID: id, ContainerName: strings.TrimPrefix(name, "/"), ProjectID: projectID}}, time.Now().UTC())
}

// projectStopIntents lists the members a Compose stop or down acts on: containers of the
// given services, without one-off run containers or orphans. Callers stamp the rows with
// the time taken before this listing, so any start after it ends the intent.
func (s *ProjectService) projectStopIntents(ctx context.Context, projectID, composeName string, services []string) ([]runtimeintent.Row, error) {
	cli, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	list, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", "com.docker.compose.project="+composeName)})
	if err != nil {
		return nil, err
	}
	rows := []runtimeintent.Row{}
	for _, c := range list.Items {
		// Every member is intentionally stopped: running, restart loops, paused and already
		// exited ones, so a crashed member turns grey until its next start.
		if strings.EqualFold(c.Labels["com.docker.compose.oneoff"], "true") || !slices.Contains(services, c.Labels["com.docker.compose.service"]) {
			continue
		}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		rows = append(rows, runtimeintent.Row{ContainerID: c.ID, ContainerName: name, ProjectID: projectID})
	}
	return rows, nil
}
