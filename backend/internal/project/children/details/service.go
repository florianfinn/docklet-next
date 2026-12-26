// Source: getarcaneapp/arcane/backend/internal/project/children/details/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; update joins match equivalent image reference spellings. M34 #548: recorded Compose environment inputs. #634: replica merges share build facts only within one platform. #647: descriptor carried for platform-proven update checks. #833: stack root for a COMPOSE_FILE base in a subfolder.

// Package details derives project runtime state: service status from Compose
// and containers, include files, logs and image update checks.
package details

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	"github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"go.getarcane.app/docker"
	"go.getarcane.app/kit/pkg"
	"go.getarcane.app/sys/cgroup"
	"go.getarcane.app/updater/labels"
	"go.getarcane.app/updater/refs"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	dockerInternal "github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/iconcatalog"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// Service reads project runtime state, include files and update checks.
type Service struct {
	db              *database.DB
	dockerService   *dockerInternal.DockerClientService
	imageService    *image.ImageService
	settingsService *settings.SettingsService
}

func New(db *database.DB, dockerService *dockerInternal.DockerClientService, imageService *image.ImageService, settingsService *settings.SettingsService) *Service {
	return &Service{db: db, dockerService: dockerService, imageService: imageService, settingsService: settingsService}
}

// ComposeContainers routes the global compose-container
// list through the shared Docker client singleton when one is wired, avoiding
// a fresh docker CLI per call.
func (s *Service) ComposeContainers(ctx context.Context) ([]container.Summary, error) {
	var dockerClient client.APIClient
	if s.dockerService != nil {
		cli, err := s.dockerService.GetClient(ctx)
		if err != nil {
			return nil, err
		}
		dockerClient = cli
	}
	listed, err := projects.ListGlobalComposeContainers(ctx, dockerClient, s.dockerService.DockerHost())
	if err != nil {
		return nil, err
	}
	return normalizeRuntimeImages(ctx, dockerClient, listed), nil
}

func normalizeRuntimeImages(ctx context.Context, dockerClient client.APIClient, listed []container.Summary) []container.Summary {
	for i := range listed {
		if !refs.IsImageIDLikeReference(listed[i].Image) || dockerClient == nil {
			continue
		}
		inspected, inspectErr := dockerClient.ContainerInspect(ctx, listed[i].ID, client.ContainerInspectOptions{})
		if inspectErr == nil && inspected.Container.Config != nil {
			listed[i].Image = inspected.Container.Config.Image
		}
	}
	return listed
}

