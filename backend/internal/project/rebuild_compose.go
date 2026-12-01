// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original Compose mapping for rebuild advice.

package project

import (
	"context"
	"maps"
	"regexp"

	"github.com/florianfinn/docklet-next/backend/internal/image"

	imagetypes "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
)

var (
	rebuildProjectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	rebuildServiceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
)

// RebuildCompose maps a container's Compose labels to rebuild guidance using only
// Docklet's own project rows and models; no label-provided path is read. It returns
// nil when the names are invalid or a managed project's model cannot be loaded.
func (s *ProjectService) RebuildCompose(ctx context.Context, composeProject, service string) *imagetypes.RebuildCompose {
	if !rebuildProjectNamePattern.MatchString(composeProject) || !rebuildServiceNamePattern.MatchString(service) {
		return nil
	}
	external := &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeExternal, Project: composeProject, Service: service}
	proj, err := s.GetProjectByComposeName(ctx, composeProject)
	if err != nil || proj == nil {
		return external
	}
	details, err := s.GetProjectDetails(ctx, proj.ID, projecttypes.DetailsOptions{IncludeServiceConfigs: true})
	if err != nil {
		return nil
	}
	for _, config := range details.Services {
		if config.Name != service {
			continue
		}
		if config.Build == nil {
			return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeImage, Project: composeProject, Service: service}
		}
		path := details.Path
		if mapper := s.projectPathMapper(ctx); mapper != nil {
			if host, ok, mapErr := mapper.ContainerToHost(path); mapErr == nil && ok {
				path = host
			}
		}
		if path == "" {
			return nil
		}
		return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeBuild, Project: composeProject, Service: service, ProjectPath: path}
	}
	// The managed project no longer defines this service: no guidance beyond the hint.
	return nil
}

// attachRebuildAdviceInternal decorates the final service envelopes: only
// ServiceUpdates entries whose runtime containers all run one image ID. Summaries and
// maps are copied before any entry changes; UpdateInfoByRef never carries advice.
func (s *ProjectService) attachRebuildAdviceInternal(ctx context.Context, details []projecttypes.Details) {
	if s.imageService == nil {
		return
	}
	type holder struct {
		row     int
		service string
		info    *imagetypes.UpdateInfo
	}
	holders := []*holder{}
	for i := range details {
		if details[i].UpdateInfo == nil {
			continue
		}
		for name, entry := range details[i].UpdateInfo.ServiceUpdates {
			if entry.UpdateInfo != nil && entry.UpdateInfo.State == "local" {
				holders = append(holders, &holder{row: i, service: name, info: entry.UpdateInfo})
			}
		}
	}
	if len(holders) == 0 {
		return
	}
	targets := make([]image.RebuildAdviceTarget, 0, len(holders))
	for _, h := range holders {
		targets = append(targets, image.RebuildAdviceTarget{Info: &h.info, ImageID: serviceImageIDInternal(details[h.row].RuntimeServices, h.service)})
	}
	s.imageService.AttachRebuildAdvice(ctx, targets)
	copied := map[int]bool{}
	for _, h := range holders {
		if h.info.RebuildAdvice == nil {
			continue
		}
		if !copied[h.row] {
			summary := *details[h.row].UpdateInfo
			summary.ServiceUpdates = maps.Clone(summary.ServiceUpdates)
			details[h.row].UpdateInfo = &summary
			copied[h.row] = true
		}
		entry := details[h.row].UpdateInfo.ServiceUpdates[h.service]
		entry.UpdateInfo = h.info
		details[h.row].UpdateInfo.ServiceUpdates[h.service] = entry
	}
}

// serviceImageIDInternal returns the image ID shared by every runtime container of
// the service, or "" when there is none or replicas differ.
func serviceImageIDInternal(services []projecttypes.RuntimeService, name string) string {
	id := ""
	for _, service := range services {
		if service.Name != name || service.ContainerID == "" {
			continue
		}
		if service.ImageID == "" || (id != "" && id != service.ImageID) {
			return ""
		}
		id = service.ImageID
	}
	return id
}
