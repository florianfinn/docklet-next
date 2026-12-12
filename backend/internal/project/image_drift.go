// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original shared image drift producer and admission guard.

package project

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/containerd/errdefs"
	reference "github.com/distribution/reference"
	projectdetails "github.com/florianfinn/docklet-next/backend/internal/project/children/details"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/client"
	"go.getarcane.app/updater/refs"
	"go.yaml.in/yaml/v4"
	"gorm.io/gorm"
)

type serviceImageDrift struct {
	References []string
	Truncated  bool
}

func normalizedDriftReference(value string) string {
	named, err := reference.ParseNormalizedNamed(strings.TrimSpace(value))
	if err != nil {
		return value
	}
	return reference.TagNameOnly(named).String()
}

// imageDrift is shared by inventory and all Compose-up admission paths. Failed
// live observations propagate to guards; inventory callers omit the projection.
func (s *ProjectService) imageDrift(ctx context.Context, p *Project, model *compose.Project) (result map[string]serviceImageDrift, observationErr error) {
	defer func() {
		if observationErr != nil && !errors.Is(observationErr, context.Canceled) && !errors.Is(observationErr, context.DeadlineExceeded) {
			level := slog.LevelWarn
			if ctx.Value(driftInventoryKey{}) != nil {
				level = slog.LevelDebug
			}
			slog.Log(ctx, level, "image drift observation failed", "projectId", p.ID, "error", observationErr)
			observationErr = imageDTO.Failure("compose.env-attribution-unavailable", 503)
		}
	}()
	result = map[string]serviceImageDrift{}
	if model == nil || len(model.ComposeFiles) == 0 {
		return result, nil
	}
	source, err := os.ReadFile(model.ComposeFiles[0])
	if err != nil {
		return nil, err
	}
	var document yaml.Node
	if err = yaml.Unmarshal(source, &document); err != nil {
		return nil, err
	}
	if len(document.Content) != 1 {
		return result, nil
	}
	variables := map[string]bool{}
	baselineInputs := map[string]bool{}
	services := lifecycleYAMLField(document.Content[0], "services", 0)
	for name := range model.Services {
		node := lifecycleYAMLField(lifecycleYAMLField(services, name, 0), "image", 0)
		if node != nil && node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		if node != nil {
			if imageUsesInterpolation(node.Value) {
				variables[name] = true
				baselineInputs[name] = imageInterpolationLoaded(model, node.Value)
			}
		}
	}
	if len(variables) == 0 {
		return result, nil
	}
	if s.dockerService == nil {
		return nil, errors.New("container client unavailable for image drift observation")
	}
	baseline := map[string]string{}
	if s.db != nil && s.db.Migrator().HasTable(&life.Baseline{}) {
		var row life.Baseline
		err = s.db.WithContext(ctx).First(&row, "target_id = ?", p.ID).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if err == nil && row.TargetIdentity == targetLifecycleIdentity(p) {
			saved, e := life.Open(row.Payload)
			if e != nil {
				return nil, e
			}
			for name, image := range saved.Services {
				baseline[name] = normalizedDriftReference(image.Reference)
			}
		}
	}
	c, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.driftContainers(ctx)
	if err != nil {
		return nil, err
	}
	members, err := s.projectContainers(ctx, *p, items)
	if err != nil {
		return nil, err
	}
	distinct := map[string]map[string]bool{}
	drifted := map[string]bool{}
	for _, item := range members {
		name := item.Labels["com.docker.compose.service"]
		svc, exists := model.Services[name]
		if !exists || !variables[name] || strings.EqualFold(item.Labels["com.docker.compose.oneoff"], "true") {
			continue
		}
		running := item.Image
		if refs.IsImageIDLikeReference(running) {
			inspected, e := c.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
			if e != nil {
				return nil, e
			}
			if inspected.Container.Config == nil {
				continue
			}
			running = inspected.Container.Config.Image
		}
		if running == "" || refs.IsImageIDLikeReference(running) {
			continue
		}
		normalized := normalizedDriftReference(running)
		if normalized != normalizedDriftReference(svc.Image) && (!baselineInputs[name] || normalized != baseline[name]) {
			drifted[name] = true
		}
		if distinct[name] == nil {
			distinct[name] = map[string]bool{}
		}
		distinct[name][running] = true
	}
	for name, values := range distinct {
		if !drifted[name] {
			continue
		}
		refs := make([]string, 0, len(values))
		for value := range values {
			refs = append(refs, value)
		}
		slices.Sort(refs)
		truncated := len(refs) > 4
		if truncated {
			refs = refs[:4]
		}
		result[name] = serviceImageDrift{refs, truncated}
	}
	return result, nil
}

// A baseline proves an intentional edit only while every substitution uses a
// value from the model's loaded interpolation inputs, rather than a fallback.
func imageInterpolationLoaded(model *compose.Project, expression string) bool {
	tokens, valid := imageSubstitutions(expression)
	if !valid || len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		source := effectiveInterpolationSource(&life.Snapshot{Model: model}, expression, token.variable)
		if source.External || source.Path == "" || source.State != "assigned" && source.State != "empty" || token.operator == "+" || token.operator == ":+" {
			return false
		}
	}
	return true
}