// ComposeServices reports every Compose service with its container state,
// including services that have no container yet. storedName is the stack's
// last observed Compose name; it differs from the loaded model's name while a
// name change has not been refreshed yet.
func (s *Service) ComposeServices(
	ctx context.Context,
	composeProject *types.Project,
	composeFileFullPath, projectsDirectory string,
	autoInjectEnv bool,
	catalog string,
	storedName string,
) ([]project.RuntimeService, error) {
	meta, metaErr := projects.ParseArcaneComposeMetadata(ctx, composeFileFullPath, projectsDirectory, autoInjectEnv)
	if metaErr != nil {
		slog.WarnContext(ctx, "failed to parse Arcane compose metadata", "path", composeFileFullPath, "error", metaErr)
	}

	containers, err := projects.ComposePs(ctx, s.dockerService.DockerHost(), composeProject, nil, true)
	if err != nil {
		slog.ErrorContext(ctx, "compose ps error", "projectName", composeProject.Name, "error", err)
		return nil, fmt.Errorf("failed to get compose services status: %w", err)
	}
	// Compose ps omits image IDs, so one container list supplies them. The same
	// list proves that a service without a ps container has none at all; when it
	// fails, image-level checks stay unmatched and such services stay unresolved.
	imageIDs := make(map[string]string)
	imageRefs := make(map[string]string)
	descriptors := make(map[string]*ocispec.Descriptor)
	summaries, listErr := s.ComposeContainers(ctx)
	if listErr != nil {
		slog.WarnContext(ctx, "failed to list compose containers for project image identity and absence", "projectName", composeProject.Name, "error", listErr)
	} else if s.dockerService != nil {
		for _, c := range summaries {
			if docker.ComposeProjectLabel(c.Labels) == composeProject.Name && c.ImageID != "" {
				imageIDs[c.ID] = c.ImageID
				imageRefs[c.ID] = c.Image
				descriptors[c.ID] = c.ImageManifestDescriptor
			}
		}
	}
	currentContainerID, currentContainerErr := cgroup.CurrentContainerID()

	have := map[string]bool{}
	var services []project.RuntimeService

	projection, projectionErr := projects.ProjectServiceProjection(ctx, composeProject, projectsDirectory, nil)
	if projectionErr != nil {
		return nil, projectionErr
	}
	// Create a map for quick lookup of service config
	// The runtime view is open to users without access to the Compose file, on every host.
	projection = projects.ValueFreeProjection(projection)
	serviceConfigs := make(map[string]types.ServiceConfig)
	for _, svc := range projection.Services {
		serviceConfigs[svc.Name] = svc
	}

	for _, c := range containers {
		var health *string
		if c.Health != "" {
			health = new(string(c.Health))
		}

		var svcConfig *types.ServiceConfig
		if cfg, ok := serviceConfigs[c.Service]; ok {
			svcConfig = &cfg
		}

		resolvedIcon := iconcatalog.Resolve(catalog, cmp.Or(
			projects.FindArcaneIconSet(c.Labels),
			meta.ServiceIconSets[c.Service],
			meta.ProjectIcon,
		))
		if refs.IsImageIDLikeReference(c.Image) && imageRefs[c.ID] != "" {
			c.Image = imageRefs[c.ID]
		}
		var exitCode *int
		if c.State == container.StateExited {
			exitCode = new(c.ExitCode)
		}
		services = append(services, project.RuntimeService{
			Name:             c.Service,
			Image:            c.Image,
			Status:           string(c.State),
			ExitCode:         exitCode,
			ContainerID:      c.ID,
			ContainerName:    c.Name,
			Ports:            projects.FormatPorts(c.Publishers),
			Health:           health,
			IconLightURL:     resolvedIcon.IconLightURL,
			IconDarkURL:      resolvedIcon.IconDarkURL,
			ServiceConfig:    svcConfig,
			ContainerLabels:  c.Labels,
			RedeployDisabled: labels.ShouldDisableArcaneServerRedeploy(c.Labels, c.ID, currentContainerID, currentContainerErr),
			ImageID:          imageIDs[c.ID],

			ImageManifestDescriptor: descriptors[c.ID],
		})
		have[c.Service] = true
	}

	for _, svc := range projection.Services {
		if !have[svc.Name] {
			resolvedIcon := iconcatalog.Resolve(catalog, cmp.Or(
				meta.ServiceIconSets[svc.Name],
				meta.ProjectIcon,
			))
			// Removal is reported only when the container list succeeded and holds no
			// container of this service under any name the stack may still run as;
			// otherwise the service stays unresolved ("stopped").
			status := "stopped"
			if listErr == nil && !serviceContainerRetained(summaries, svc.Name, composeProject, storedName) {
				status = project.ServiceNotCreated
			}
			services = append(services, project.RuntimeService{
				Name:          svc.Name,
				Image:         svc.Image,
				Status:        status,
				Ports:         []string{},
				IconLightURL:  resolvedIcon.IconLightURL,
				IconDarkURL:   resolvedIcon.IconDarkURL,
				ServiceConfig: new(svc),
			})
		}
	}

	return services, nil
}

// serviceContainerRetained reports a container of the service under the loaded
// or stored Compose name, or under the stack's working directory (a name the
// project list still attributes to the stack).
func serviceContainerRetained(summaries []container.Summary, service string, composeProject *types.Project, storedName string) bool {
	workingDir := ""
	if composeProject.WorkingDir != "" {
		workingDir = filepath.Clean(composeProject.WorkingDir)
	}
	for _, c := range summaries {
		if docker.ComposeServiceLabel(c.Labels) != service {
			continue
		}
		name := docker.ComposeProjectLabel(c.Labels)
		if name == composeProject.Name || (storedName != "" && name == storedName) {
			return true
		}
		// The stack root also counts: containers created before its base moved to a subfolder keep it.
		if dir := c.Labels[composeWorkingDirLabel]; workingDir != "" && dir != "" && (filepath.Clean(dir) == workingDir || filepath.Clean(dir) == filepath.Clean(projects.ModelStackRoot(composeProject))) {
			return true
		}
	}
	return false
}

