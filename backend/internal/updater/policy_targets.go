// Source: docklet-next/issues/341
// Revision: 89f69980c01d08714ce96c49365fb19065e3d6ba
// Retrieved: 2026-11-04
// License: Apache-2.0
// Deviations: Original complete inventory reads and read-only eligible target projection; #634 image-level fallback without build facts; #647 only on a proven equal platform; #747 one hub-local container list per untracked observation pass.

package updater

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	containers "github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"github.com/florianfinn/docklet-next/backend/pkg/pagination"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"github.com/florianfinn/docklet-next/types/base"
	containerDTO "github.com/florianfinn/docklet-next/types/container"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"go.getarcane.app/updater/refs"
)

type updateTarget struct {
	Kind, ID, Name, ContainerID, ImageRef, Platform string
	Eligible, AutoExcluded, ObserveLocal            bool
	// ExplicitPolicy: the container carries an update label that permits automatic versions (K-1).
	ExplicitPolicy bool
}

func (p *imagePolicyService) findContainerTarget(ctx context.Context, env, name string) (updateTarget, error) {
	if p.ports.targets == nil {
		return updateTarget{}, imageDTO.Failure("update.check-unavailable", 503)
	}
	rows, err := p.ports.targets(ctx, env)
	if err != nil {
		return updateTarget{}, err
	}
	for _, row := range rows {
		if row.Kind == "container" && row.ID == name {
			if !row.Eligible {
				return row, imageDTO.Failure("container.origin-locked", 409)
			}
			return row, nil
		}
	}
	return updateTarget{}, imageDTO.Failure("update.target-not-found", 404)
}

func completeInventory[T any](response base.Paginated[T]) bool {
	return response.Success && response.Data != nil && response.Pagination.CurrentPage == 1 && response.Pagination.TotalPages == 1 && response.Pagination.TotalItems == int64(len(response.Data))
}

func (s *UpdaterService) policyTargets(envs *environment.EnvironmentService, service *containers.ContainerService) func(context.Context, string) ([]updateTarget, error) {
	return func(ctx context.Context, env string) ([]updateTarget, error) {
		var stacks base.Paginated[projectDTO.Details]
		var inventory base.Paginated[containerDTO.Summary]
		if env == "0" {
			if service == nil || s.deps.Projects == nil {
				return nil, imageDTO.Failure("update.check-unavailable", 503)
			}
			params := pagination.QueryParams{Params: pagination.Params{Start: 0, Limit: -1}, Filters: map[string]string{"archived": "all"}}
			projects, page, err := s.deps.Projects.ListProjects(ctx, params)
			if err != nil {
				return nil, err
			}
			stacks = base.Paginated[projectDTO.Details]{Success: true, Data: projects, Pagination: base.PaginationResponse{TotalItems: page.TotalItems, CurrentPage: page.CurrentPage, TotalPages: page.TotalPages}}
			rows, err := service.ListContainersPaginated(ctx, pagination.QueryParams{Params: pagination.Params{Start: 0, Limit: -1}}, true, false, true, "")
			if err != nil {
				return nil, err
			}
			inventory = base.Paginated[containerDTO.Summary]{Success: true, Data: rows.Items, Pagination: base.PaginationResponse{TotalItems: rows.Pagination.TotalItems, CurrentPage: rows.Pagination.CurrentPage, TotalPages: rows.Pagination.TotalPages}}
			if stacks.Data == nil {
				stacks.Data = []projectDTO.Details{}
			}
			if inventory.Data == nil {
				inventory.Data = []containerDTO.Summary{}
			}
		} else {
			if envs == nil {
				return nil, imageDTO.Failure("update.check-unavailable", 503)
			}
			if err := envs.ProxyJSONRequest(ctx, env, http.MethodGet, "/api/environments/0/projects?start=0&limit=-1&archived=all", nil, &stacks); err != nil {
				return nil, err
			}
			if err := envs.ProxyJSONRequest(ctx, env, http.MethodGet, "/api/environments/0/containers?start=0&limit=-1&includeHidden=true", nil, &inventory); err != nil {
				return nil, err
			}
		}
		if !completeInventory(stacks) || !completeInventory(inventory) {
			return nil, imageDTO.Failure("update.check-unavailable", 503)
		}
		if service != nil {
			body, err := json.Marshal(inventory)
			if err != nil {
				return nil, err
			}
			body, err = service.OverlayInventory(ctx, env, body)
			if err != nil {
				return nil, err
			}
			var overlaid base.Paginated[containerDTO.Summary]
			if err := json.Unmarshal(body, &overlaid); err != nil {
				return nil, err
			}
			inventory = overlaid
		}
		return projectUpdateTargets(stacks.Data, inventory.Data)
	}
}

