// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original volume set of a stack for the exclusion of restores and backups.

package project

import (
	"context"
	"log/slog"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/florianfinn/docklet-next/types/volume"
)

// RuntimeVolumeKeys names every volume and bind mount that a run of the stack can use: those of its
// Compose model, also before the first start, and those of its existing containers. A run that returns
// to a restore point also uses the volumes of the point's model.
func (s *ProjectService) RuntimeVolumeKeys(ctx context.Context, projectID, pointID string) ([]string, error) {
	ctx = s.composeInputContext(ctx)
	proj, err := s.GetProjectFromDatabaseByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var keys []string
	add := func(kind, name, source string) {
		if key := volume.MountKey(kind, name, source); key != "" {
			keys = append(keys, key)
		}
	}
	addModel := func(model *types.Project) {
		for _, service := range model.Services {
			for _, mount := range service.Volumes {
				name := mount.Source
				if declared, ok := model.Volumes[mount.Source]; ok && declared.Name != "" {
					name = declared.Name
				}
				add(mount.Type, name, mount.Source)
			}
		}
	}
	model, _, err := s.loadComposeProjectForProject(ctx, proj, nil)
	if err != nil {
		// The run itself reports an unreadable Compose file; only its containers count here.
		slog.DebugContext(ctx, "stack volumes come from its containers only", "projectId", projectID, "error", err)
	} else {
		addModel(model)
	}
	if pointID != "" {
		_, saved, err := s.lifecycleStore().Point(ctx, pointID)
		if err != nil {
			return nil, err
		}
		if saved.Model != nil {
			addModel(saved.Model)
		}
	}
	containers, err := s.details.ComposeContainers(ctx)
	if err != nil {
		return nil, err
	}
	owned, err := s.projectContainers(ctx, *proj, containers)
	if err != nil {
		return nil, err
	}
	for _, c := range owned {
		for _, mount := range c.Mounts {
			add(string(mount.Type), mount.Name, mount.Source)
		}
	}
	return keys, nil
}