// composeWorkingDirLabel is the label Compose sets to the project directory.
const composeWorkingDirLabel = "com.docker.compose.project.working_dir"

// IncludeFiles lists the files a compose file includes, expanding ${VAR}
// references from the project environment.
func (s *Service) IncludeFiles(ctx context.Context, composeFile string) []project.IncludeFile {
	if strings.TrimSpace(composeFile) == "" {
		return nil
	}

	// Load environment variables so that include paths with ${VAR} references are expanded
	cfg := s.settingsService.GetSettingsOrDefaults(ctx)
	projectsDirectory, _ := projects.GetProjectsDirectory(ctx, strings.TrimSpace(cfg.ProjectsDirectory.Value))
	envLoader := projects.NewEnvLoader(projectsDirectory, projects.StackRootForComposeFile(ctx, projectsDirectory, composeFile), kit.ParseOrDefault(cfg.AutoInjectEnv.Value, false, strconv.ParseBool))
	envMap, _, _ := envLoader.LoadEnvironment(ctx)

	includes, parseErr := projects.ParseIncludes(composeFile, envMap, false)
	if parseErr == nil {
		var includeFiles []project.IncludeFile
		for _, inc := range includes {
			includeFiles = append(includeFiles, project.IncludeFile{
				Path:         inc.Path,
				RelativePath: inc.RelativePath,
			})
		}
		return includeFiles
	}
	slog.WarnContext(ctx, "Failed to parse includes", "error", parseErr, "path", composeFile)
	return nil
}

// ContainerUpdateInfo returns update checks scoped to the projects' running containers.
func (s *Service) ContainerUpdateInfo(ctx context.Context, details []project.Details) map[string]*imagetypes.UpdateInfo {
	if s == nil || s.imageService == nil {
		return nil
	}
	var containers []container.Summary
	for _, detail := range details {
		for _, service := range detail.RuntimeServices {
			if service.ContainerID != "" {
				containers = append(containers, container.Summary{ID: service.ContainerID, Image: service.Image, ImageID: service.ImageID, Labels: service.ContainerLabels, ImageManifestDescriptor: service.ImageManifestDescriptor})
			}
		}
	}
	scoped, err := s.imageService.GetUpdateInfoByContainers(ctx, containers)
	if err != nil {
		slog.WarnContext(ctx, "failed to fetch project container update info", "error", err)
		return nil
	}
	return scoped
}

// ServiceUpdateRecords loads per-service update checks for the projects.
func (s *Service) ServiceUpdateRecords(ctx context.Context, projectIDs []string) []imageupdate.ImageUpdateRecord {
	if s == nil || s.db == nil || len(projectIDs) == 0 {
		return nil
	}
	var records []imageupdate.ImageUpdateRecord
	if err := s.db.WithContext(ctx).Where("project_id <> ? AND project_id IN ?", "", projectIDs).Find(&records).Error; err != nil {
		slog.WarnContext(ctx, "failed to fetch project service update checks", "error", err)
		return nil
	}
	return records
}

// Logs streams Compose logs for the project line by line.
func Logs(ctx context.Context, projectName string, logsChan chan<- string, follow bool, tail, since, until string, timestamps bool) error {
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()

	done := make(chan error, 2)

	// Reader goroutine: forward lines to channel
	go func() {
		// Closing the read half unblocks any pending pw.Write in ComposeLogs.
		// Without it, an abandoned tail (ctx cancel, or a >1MiB line tripping
		// bufio.ErrTooLong) wedges the writer goroutine forever and this
		// function never collects its second done value.
		defer func() { _ = pr.CloseWithError(io.ErrClosedPipe) }()

		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			select {
			case <-ctx.Done():
				done <- ctx.Err()
				return
			case logsChan <- sc.Text():
			}
		}
		done <- sc.Err()
	}()

	// Writer goroutine: compose logs -> pipe
	go func() {
		composeLogsErr := projects.ComposeLogs(ctx, projects.NormalizeProjectName(projectName), pw, follow, tail, since, until, timestamps)
		_ = pw.Close()
		done <- composeLogsErr
	}()

	// Wait for both goroutines to finish to avoid sending on a closed channel
	err1 := <-done
	err2 := <-done

	for _, e := range []error{err1, err2} {
		if e != nil && !errors.Is(e, io.EOF) && !errors.Is(e, context.Canceled) {
			return e
		}
	}
	return nil
}