type containerCheckResult struct {
	*projectDTO.UpdateInfo
	PlatformMismatch bool
}

func containerCheckProjection(target updateTarget, response *checkDTO.Response) (*projectDTO.UpdateInfo, error) {
	result, err := projectContainerCheck(target, response)
	return result.UpdateInfo, err
}

func projectContainerCheck(target updateTarget, response *checkDTO.Response) (containerCheckResult, error) {
	if response == nil {
		return containerCheckResult{}, imageDTO.Failure("update.check-unavailable", 503)
	}
	// The image-level observation names no build of this container. A container
	// with a known platform (containerd descriptor) takes its state only when the
	// observed platform is equal; without one the image ID names a single build.
	info := imageCheckInfo(response)
	info.CurrentCreated, info.LatestCreated = nil, nil
	info.LatestManifest = ""
	mismatch := imageupdate.KnownPlatform(target.Platform) && imageupdate.KnownPlatform(response.Platform) && !imageupdate.SamePlatform(target.Platform, response.Platform)
	if imageupdate.KnownPlatform(target.Platform) && response.Platform != "" && !imageupdate.SamePlatform(target.Platform, response.Platform) {
		info.State = "unknown"
		info.HasUpdate = false
		info.Code = "update.check-unavailable"
	}
	if one := response.ContainerUpdates[target.ContainerID]; one != nil {
		info = imageCheckInfo(one)
		// A consumer refusal (`unknown`) observes nothing; only a real container result replaces the proven mismatch.
		mismatch = mismatch && one.State == "unknown"
	}
	status := "up_to_date"
	if info.HasUpdate {
		status = "has_update"
	}
	if info.State == "unknown" || info.State == "error" || info.State == "unchecked" {
		status = "unknown"
	}
	return containerCheckResult{UpdateInfo: &projectDTO.UpdateInfo{Status: status, HasUpdate: info.HasUpdate, ServiceUpdates: map[string]projectDTO.ServiceUpdateInfo{target.Name: {ImageRef: target.ImageRef, UpdateInfo: info}}}, PlatformMismatch: mismatch}, nil
}

func (s *UpdaterService) policyContainerCheck(envs *environment.EnvironmentService) func(context.Context, string, updateTarget) (*projectDTO.UpdateInfo, error) {
	check := s.manualPolicyContainerCheck(envs)
	return func(ctx context.Context, env string, target updateTarget) (*projectDTO.UpdateInfo, error) {
		result, err := check(ctx, env, target)
		return result.UpdateInfo, err
	}
}

func (s *UpdaterService) manualPolicyContainerCheck(envs *environment.EnvironmentService) func(context.Context, string, updateTarget) (containerCheckResult, error) {
	return func(ctx context.Context, env string, target updateTarget) (containerCheckResult, error) {
		var result *checkDTO.Response
		if env == "0" {
			var err error
			result, err = s.deps.ImageUpdates.ReadUpdateInfo(ctx, target.ImageRef)
			if err != nil {
				return containerCheckResult{}, err
			}
		} else {
			var out base.ApiResponse[checkDTO.Response]
			if err := envs.ProxyJSONRequest(ctx, env, http.MethodGet, "/api/environments/0/image-updates/check?imageRef="+url.QueryEscape(target.ImageRef), nil, &out); err != nil {
				return containerCheckResult{}, err
			}
			if !out.Success {
				return containerCheckResult{}, imageDTO.Failure("update.check-unavailable", 503)
			}
			result = &out.Data
		}
		return projectContainerCheck(target, result)
	}
}

