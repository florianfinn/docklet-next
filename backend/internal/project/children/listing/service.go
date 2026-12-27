// Source: getarcaneapp/arcane/backend/internal/project/children/listing/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed GitOps and saved Git repositories.

// Package listing projects stored projects and live Compose containers into
// paginated list rows, status counts and untracked-project update rows.
package listing

import (
	"cmp"
	"context"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/platformmatch"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/docker/compose/v5/pkg/api"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	"github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/samber/mo"
	"go.getarcane.app/docker"
	"go.getarcane.app/kit/pkg"
	"go.getarcane.app/kit/pkg/mapping"
	"go.getarcane.app/sys/cgroup"
	"go.getarcane.app/updater/labels"
	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/pkg/pagination"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/iconcatalog"
)

// Service projects stored projects and live Compose containers into list
// rows, status counts and update-only rows for untracked Compose projects.
type Service struct {
	containers    func(ctx context.Context) ([]container.Summary, error)
	imageService  *image.ImageService
	summarizeRuns func(imageRefs []string, services []project.RuntimeService, scoped map[string]*imagetypes.UpdateInfo) *project.UpdateInfo
}

func New(
	containers func(ctx context.Context) ([]container.Summary, error),
	imageService *image.ImageService,
	summarizeRuns func(imageRefs []string, services []project.RuntimeService, scoped map[string]*imagetypes.UpdateInfo) *project.UpdateInfo,
) *Service {
	return &Service{containers: containers, imageService: imageService, summarizeRuns: summarizeRuns}
}

// Snapshot is the compose container listing shared by
// every row of one list request, grouped once by compose project name.
type Snapshot struct {
	Containers          []container.Summary
	byProject           map[string][]container.Summary
	Err                 error
	currentContainerID  string
	currentContainerErr error
}

// Snapshot lists compose containers once for every row of a list request.
func (s *Service) Snapshot(ctx context.Context) Snapshot {
	containers, err := s.containers(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list global compose containers", "error", err)
		return Snapshot{Err: err}
	}
	currentContainerID, currentContainerErr := cgroup.CurrentContainerID()
	return Snapshot{
		Containers:          containers,
		byProject:           GroupComposeContainersByProject(containers),
		currentContainerID:  currentContainerID,
		currentContainerErr: currentContainerErr,
	}
}

// ObservedComposeName uses recorded metadata without requiring current files.
func ObservedComposeName(p project.Record) string {
	if p.ComposeProjectName != nil && *p.ComposeProjectName != "" {
		return projects.NormalizeProjectName(*p.ComposeProjectName)
	}
	return projects.NormalizeProjectName(p.Name)
}

// ComposeProjectOwners gives recorded overrides priority over legacy defaults.
// Between equal observations StackClaim decides; this is not runtime admission.
func ComposeProjectOwners(records []project.Record) map[string]string {
	owners := make(map[string]string, len(records))
	for _, observed := range []bool{true, false} {
		candidates := make(map[string]projects.StackClaim)
		for _, p := range records {
			hasObservation := p.ComposeProjectName != nil && *p.ComposeProjectName != ""
			if hasObservation != observed {
				continue
			}
			name := ObservedComposeName(p)
			if name == "" {
				continue
			}
			claim := projects.StackClaim{ID: p.ID, Path: p.Path, CreatedAt: p.CreatedAt}
			if first, exists := candidates[name]; !exists || claim.Before(first) {
				candidates[name] = claim
			}
		}
		for name, claim := range candidates {
			if _, exists := owners[name]; !exists {
				owners[name] = claim.ID
			}
		}
	}
	return owners
}