func MergeProjectContainerUpdateInfo(base map[string]*imagetypes.UpdateInfo, services []project.RuntimeService, scoped map[string]*imagetypes.UpdateInfo) map[string]*imagetypes.UpdateInfo {
	result := make(map[string]*imagetypes.UpdateInfo, len(base))
	maps.Copy(result, base)
	// Shared image results are dropped for references used only by services
	// that opted out of update checks; spellings are compared normalized.
	monitored := make(map[string]bool)
	for _, service := range services {
		imageRef := strings.TrimSpace(service.Image)
		if imageRef == "" {
			continue
		}
		if _, ok := result[imageRef]; !ok {
			if info := UpdateInfoForRef(base, imageRef); info != nil {
				result[imageRef] = info
			}
		}
		key := NormalizedImageRef(imageRef)
		monitored[key] = monitored[key] || !imageref.IsUpdateCheckDisabled(service.ContainerLabels)
	}
	for imageRef := range result {
		if isMonitored, ok := monitored[NormalizedImageRef(imageRef)]; ok && !isMonitored {
			delete(result, imageRef)
		}
	}
	// A scoped result replaces every equivalent spelling, so no stale shared
	// result under another spelling can win a later normalized lookup.
	seen := make(map[string]string)
	for _, service := range services {
		info := scoped[service.ContainerID]
		if info == nil {
			continue
		}
		imageRef := strings.TrimSpace(service.Image)
		if imageRef == "" {
			continue
		}
		key := NormalizedImageRef(imageRef)
		merged := *info
		if written, ok := seen[key]; ok {
			// Replicas never mix state from one observation with hasUpdate from
			// another. Replicas that disagree on the candidate keep the update but
			// choose no version.
			imageRef = written
			merged = mergeReplicaObservation(info, result[imageRef])
		} else {
			for existing := range result {
				if existing != imageRef && NormalizedImageRef(existing) == key {
					delete(result, existing)
				}
			}
		}
		result[imageRef] = &merged
		seen[key] = imageRef
	}
	return result
}

// mergeReplicaObservation prefers the replica that still needs its update,
// then the newer check.
func mergeReplicaObservation(candidate, previous *imagetypes.UpdateInfo) imagetypes.UpdateInfo {
	merged := mergeReplicaState(candidate, previous)
	// Replicas observed on different platforms share no build facts. A lent
	// side without facts borrows them where both name the same native build.
	if candidate.Platform != "" && previous.Platform != "" && candidate.Platform != previous.Platform {
		merged.Platform, merged.CurrentCreated, merged.LatestCreated, merged.LatestManifest = "", nil, nil, ""
	} else if merged.Platform == "" && candidate.CurrentDigest == previous.CurrentDigest && candidate.LatestDigest == previous.LatestDigest {
		source := candidate
		if source.Platform == "" {
			source = previous
		}
		merged.Platform, merged.CurrentCreated, merged.LatestCreated, merged.LatestManifest = source.Platform, source.CurrentCreated, source.LatestCreated, source.LatestManifest
	}
	return merged
}

func mergeReplicaState(candidate, previous *imagetypes.UpdateInfo) imagetypes.UpdateInfo {
	if candidate.HasUpdate != previous.HasUpdate {
		if candidate.HasUpdate {
			return *candidate
		}
		return *previous
	}
	merged := *previous
	if candidate.CheckTime.After(previous.CheckTime) {
		merged = *candidate
	}
	if candidate.HasUpdate && (candidate.LatestVersion != previous.LatestVersion || candidate.LatestDigest != previous.LatestDigest || candidate.UpdateType != previous.UpdateType) {
		merged.LatestVersion, merged.LatestDigest, merged.UpdateType, merged.LatestCreated, merged.LatestManifest = "", "", "", nil, ""
	}
	if merged.Error == "" {
		merged.Error = cmp.Or(candidate.Error, previous.Error)
	}
	return merged
}