func (s *UpdaterService) ListImagePolicies(ctx context.Context, env string) ([]dto.AutoUpdatePolicy, error) {
	p, err := s.hubPolicies()
	if err != nil {
		return nil, err
	}
	targets, err := p.ports.targets(ctx, env)
	if err != nil {
		return nil, err
	}
	reg, err := p.ports.host(ctx, env)
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, target := range targets {
		if target.Eligible {
			present[target.Kind+"\x00"+target.ID] = true
		}
	}
	if err := p.store.PruneAbsent(ctx, env, reg, present, time.Now().UTC()); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []dto.AutoUpdatePolicy{}
	for _, target := range targets {
		if !target.Eligible {
			continue
		}
		// A list does not resolve default stack identities: one baseline projection per stack made it scale with
		// the host's stacks; the single policy read (GetImagePolicy) still resolves it.
		row, err := s.imagePolicy(ctx, env, target.ID, false, target.Kind)
		if err != nil {
			return nil, err
		}
		row.TargetName, row.TargetMissing = target.Name, false
		out = append(out, row)
		seen[target.Kind+"\x00"+target.ID] = true
	}
	rows, err := s.ScheduledUpdatePolicies(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.EnvironmentID != env || seen[row.TargetKind+"\x00"+row.TargetID] {
			continue
		}
		one, err := s.imagePolicy(ctx, env, row.TargetID, false, row.TargetKind)
		if err != nil {
			return nil, err
		}
		one.TargetMissing = true
		out = append(out, one)
	}
	return out, nil
}

func imageCheckInfo(r *checkDTO.Response) *imageDTO.UpdateInfo {
	return &imageDTO.UpdateInfo{State: r.State, CheckedAt: r.CheckedAt, ImageRef: r.ImageRef, Platform: r.Platform, AuthState: r.AuthState, Code: r.Code, HasUpdate: r.HasUpdate, CurrentVersion: r.CurrentVersion, LatestVersion: r.LatestVersion, CurrentCreated: r.CurrentCreated, LatestCreated: r.LatestCreated, CurrentDigest: r.CurrentDigest, LatestDigest: r.LatestDigest, LatestManifest: r.LatestManifest}
}

func projectUpdateTargets(stacks []projectDTO.Details, inventory []containerDTO.Summary) ([]updateTarget, error) {
	out := make([]updateTarget, 0, len(stacks)+len(inventory))
	tracked := make(map[string]bool, len(stacks))
	for _, stack := range stacks {
		tracked[projects.NormalizeProjectName(cmp.Or(stack.ComposeProjectName, stack.Name))] = true
		out = append(out, updateTarget{Kind: "stack", ID: stack.ID, Name: stack.Name, Eligible: true})
	}
	for _, row := range inventory {
		if len(row.Names) == 0 || row.ID == "" {
			return nil, imageDTO.Failure("update.check-unavailable", 503)
		}
		name := strings.TrimPrefix(row.Names[0], "/")
		composeName := projects.NormalizeProjectName(row.Labels["com.docker.compose.project"])
		observeLocal := row.Origin == containerDTO.OriginCompose && composeName != "" && !tracked[composeName] && row.Image != row.ImageID && !imageref.IsUpdateCheckDisabled(row.Labels)
		out = append(out, updateTarget{Kind: "container", ID: name, Name: name, ContainerID: row.ID, ImageRef: row.Image, Platform: row.ImagePlatform, Eligible: row.Origin == containerDTO.OriginStandalone && row.OriginSource != containerDTO.OriginUnconfirmed && !row.RedeployDisabled, AutoExcluded: !row.AutoUpdateEnabled, ObserveLocal: observeLocal, ExplicitPolicy: imageref.HasExplicitUpdatePolicy(row.Labels)})
	}
	return out, nil
}

// observeUntrackedComposeImages uses the same inventory as target planning
// without emitting target progress or touching policy state.
func (s *UpdaterService) observeUntrackedComposeImages(ctx context.Context, env string, targets []updateTarget, valid func() bool) {
	if s.deps.ImageUpdates == nil {
		return
	}
	// Hub-local reads list containers once per pass; an agent lists per request.
	ctx = identity.ShareContainerList(ctx)
	seen := map[string]bool{}
	for _, target := range targets {
		if !target.ObserveLocal {
			continue
		}
		ref := refs.NormalizeImageUpdateRef(target.ImageRef)
		if ref == "" || seen[ref] {
			continue
		}
		if ctx.Err() != nil || (valid != nil && !valid()) {
			return
		}
		seen[ref] = true
		if _, err := s.deps.ImageUpdates.ReadHostLocalUpdateInfo(ctx, env, target.ImageRef); err != nil {
			if !errors.Is(err, environment.ErrAgentUpdateRequired) {
				slog.WarnContext(ctx, "untracked Compose image observation failed", "code", policyCode(err, "update.check-unavailable"))
			}
		}
	}
}