func (s *ProjectService) requireImageDriftAccepted(ctx context.Context, id string, services []string, accepted []dto.ImageDriftAcceptance) error {
	// Project and Compose errors keep their own classified meaning.
	p, err := s.getMutableProject(ctx, id)
	if err != nil {
		return err
	}
	model, _, err := s.loadComposeProjectForProject(ctx, p, nil)
	if err != nil {
		return err
	}
	// A selection enables its profiles; those services join the full model for the check.
	if len(services) > 0 {
		selected, _, err := s.loadComposeProjectForProject(ctx, p, nil, services...)
		if err != nil {
			return err
		}
		for name, svc := range selected.Services {
			if _, ok := model.Services[name]; !ok {
				model.Services[name] = svc
				model.Profiles = append(model.Profiles, svc.Profiles...)
				delete(model.DisabledServices, name)
			}
		}
	}
	drift, err := s.imageDrift(ctx, p, model)
	if err != nil {
		return driftGuardFailure(err, "update.invalid-target", 400)
	}
	if len(services) > 0 {
		if services, err = s.imageDriftAcceptedScope(ctx, model, services); err != nil {
			return err
		}
	}
	return requireDriftRows(drift, services, accepted)
}

func requireDriftRows(drift map[string]serviceImageDrift, services []string, accepted []dto.ImageDriftAcceptance) error {
	for name, row := range drift {
		if len(services) > 0 && !slices.Contains(services, name) {
			continue
		}
		matched := false
		for _, confirmation := range accepted {
			if confirmation.Service != name {
				continue
			}
			values := slices.Clone(confirmation.RunningImageRefs)
			slices.Sort(values)
			values = slices.Compact(values)
			matched = !row.Truncated && slices.Equal(values, row.References)
		}
		if !matched {
			return imageDTO.Failure("compose.image-drift", 409)
		}
	}
	return nil
}

// imageDriftScope is the one rule for which services a selected Compose up may recreate:
// the selection with its depends_on dependencies (Compose recreates diverged ones), every
// service depending on a member with restart: true, and namespace dependents, to a fixpoint.
// An empty selection means the whole stack.
func (s *ProjectService) imageDriftScope(ctx context.Context, model *compose.Project, services []string) ([]string, error) {
	scope := slices.Clone(services)
	for {
		before := len(scope)
		selected, err := projects.SelectServices(model, scope)
		if err != nil {
			return nil, err
		}
		for name := range selected.Services {
			if !slices.Contains(scope, name) {
				scope = append(scope, name)
			}
		}
		for name, svc := range model.Services {
			for dependency, condition := range svc.DependsOn {
				if condition.Restart && slices.Contains(scope, dependency) && !slices.Contains(scope, name) {
					scope = append(scope, name)
				}
			}
		}
		dependents, stopped := s.deployment.NamespaceDependents(ctx, model, scope)
		for _, name := range slices.Concat(dependents, stopped) {
			if !slices.Contains(scope, name) {
				scope = append(scope, name)
			}
		}
		if len(scope) == before {
			return scope, nil
		}
	}
}

func (s *ProjectService) attachImageDrift(ctx context.Context, p *Project, model *compose.Project, summary **dto.UpdateInfo) {
	ctx = context.WithValue(ctx, driftInventoryKey{}, true)
	drift, err := s.imageDrift(ctx, p, model)
	if err != nil || len(drift) == 0 || *summary == nil {
		return
	}
	value := *summary
	for name, row := range drift {
		entry, exists := value.ServiceUpdates[name]
		if !exists {
			continue
		}
		entry.UpdateInfo = nil
		entry.RunningImageRefs = row.References
		entry.RunningImageRefsTruncated = row.Truncated
		entry.DefinitionImageBuild = s.definitionImageBuild(ctx, model.Services[name])
		value.ServiceUpdates[name] = entry
	}
	// Recompute aggregate checks from the remaining services so drift never counts.
	services := []compose.ServiceConfig{}
	checks := map[string]*imageDTO.UpdateInfo{}
	runtime := []dto.RuntimeService{}
	unknown := map[string]bool{}
	for name, entry := range value.ServiceUpdates {
		if len(entry.RunningImageRefs) > 0 {
			continue
		}
		services = append(services, compose.ServiceConfig{Name: name, Image: entry.ImageRef})
		checks[name] = entry.UpdateInfo
		runtime = append(runtime, dto.RuntimeService{ContainerID: name, Image: entry.ImageRef})
		if entry.UpdateInfo == nil {
			unknown[entry.ImageRef] = true
		}
	}
	merged := projectdetails.MergeProjectContainerUpdateInfo(nil, runtime, checks)
	for ref := range unknown {
		if info := merged[ref]; info == nil || !info.HasUpdate {
			delete(merged, ref)
		}
	}
	fresh := buildUpdateInfoSummary(projectImageRefs(services), merged)
	fresh.PolicyCode = value.PolicyCode
	fresh.ServiceUpdates = value.ServiceUpdates
	*summary = fresh
}

// definitionImageBuild reports a definition image missing on this host for a service with a
// build section: a deploy may then build it from source instead of reusing the running images.
// Observation failures report false; the inventory stays best effort.
func (s *ProjectService) definitionImageBuild(ctx context.Context, svc compose.ServiceConfig) bool {
	if svc.Build == nil || svc.Image == "" || s.dockerService == nil {
		return false
	}
	c, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return false
	}
	_, err = c.ImageInspect(ctx, svc.Image)
	return errdefs.IsNotFound(err)
}

func projectImageRefs(services []compose.ServiceConfig) []string {
	values := []string{}
	for _, svc := range services {
		values = append(values, svc.Image)
	}
	slices.Sort(values)
	return slices.Compact(values)
}

// Cancellation remains distinguishable from a typed admission refusal.
func driftGuardFailure(err error, code string, status int) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return imageDTO.Neutral(err, code, status)
}

func (s *ProjectService) imageDriftAcceptedScope(ctx context.Context, model *compose.Project, services []string) ([]string, error) {
	scope, err := s.imageDriftScope(ctx, model, services)
	if err != nil {
		return nil, driftGuardFailure(err, "update.invalid-target", 400)
	}
	return scope, nil
}