// ConfiguredRuntimeServiceUpdateInfo binds runtime checks to the current Compose
// source, since container labels may predate an operator edit.
func ConfiguredRuntimeServiceUpdateInfo(services []types.ServiceConfig, runtime []project.RuntimeService, scoped map[string]*imagetypes.UpdateInfo) map[string]*imagetypes.UpdateInfo {
	configs := make(map[string]types.ServiceConfig, len(services))
	for _, service := range services {
		configs[service.Name] = service
	}
	grouped := make(map[string][]project.RuntimeService)
	for _, service := range runtime {
		name := service.Name
		if name == "" {
			name = docker.ComposeServiceLabel(service.ContainerLabels)
		}
		config, ok := configs[name]
		if !ok || scoped[service.ContainerID] == nil {
			continue
		}
		if imageref.UpdatePolicyKey(config.Image, config.Labels) != imageref.UpdatePolicyKey(service.Image, service.ContainerLabels) {
			continue
		}
		service.Image = config.Image
		grouped[name] = append(grouped[name], service)
	}
	result := make(map[string]*imagetypes.UpdateInfo, len(grouped))
	for name, replicas := range grouped {
		result[name] = MergeProjectContainerUpdateInfo(nil, replicas, scoped)[strings.TrimSpace(configs[name].Image)]
	}
	return result
}

func ExcludeHiddenRuntimeServices(details []project.Details) (map[string]map[string]bool, map[string]map[string]bool) {
	hiddenServicesByProjectID := make(map[string]map[string]bool)
	hiddenRefsByProjectID := make(map[string]map[string]bool)
	for i := range details {
		hiddenServices := make(map[string]bool)
		hiddenRefs := make(map[string]bool)
		visibleServices := make([]project.RuntimeService, 0, len(details[i].RuntimeServices))
		for _, service := range details[i].RuntimeServices {
			hidden, _ := kit.ParseBool(service.ContainerLabels[libarcane.HiddenResourceLabel])
			if hidden {
				hiddenServices[service.Name] = true
				hiddenRefs[service.Image] = true
				continue
			}
			visibleServices = append(visibleServices, service)
		}
		for _, service := range visibleServices {
			delete(hiddenServices, service.Name)
			delete(hiddenRefs, service.Image)
		}
		hiddenServicesByProjectID[details[i].ID] = hiddenServices
		hiddenRefsByProjectID[details[i].ID] = hiddenRefs
		details[i].RuntimeServices = visibleServices
	}
	return hiddenServicesByProjectID, hiddenRefsByProjectID
}

// ResolveDetailsOverride returns the override file name and content, hidden when
// a COMPOSE_FILE selection omits it since deploy would ignore edits to it.
func ResolveDetailsOverride(projectPath, overrideContent string, composeSelection []string) (fileName, content string) {
	overridePath := projects.DetectComposeOverrideFile(projectPath)
	if len(composeSelection) > 0 {
		if overridePath == "" {
			return "", ""
		}
		// Selection entries are absolute and cleaned; compare full paths so a
		// same-named file in a subdirectory is not the project-root override.
		absOverride, err := filepath.Abs(filepath.Clean(overridePath))
		if err != nil || !slices.Contains(composeSelection, absOverride) {
			return "", ""
		}
	}
	if overridePath != "" {
		fileName = filepath.Base(overridePath)
	}
	return fileName, overrideContent
}

// ComposeSelectionRelativePaths returns a multi-file COMPOSE_FILE selection as
// ordered project-relative paths; nil for single or empty selections.
func ComposeSelectionRelativePaths(projectPath string, selection []string) []string {
	if len(selection) <= 1 {
		return nil
	}
	rels := make([]string, 0, len(selection))
	for _, f := range selection {
		if rel, err := filepath.Rel(projectPath, f); err == nil {
			rels = append(rels, rel)
		} else {
			rels = append(rels, filepath.Base(f))
		}
	}
	return rels
}
