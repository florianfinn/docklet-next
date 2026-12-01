// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original Compose mapping for rebuild advice.

package project

import (
	"cmp"
	"context"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/containerd/platforms"
	composeapi "github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/client"

	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/platformmatch"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"go.getarcane.app/updater/refs"
)

var (
	rebuildProjectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	rebuildServiceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
)

// RebuildCompose maps a container's Compose labels and configured image reference to
// rebuild guidance from Docklet-owned data only: the project row named by the Compose
// project label, and the image references its own model recorded for build and image
// services, compared as strings. No model is loaded and no label path is used. A
// container whose image is not recorded for that project, or a build stack whose host
// directory cannot be named, gets guidance without a path; invalid names give none.
func (s *ProjectService) RebuildCompose(ctx context.Context, labels map[string]string, imageRef string) *imagetypes.RebuildCompose {
	composeProject, service := labels["com.docker.compose.project"], labels["com.docker.compose.service"]
	if !rebuildProjectNamePattern.MatchString(composeProject) || !rebuildServiceNamePattern.MatchString(service) {
		return nil
	}
	external := &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeExternal, Project: composeProject, Service: service}
	proj, err := s.GetProjectByComposeName(ctx, composeProject)
	ref := refs.NormalizeImageUpdateRef(imageRef)
	if err != nil || proj == nil || ref == "" {
		return external
	}
	recorded := func(raw, ref string) bool {
		for _, candidate := range projects.ParseImageRefsJSON(raw) {
			if refs.NormalizeImageUpdateRef(candidate) == ref {
				return true
			}
		}
		return false
	}
	// A persisted Compose default identifies the build-only service that deploy
	// names using Docklet's deterministic tag.
	deployRef, _, _ := projects.EnsureServiceImage(proj.ID, composeProject, service, types.ServiceConfig{})
	composeDefault := composeapi.GetImageNameOrDefault(types.ServiceConfig{Name: service}, composeProject)
	buildMatch := proj.BuildImageRefsJSON != nil && (recorded(*proj.BuildImageRefsJSON, ref) ||
		(ref == deployRef && recorded(*proj.BuildImageRefsJSON, refs.NormalizeImageUpdateRef(composeDefault))))
	switch {
	case buildMatch:
		if dir := s.rebuildProjectPathInternal(ctx, proj.Path); dir != "" {
			return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeBuild, Project: composeProject, Service: service, ProjectPath: dir}
		}
		return external
	case recorded(proj.ImageRefsJSON, ref):
		return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeImage, Project: composeProject, Service: service}
	default:
		return external
	}
}

// rebuildProjectPathInternal names the stack directory (a Docklet-owned path) as seen on
// the host, or nothing when it is gone or a configured mapper cannot translate it.
func (s *ProjectService) rebuildProjectPathInternal(ctx context.Context, dir string) string {
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	if mapper := s.rebuildPathMapperInternal(ctx); mapper != nil {
		mapped, ok, err := mapper.ContainerToHost(dir)
		if err != nil || !ok {
			return ""
		}
		dir = mapped
	}
	return filepath.Clean(dir)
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
	ids := make([]string, 0, len(holders))
	for _, h := range holders {
		id, _ := serviceImageInternal(details[h.row].RuntimeServices, h.service)
		ids = append(ids, id)
	}
	// A configured `local` service (e.g. `build:`) proves nothing about the running image;
	// advice needs a checked-local image or container observation of that image ID.
	checked := map[string]bool{}
	if s.db != nil {
		var proven []string
		if err := s.db.WithContext(ctx).Model(&imageupdate.ImageUpdateRecord{}).Where("image_id IN ? AND update_type = ? AND last_error IS NULL", ids, imageupdate.UpdateTypeLocal).Distinct().Pluck("image_id", &proven).Error; err == nil {
			for _, id := range proven {
				checked[id] = true
			}
		}
	}
	for _, h := range holders {
		id, platform := serviceImageInternal(details[h.row].RuntimeServices, h.service)
		if !checked[id] {
			continue
		}
		targets = append(targets, image.RebuildAdviceTarget{Info: &h.info, ImageID: id, Platform: platform})
	}
	if len(targets) == 0 {
		return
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

// rebuildPathMapperInternal resolves the same mapping as projectPathMapper but only
// reads: it never creates the configured projects root during an inventory read.
func (s *ProjectService) rebuildPathMapperInternal(ctx context.Context) *projects.PathMapper {
	const defaultDir = "/app/data/projects"
	configured := defaultDir
	if s.settingsService != nil {
		configured = cmp.Or(strings.TrimSpace(s.settingsService.GetStringSetting(ctx, "projectsDirectory", defaultDir)), defaultDir)
	}
	containerPart, host := configured, ""
	if parts := strings.SplitN(configured, ":", 2); len(parts) == 2 && !projects.IsWindowsDrivePath(configured) && strings.HasPrefix(parts[0], "/") {
		containerPart, host = parts[0], strings.TrimSpace(parts[1])
	}
	// As projectPathMapper: the container side is trimmed after splitting.
	containerDir := projects.ResolveConfiguredContainerDirectory(strings.TrimSpace(containerPart), defaultDir)
	if host != "" {
		mapper := projects.NewPathMapper(containerDir, filepath.Clean(host))
		if mapper.IsNonMatchingMount() {
			return mapper
		}
		return nil
	}
	var dockerClient *client.Client
	if s.dockerService != nil {
		dockerClient, _ = s.dockerService.GetClient(ctx)
	}
	mounts, err := projects.GetCurrentContainerMounts(ctx, dockerClient)
	if err != nil || len(mounts) == 0 {
		return nil
	}
	mapper := projects.NewPathMapperFromMounts(mounts)
	if mapper.IsNonMatchingMount() {
		return mapper
	}
	return nil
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
		if service.ImageIdentityMixed || service.ImageID == "" || (found && (id != service.ImageID || !samePlatformInternal(platform, current))) {
			return "", ""
		}
		id, platform, found = service.ImageID, current, true
	}
	return id, platform
}

// descriptorPlatformInternal formats a known platform canonically; unknown is "".
func descriptorPlatformInternal(d *ocispec.Descriptor) string {
	if d == nil || d.Platform == nil || d.Platform.OS == "" || d.Platform.Architecture == "" {
		return ""
	}
	return platforms.Format(platformmatch.Normalize(*d.Platform))
}

func samePlatformInternal(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	x, errA := platforms.Parse(a)
	y, errB := platforms.Parse(b)
	return errA == nil && errB == nil && platformmatch.Equal(x, y)
}