// ProjectContainers matches the effective label, then a unique working directory.
// A recorded override replaces the stored alias. Optional full-table owners keep
// legacy aliases and directory fallbacks from claiming another observed owner.
func ProjectContainers(p project.Record, containersByProject map[string][]container.Summary, ownership ...map[string]string) []container.Summary {
	var owners map[string]string
	if len(ownership) > 0 {
		owners = ownership[0]
	}
	available := func(name string) bool { id, exists := owners[name]; return !exists || id == p.ID }
	name := ObservedComposeName(p)
	if available(name) {
		if c := containersByProject[name]; len(c) > 0 {
			return c
		}
	}
	if p.Path == "" {
		return nil
	}
	projectPath := filepath.Clean(p.Path)
	var matched []container.Summary
	var matchedProjectName string
	for projectName, containers := range containersByProject {
		if !available(projectName) || (name != projects.NormalizeProjectName(p.Name) && projectName == projects.NormalizeProjectName(p.Name)) {
			continue
		}
		for _, c := range containers {
			workingDir := c.Labels[api.WorkingDirLabel]
			if workingDir != "" && filepath.Clean(workingDir) == projectPath {
				if matched != nil && matchedProjectName != projectName {
					return nil
				}
				matchedProjectName = projectName
				matched = append(matched, c)
			}
		}
	}
	return matched
}

// RuntimeServiceFromContainer derives service state from a labeled container.
func RuntimeServiceFromContainer(catalog string, c container.Summary, meta projects.ArcaneComposeMetadata, currentContainerID string, currentContainerErr error) project.RuntimeService {
	svcName := docker.ComposeServiceLabel(c.Labels)

	var health *string
	statusLower := strings.ToLower(c.Status)
	switch {
	case strings.Contains(statusLower, "(healthy)"):
		health = new("healthy")
	case strings.Contains(statusLower, "(unhealthy)"):
		health = new("unhealthy")
	case strings.Contains(statusLower, "(starting)"):
		health = new("starting")
	}

	resolvedIcon := iconcatalog.Resolve(catalog, cmp.Or(projects.FindArcaneIconSet(c.Labels), meta.ServiceIconSets[svcName], meta.ProjectIcon))
	return project.RuntimeService{
		Name:             svcName,
		Image:            c.Image,
		Status:           string(c.State),
		ExitCode:         containerExitCode(c),
		ContainerID:      c.ID,
		ContainerName:    docker.ContainerNameFromNames(c.Names),
		Ports:            projects.FormatDockerPorts(c.Ports),
		Health:           health,
		IconLightURL:     resolvedIcon.IconLightURL,
		IconDarkURL:      resolvedIcon.IconDarkURL,
		ContainerLabels:  c.Labels,
		RedeployDisabled: labels.ShouldDisableArcaneServerRedeploy(c.Labels, c.ID, currentContainerID, currentContainerErr),
		ImageID:          c.ImageID,

		ImageManifestDescriptor: c.ImageManifestDescriptor,
	}
}

// Moby formats exited list entries as "Exited (<code>) <duration> ago".
func containerExitCode(c container.Summary) *int {
	if c.State != container.StateExited {
		return nil
	}
	tail, ok := strings.CutPrefix(c.Status, "Exited (")
	if !ok {
		return nil
	}
	value, _, ok := strings.Cut(tail, ")")
	if !ok {
		return nil
	}
	code, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return &code
}

// ServiceCounts returns the total and running service counts.
func ServiceCounts(services []project.RuntimeService) (total, running int) {
	total = len(services)
	for _, service := range services {
		st := strings.ToLower(strings.TrimSpace(service.Status))
		if st == "running" || st == "up" {
			running++
		}
	}
	return total, running
}

// A running project is partial when another service is absent, unstarted, or failed.
// Exit 0 and 143 (SIGTERM, a clean stop) are finished services, as in runtime history.
// An unknown exit code does not prove failure.
func ProjectStatus(services []project.RuntimeService) string {
	var running, incomplete, stopped bool
	for _, svc := range services {
		switch strings.ToLower(strings.TrimSpace(svc.Status)) {
		case "running", "up":
			running = true
		case "created", "dead", project.ServiceNotCreated:
			incomplete, stopped = true, true
		case "exited":
			incomplete = incomplete || (svc.ExitCode != nil && *svc.ExitCode != 0 && *svc.ExitCode != 143)
			stopped = true
		case "stopped":
			stopped = true
		}
	}
	switch {
	case running && incomplete:
		return project.StatusPartiallyRunning
	case running:
		return project.StatusRunning
	case stopped:
		return project.StatusStopped
	default:
		return project.StatusUnknown
	}
}

