// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original Compose mapping for rebuild advice.

package project

import (
	"path/filepath"
	"slices"
	"strings"

	"context"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"maps"
	"regexp"

	"github.com/florianfinn/docklet-next/backend/internal/image"

	imagetypes "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
)

var (
	rebuildProjectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	rebuildServiceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
	// Relative file names that a shell command can carry without quoting surprises.
	rebuildFilePattern = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,254}$`)
)

// RebuildCompose maps a container's Compose labels to rebuild guidance. A build
// command is offered only for a Docklet project whose host directory equals the
// container's recorded working directory and whose recorded Compose and env files lie
// inside it; the command then names exactly those files. Label paths are compared as
// strings and never opened. Other Compose containers get named guidance without a
// path; invalid names or a managed service without a definition give none.
func (s *ProjectService) RebuildCompose(ctx context.Context, labels map[string]string) *imagetypes.RebuildCompose {
	composeProject, service := labels["com.docker.compose.project"], labels["com.docker.compose.service"]
	if !rebuildProjectNamePattern.MatchString(composeProject) || !rebuildServiceNamePattern.MatchString(service) {
		return nil
	}
	external := &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeExternal, Project: composeProject, Service: service}
	proj, err := s.GetProjectByComposeName(ctx, composeProject)
	if err != nil || proj == nil {
		return external
	}
	details, err := s.GetProjectDetails(ctx, proj.ID, projecttypes.DetailsOptions{IncludeServiceConfigs: true})
	if err != nil || len(details.Services) == 0 {
		// A tracked project whose files are missing or moved: named guidance only.
		return external
	}
	for _, config := range details.Services {
		if config.Name != service {
			continue
		}
		if config.Build == nil {
			return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeImage, Project: composeProject, Service: service}
		}
		host := details.Path
		if mapper := s.projectPathMapper(ctx); mapper != nil {
			if mapped, ok, mapErr := mapper.ContainerToHost(host); mapErr == nil && ok {
				host = mapped
			}
		}
		configFiles, ok := relativeLabelFilesInternal(host, labels["com.docker.compose.project.config_files"])
		if !ok || len(configFiles) == 0 || host == "" || filepath.Clean(labels["com.docker.compose.project.working_dir"]) != filepath.Clean(host) {
			return external
		}
		envFiles, ok := relativeLabelFilesInternal(host, labels[projects.EnvironmentFileLabel])
		if !ok {
			return external
		}
		if slices.Equal(envFiles, []string{".env"}) {
			envFiles = nil
		}
		return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeBuild, Project: composeProject, Service: service, ProjectPath: filepath.Clean(host), ConfigFiles: configFiles, EnvFiles: envFiles}
	}
	return nil
}

// relativeLabelFilesInternal turns a comma-separated label path list into paths
// relative to dir; any entry outside dir, relative, or unsafe for a command fails.
func relativeLabelFilesInternal(dir, raw string) ([]string, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, true
	}
	out := []string{}
	for _, entry := range strings.Split(raw, ",") {
		if !filepath.IsAbs(entry) {
			return nil, false
		}
		rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(entry))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || !rebuildFilePattern.MatchString(rel) {
			return nil, false
		}
		out = append(out, rel)
	}
	return out, true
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
		id, platform := serviceImageInternal(details[h.row].RuntimeServices, h.service)
		targets = append(targets, image.RebuildAdviceTarget{Info: &h.info, ImageID: id, Platform: platform})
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

// serviceImageInternal returns the image ID and platform shared by every runtime
// container of the service, or "" when there is none, replicas differ, or a
// collapsed entry records that its replicas differ.
func serviceImageInternal(services []projecttypes.RuntimeService, name string) (string, string) {
	id, platform, found := "", "", false
	for _, service := range services {
		if service.Name != name || service.ContainerID == "" {
			continue
		}
		current := descriptorPlatformInternal(service.ImageManifestDescriptor)
		if service.ImageIdentityMixed || service.ImageID == "" || (found && (id != service.ImageID || platform != current)) {
			return "", ""
		}
		id, platform, found = service.ImageID, current, true
	}
	return id, platform
}

func descriptorPlatformInternal(d *ocispec.Descriptor) string {
	if d == nil || d.Platform == nil || d.Platform.OS == "" || d.Platform.Architecture == "" {
		return ""
	}
	value := d.Platform.OS + "/" + d.Platform.Architecture
	if d.Platform.Variant != "" {
		value += "/" + d.Platform.Variant
	}
	return value
}
