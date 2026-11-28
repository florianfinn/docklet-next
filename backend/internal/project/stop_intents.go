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

// projectStopIntents lists the members a stack stop or down leaves intentionally stopped:
// active containers only when Compose stop acts on them (config hash, not one-off, a
// selected service), and every container of the project that had already exited, which
// the stack lists and the stop acknowledges. Down removes Compose's wider set; removed ids
// lose their intent at the next sample. Callers stamp the rows with the time taken before
// this listing, so any start after it ends the intent.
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
		exited := c.State == "exited" || c.State == "dead" || c.State == "created"
		stopped := c.Labels["com.docker.compose.config-hash"] != "" && c.Labels["com.docker.compose.oneoff"] == "False" && slices.Contains(services, c.Labels["com.docker.compose.service"])
		if !exited && !stopped {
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