// StatusCounts totals archived, running and stopped projects from live
// containers, falling back to stored status when Docker is unavailable.
func (s *Service) StatusCounts(ctx context.Context, records []project.Record) project.StatusCounts {
	counts := project.StatusCounts{TotalProjects: len(records)}
	active := make([]project.Record, 0, len(records))
	for _, p := range records {
		if p.IsArchived {
			counts.ArchivedProjects++
			continue
		}
		active = append(active, p)
	}

	containers, err := s.containers(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list global compose containers for counts", "error", err)
	}
	containersByProject := GroupComposeContainersByProject(containers)
	owners := ComposeProjectOwners(records)
	for _, p := range active {
		status := p.Status
		if err == nil {
			projectContainers := ProjectContainers(p, containersByProject, owners)
			services := make([]project.RuntimeService, 0, len(projectContainers))
			for _, c := range projectContainers {
				services = append(services, project.RuntimeService{Status: string(c.State), ExitCode: containerExitCode(c)})
			}
			status = kit.Ternary(len(services) > 0, ProjectStatus(services), project.StatusStopped)
		}
		switch status {
		case project.StatusRunning, project.StatusPartiallyRunning, project.StatusDeploying, project.StatusRestarting:
			counts.RunningProjects++
		case project.StatusStopped, project.StatusStopping:
			counts.StoppedProjects++
		}
	}
	return counts
}

// RelativePath returns projectPath relative to projectsDir, or "" outside it.
func RelativePath(projectsDir, projectPath string) string {
	if strings.TrimSpace(projectsDir) == "" {
		return ""
	}

	relativePath, err := filepath.Rel(projectsDir, filepath.Clean(projectPath))
	if err != nil {
		return ""
	}
	if relativePath == "." {
		return ""
	}
	if relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) {
		return ""
	}

	return filepath.ToSlash(relativePath)
}

// row builds the fields list filters, search and sort read from database
// columns and the container snapshot; compose metadata is left for ApplyPresentation.
func row(projectsDir, catalog string, p project.Record, snapshot Snapshot, ownership ...map[string]string) project.Details {
	var resp project.Details
	_ = mapping.MapStruct(p, &resp)

	resp.ComposeProjectName = ObservedComposeName(p)
	resp.CreatedAt = p.CreatedAt.Format(time.RFC3339)
	resp.UpdatedAt = p.UpdatedAt.Format(time.RFC3339)
	resp.IsArchived = p.IsArchived
	resp.ArchivedAt = p.ArchivedAt
	resp.DirName = mo.PointerToOption(p.DirName).OrEmpty()
	resp.RelativePath = RelativePath(projectsDir, p.Path)
	resp.HasBuildDirective = p.BuildImageRefsJSON != nil && len(projects.ParseImageRefsJSON(*p.BuildImageRefsJSON)) > 0
	// Use DB service count as the source of truth for "Total Services"
	// since we are not parsing the YAML here.
	resp.ServiceCount = p.ServiceCount
	if snapshot.Err != nil {
		resp.Status = project.StatusUnknown
		return resp
	}

	projectContainers := ProjectContainers(p, snapshot.byProject, ownership...)
	services := make([]project.RuntimeService, 0, len(projectContainers))
	for _, c := range projectContainers {
		service := RuntimeServiceFromContainer(catalog, c, projects.ArcaneComposeMetadata{}, snapshot.currentContainerID, snapshot.currentContainerErr)
		if service.RedeployDisabled {
			resp.RedeployDisabled = true
		}
		services = append(services, service)
	}
	_, runningCount := ServiceCounts(services)
	resp.RuntimeServices = services
	resp.RunningCount = runningCount
	// Newly discovered projects have no persisted count yet. Infer it from the
	// live containers; the parent persists the inferred value so
	// SQL sorting and pagination on service_count see it on later requests.
	if resp.ServiceCount == 0 && len(services) > 0 {
		resp.ServiceCount = len(services)
	}

	// The stored service count can be stale. Use observed states and check any
	// missing services against the Compose definition when it is loaded.
	resp.Status = ProjectStatus(services)
	if resp.Status == project.StatusUnknown {
		resp.Status = project.StatusStopped
	}

	return resp
}

// Rows builds list rows and reports service counts inferred from live
// containers for projects whose stored count is still zero.
func Rows(projectsDir, catalog string, records []project.Record, snapshot Snapshot, ownership ...map[string]string) ([]project.Details, map[string]int) {
	owners := ComposeProjectOwners(records)
	if len(ownership) > 0 {
		owners = ownership[0]
	}
	rows := make([]project.Details, len(records))
	inferredCounts := make(map[string]int)
	for i, p := range records {
		rows[i] = row(projectsDir, catalog, p, snapshot, owners)
		if p.ServiceCount == 0 && rows[i].ServiceCount > 0 {
			inferredCounts[p.ID] = rows[i].ServiceCount
		}
	}
	return rows, inferredCounts
}

// ApplyPresentation fills the fields filtering and sorting never read:
// project and service icons, custom URLs, and the env access probe. records,
// details and metas must align by index.
func ApplyPresentation(ctx context.Context, projectsDir, catalog string, records []project.Record, details []project.Details, metas []projects.ArcaneComposeMetadata) {
	for i := range records {
		resp := &details[i]
		icon := iconcatalog.Resolve(catalog, metas[i].ProjectIcon)
		resp.IconLightURL, resp.IconDarkURL = icon.IconLightURL, icon.IconDarkURL
		resp.URLs = metas[i].ProjectURLS
		resp.ConfigurationError = projects.CheckProjectEnvAccess(ctx, projectsDir, records[i].Path)
		for k := range resp.RuntimeServices {
			service := &resp.RuntimeServices[k]
			localIcon := iconcatalog.Resolve(catalog, cmp.Or(projects.FindArcaneIconSet(service.ContainerLabels), metas[i].ServiceIconSets[service.Name], metas[i].ProjectIcon))
			service.IconLightURL, service.IconDarkURL = localIcon.IconLightURL, localIcon.IconDarkURL
		}
	}
}

// KnownComposeProjectNames excludes replaced defaults so orphan groups remain discoverable.
func KnownComposeProjectNames(records []project.Record) map[string]struct{} {
	known := make(map[string]struct{}, len(records))
	for _, p := range records {
		if name := ObservedComposeName(p); name != "" {
			known[name] = struct{}{}
		}
	}
	return known
}

// CountDiscoveredUpdates counts untracked compose projects with a pending update.
func (s *Service) CountDiscoveredUpdates(ctx context.Context, allContainers []container.Summary, known map[string]struct{}, catalog string) int {
	composeContainers := make([]container.Summary, 0, len(allContainers))
	for _, c := range allContainers {
		if docker.ComposeProjectLabel(c.Labels) != "" {
			composeContainers = append(composeContainers, c)
		}
	}
	if len(composeContainers) == 0 {
		return 0
	}
	// Only rows with a pending update are returned, so the length is the count.
	return len(s.DiscoveredUpdateRows(ctx, composeContainers, known, catalog))
}

// DiscoveredUpdateRows builds rows for running compose projects Arcane does
// not track that have a pending image update.
func (s *Service) DiscoveredUpdateRows(
	ctx context.Context,
	composeContainers []container.Summary,
	knownProjectNames map[string]struct{},
	iconCatalog string,
) []project.Details {
	containersByProject := make(map[string][]container.Summary)
	for _, c := range composeContainers {
		if docker.ComposeServiceLabel(c.Labels) == "" {
			continue
		}
		projectName := docker.ComposeProjectLabel(c.Labels)
		if projectName == "" {
			continue
		}
		if _, exists := knownProjectNames[projectName]; exists {
			continue
		}
		if normalized := projects.NormalizeProjectName(projectName); normalized != "" {
			if _, exists := knownProjectNames[normalized]; exists {
				continue
			}
		}

		containersByProject[projectName] = append(containersByProject[projectName], c)
	}

	if len(containersByProject) == 0 {
		return nil
	}

	var scoped map[string]*imagetypes.UpdateInfo
	if s.imageService != nil {
		var err error
		if scoped, err = s.imageService.GetUpdateInfoByContainers(ctx, composeContainers); err != nil {
			slog.WarnContext(ctx, "failed to fetch discovered project tag updates", "error", err)
			scoped = nil
		}
	}
	rows := make([]project.Details, 0, len(containersByProject))
	for projectName, projectContainers := range containersByProject {
		// One runtime service per distinct service name and image.
		runtimeServices := make([]project.RuntimeService, 0, len(projectContainers))
		seenServices := make(map[string]int, len(projectContainers))
		runningGroups := make(map[string]struct{})
		for _, c := range projectContainers {
			imageRef := strings.TrimSpace(c.Image)
			serviceName := cmp.Or(docker.ComposeServiceLabel(c.Labels), c.ID)
			key := serviceName + "\x00" + imageRef
			if imageRef == "" {
				continue
			}
			if c.State == container.StateRunning {
				runningGroups[key] = struct{}{}
			}
			if at, exists := seenServices[key]; exists {
				// The collapsed entry stands for every replica: record when they disagree.
				if kept := &runtimeServices[at]; kept.ImageID != c.ImageID || !sameDescriptorPlatformInternal(kept.ImageManifestDescriptor, c.ImageManifestDescriptor) {
					kept.ImageIdentityMixed = true
				}
				continue
			}
			seenServices[key] = len(runtimeServices)
			resolvedIcon := iconcatalog.Resolve(iconCatalog, projects.FindArcaneIconSet(c.Labels))
			runtimeServices = append(runtimeServices, project.RuntimeService{
				Name:            serviceName,
				Image:           imageRef,
				Status:          string(c.State),
				ContainerID:     c.ID,
				ImageID:         c.ImageID,
				ContainerLabels: c.Labels,
				ContainerName:   docker.ContainerNameFromNames(c.Names),

				ImageManifestDescriptor: c.ImageManifestDescriptor,
				Ports:                   projects.FormatDockerPorts(c.Ports),
				IconLightURL:            resolvedIcon.IconLightURL,
				IconDarkURL:             resolvedIcon.IconDarkURL,
			})
		}
		imageRefs := projects.ImageRefsFromRuntimeServices(runtimeServices)
		checkServices := make([]project.RuntimeService, 0, len(projectContainers))
		for _, c := range projectContainers {
			checkServices = append(checkServices, project.RuntimeService{
				Name: docker.ComposeServiceLabel(c.Labels), ContainerID: c.ID, Image: c.Image, ImageID: c.ImageID, ContainerLabels: c.Labels,
				Status: string(c.State), ExitCode: containerExitCode(c),
			})
		}
		updateInfo := s.summarizeRuns(imageRefs, checkServices, scoped)
		if updateInfo == nil || !updateInfo.HasUpdate {
			continue
		}

		serviceCount, runningCount := len(runtimeServices), len(runningGroups)
		status := ProjectStatus(checkServices)
		if serviceCount == 0 {
			status = project.StatusUnknown
		} else if status == project.StatusUnknown {
			status = project.StatusStopped
		}

		lastCheckedAt := ""
		if updateInfo.LastCheckedAt != nil {
			lastCheckedAt = updateInfo.LastCheckedAt.Format(time.RFC3339)
		}

		rows = append(rows, project.Details{
			ID:                 "compose:" + projectName,
			Name:               projectName,
			ComposeProjectName: projectName,
			Path:               "",
			Status:             status,
			ServiceCount:       serviceCount,
			RunningCount:       runningCount,
			IsDiscovered:       true,
			CreatedAt:          lastCheckedAt,
			UpdatedAt:          lastCheckedAt,
			RuntimeServices:    runtimeServices,
			UpdateInfo:         updateInfo,
		})
	}

	return rows
}

func ApplyProjectTagsDBFilter(query *gorm.DB, filterValue string) *gorm.DB {
	var names []string
	for value := range strings.SplitSeq(filterValue, ",") {
		if normalized, err := projects.NormalizeProjectTag(value); err == nil {
			names = append(names, normalized)
		}
	}
	names = kit.Unique(names)
	if len(names) == 0 {
		return query
	}
	return query.Where("EXISTS (SELECT 1 FROM project_tags WHERE project_tags.project_id = projects.id AND project_tags.name IN ?)", names)
}

func GroupComposeContainersByProject(containers []container.Summary) map[string][]container.Summary {
	containersByProject := make(map[string][]container.Summary)
	for _, c := range containers {
		projectName := docker.ComposeProjectLabel(c.Labels)
		if projectName != "" {
			containersByProject[projectName] = append(containersByProject[projectName], c)
		}
	}
	return containersByProject
}

// Page searches, orders and paginates rows by their derived fields and returns
// the page indexes of tracked rows still needing enrichment.
func Page(items []project.Details, params pagination.QueryParams, tracked func(id string) bool) (pagination.FilterResult[project.Details], []int) {
	// Tags are filtered in the database query.
	if _, exists := params.Filters["tags"]; exists {
		params.Filters = maps.Clone(params.Filters)
		delete(params.Filters, "tags")
	}
	config := pagination.Config[project.Details]{
		SearchAccessors: []pagination.SearchAccessor[project.Details]{
			func(p project.Details) (string, error) { return p.Name, nil },
			func(p project.Details) (string, error) { return p.Path, nil },
			func(p project.Details) (string, error) { return p.RelativePath, nil },
			func(p project.Details) (string, error) { return p.Status, nil },
			func(p project.Details) (string, error) { return p.DirName, nil },
			func(p project.Details) (string, error) {
				names := make([]string, 0, len(p.Tags))
				for _, tag := range p.Tags {
					names = append(names, tag.Name)
				}
				return strings.Join(names, " "), nil
			},
		},
		SortBindings: []pagination.SortBinding[project.Details]{
			{Key: "name", Fn: func(a, b project.Details) int { return strings.Compare(a.Name, b.Name) }},
			{Key: "status", Fn: func(a, b project.Details) int { return strings.Compare(a.Status, b.Status) }},
			{Key: "serviceCount", Fn: func(a, b project.Details) int { return cmp.Compare(a.ServiceCount, b.ServiceCount) }},
			{Key: "path", Fn: func(a, b project.Details) int { return strings.Compare(a.RelativePath, b.RelativePath) }},
			{
				Key: "createdAt",
				Fn: func(a, b project.Details) int {
					at, aerr := time.Parse(time.RFC3339, a.CreatedAt)
					bt, berr := time.Parse(time.RFC3339, b.CreatedAt)
					if aerr != nil || berr != nil {
						return strings.Compare(a.CreatedAt, b.CreatedAt)
					}
					return at.Compare(bt)
				},
			},
		},
		FilterAccessors: []pagination.FilterAccessor[project.Details]{
			{
				Key: "status",
				Fn: func(p project.Details, filterValue string) bool {
					return strings.EqualFold(strings.TrimSpace(p.Status), strings.TrimSpace(filterValue))
				},
			},
			{
				Key: "updates",
				Fn: func(p project.Details, filterValue string) bool {
					status := "unknown"
					if p.UpdateInfo != nil && strings.TrimSpace(p.UpdateInfo.Status) != "" {
						status = p.UpdateInfo.Status
					}
					return strings.EqualFold(strings.TrimSpace(status), strings.TrimSpace(filterValue))
				},
			},
			{
				Key: "archived",
				Fn: func(p project.Details, filterValue string) bool {
					if strings.EqualFold(strings.TrimSpace(filterValue), "all") {
						return true
					}
					archived, _ := kit.ParseBool(filterValue)
					return p.IsArchived == archived
				},
			},
			{
				Key:     "label",
				NoSplit: true,
				Fn: func(p project.Details, filterValue string) bool {
					key, value, hasValue := strings.Cut(filterValue, "=")
					key = strings.TrimSpace(key)
					if key == "" {
						return true
					}
					for _, service := range p.RuntimeServices {
						if actual, ok := service.ContainerLabels[key]; ok && (!hasValue || actual == value) {
							return true
						}
					}
					return false
				},
			},
		},
	}
	result := config.SearchOrderAndPaginate(items, params)
	pageIndexes := make([]int, 0, len(result.Items))
	for i, item := range result.Items {
		if tracked(item.ID) {
			pageIndexes = append(pageIndexes, i)
		}
	}
	return result, pageIndexes
}

// sameDescriptorPlatformInternal compares canonically (linux/arm64 equals linux/arm64/v8);
// two unknown platforms agree, an unknown and a known one do not.
func sameDescriptorPlatformInternal(a, b *ocispec.Descriptor) bool {
	known := func(d *ocispec.Descriptor) bool {
		return d != nil && d.Platform != nil && d.Platform.OS != "" && d.Platform.Architecture != ""
	}
	if !known(a) || !known(b) {
		return known(a) == known(b)
	}
	return platformmatch.Equal(*a.Platform, *b.Platform)
}
