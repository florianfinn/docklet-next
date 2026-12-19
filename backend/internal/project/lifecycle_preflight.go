// Source: docklet-next/docs/design/images-updates.md
// Revision: 5a7a7ad39c1817a3d222bc84c0cf91d433d48f0d
// Retrieved: 2026-10-25
// License: Apache-2.0
// Deviations: Read-only frozen lifecycle preflight for trusted runtime admission; M18 validated service selection; a partial rebuild of a shared reference is refused; M21 resolves the literal tag of a tag-policy version. M21 #438: candidate scans and verified manifest binding. M34 #548: recorded Compose environment inputs. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence. M60 #844: opt-in owned interpolation updates with executor snapshot proof and file identity guards. M63 #871: per-service preparation events.

package project

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/distribution/reference"
	"github.com/florianfinn/docklet-next/backend/internal/activity/preparation"
	"github.com/florianfinn/docklet-next/backend/internal/image/guard"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"go.getarcane.app/updater"
	"go.getarcane.app/updater/pkg/utils/tagpolicy"
)

func (s *ProjectService) SetLifecycleChecker(check func(context.Context, string) (*projectDTO.UpdateInfo, error)) {
	s.lifecycleCheck = check
}
func lifecycleObserved(snap *life.Snapshot) string {
	images := map[string]any{}
	for key, img := range snap.Services {
		images[key] = []any{img.ContainerID, img.ImageID, img.Present, img.Platform, img.Digest}
	}
	containers := map[string]any{}
	for id, img := range snap.Containers {
		containers[id] = []any{img.Service, img.ImageID, img.ConfigHash, img.OneOff, img.Platform, img.Digest}
	}
	return life.Hash([]any{snap.TargetIdentity, images, containers})
}

// Drift is deployed configuration evidence. Runtime identity remains a separate
// per-admission barrier and cannot make a stopped/exited service undeployed.
func lifecycleConfiguration(snap *life.Snapshot) string {
	bindings := map[string]any{}
	for key, img := range snap.Services {
		bindings[key] = []string{img.Reference, img.ImageID, img.ConfigHash}
	}
	return life.Hash([]any{snap.TargetIdentity, snap.SavedRevision, bindings})
}

func (s *ProjectService) lifecycleCurrent(ctx context.Context, id, registration string) (*Project, *life.Snapshot, error) {
	p, err := s.getMutableProject(ctx, id)
	if err != nil {
		return nil, nil, lifecycleFailure("update.target-not-found")
	}
	snap, err := s.lifecycleInputs(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	snap.RegistrationID = registration
	if err = s.lifecycleObserve(ctx, snap); err != nil {
		return nil, nil, err
	}
	return p, snap, nil
}
func uniqueLifecycleReferences(snapshot *life.Snapshot) error {
	refs := map[string]string{}
	for _, img := range snapshot.Services {
		if !img.Present {
			continue
		}
		if old, ok := refs[img.Reference]; ok && old != img.ImageID {
			return lifecycleFailure("restore.unavailable")
		}
		refs[img.Reference] = img.ImageID
	}
	return nil
}
func (s *ProjectService) PrepareImageLifecycle(ctx context.Context, id, registration string, request dto.LifecycleRequest) (*dto.LifecycleIntent, error) {
	ctx = s.composeInputContext(ctx)
	if err := requireRecordedAttribution(ctx); err != nil {
		return nil, err
	}
	request = request.Clone()
	if !request.VerifiedService() {
		return nil, lifecycleFailure("update.invalid-target")
	}
	services := request.SelectedServices()
	// A restore always covers the whole stack; a service selection has no meaning there.
	if request.PointID != "" && len(request.Services) > 0 {
		return nil, lifecycleFailure("update.invalid-target")
	}
	if request.PointID != "" {
		_, saved, e := s.lifecycleStore().Point(ctx, request.PointID)
		if e == nil {
			if e = s.checkLifecycleExternal(ctx, saved); e != nil {
				return nil, e
			}
		}
	} else if p, e := s.getMutableProject(ctx, id); e == nil {
		baseline, _, e := s.lifecycleStore().Baseline(ctx, &life.Snapshot{TargetID: id, TargetIdentity: targetLifecycleIdentity(p), RegistrationID: registration})
		if e == nil {
			// An unreadable input keeps its honest code; anything else is drift from the baseline.
			if e = s.checkLifecycleExternal(ctx, baseline); lifecycleUnreadableProblem(e) {
				return nil, e
			} else if e != nil {
				return nil, lifecycleFailure("update.config-drift")
			}
		}
	}
	_, current, err := s.lifecycleCurrent(ctx, id, registration)
	if err != nil {
		return nil, err
	}
	if err = lifecycleValidateServiceScope(current, services); err != nil {
		return nil, err
	}
	report := preparation.FromContext(ctx)
	if request.PointID == "" {
		report.Seed(lifecyclePreparationRows(current, services))
	}
	if _, err = lifecycleOrderedModel(current); err != nil {
		return nil, err
	}
	if request.ExpectedRevision == "" || request.ExpectedRevision != current.SavedRevision {
		return nil, lifecycleFailure("update.target-changed")
	}
	// Drift is named before baseline problems: its remedy is what lets the update proceed.
	// A whole-stack update deploys the full model with forced recreation, so every drifted
	// service counts (empty selection).
	if request.PointID == "" {
		if err := s.requireImageDriftAccepted(ctx, id, services, nil, request.DriftUnavailableAccepted); err != nil {
			return nil, err
		}
	}
	intent := &dto.LifecycleIntent{Request: request, TargetIdentity: current.TargetIdentity, SavedRevision: current.SavedRevision, ObservedRevision: lifecycleObserved(current), Selections: []dto.ImageSelection{}}
	if request.PointID != "" {
		point, saved, err := s.lifecycleStore().Point(ctx, request.PointID)
		if err != nil {
			return nil, err
		}
		if _, err = lifecycleOrderedModel(saved); err != nil {
			return nil, err
		}
		if point.TargetID != id || point.TargetIdentity != current.TargetIdentity || point.RegistrationID != registration {
			return nil, lifecycleFailure("restore.unavailable")
		}
		if err := s.checkLifecycleExternal(ctx, saved, current); err != nil {
			return nil, err
		}
		if !lifecycleFilesEqual(saved, current) && !request.ReplaceConfiguration {
			return nil, lifecycleFailure("update.config-drift")
		}
		if err = uniqueLifecycleReferences(saved); err != nil {
			return nil, err
		}
		if err = s.verifyLifecyclePoint(ctx, point, saved); err != nil {
			return nil, err
		}
		intent.PointRevision = point.Revision
		for _, key := range slices.Sorted(maps.Keys(saved.Services)) {
			img := saved.Services[key]
			if !img.Present {
				continue
			}
			intent.Selections = append(intent.Selections, dto.ImageSelection{Service: key, SourceReference: img.Reference, Reference: img.Reference, Digest: img.Digest, ImageID: img.ImageID, Platform: img.Platform, Kind: "restore"})
		}
		if err = s.checkLifecycleSharing(ctx, current, saved); err != nil {
			return nil, err
		}
		return intent, nil
	}
	baseline, revision, err := s.lifecycleStore().Baseline(ctx, current)
	if err != nil {
		return nil, err
	}
	if baseline.SavedRevision != current.SavedRevision {
		return nil, lifecycleFailure("update.config-drift")
	}
	if lifecycleConfiguration(baseline) != lifecycleConfiguration(current) {
		return nil, lifecycleFailure("update.baseline-unavailable")
	}
	if uniqueLifecycleReferences(baseline) != nil {
		return nil, lifecycleFailure("update.baseline-unavailable")
	}
	intent.BaselineRevision = revision
	if s.lifecycleCheck == nil || s.containerRegistryService == nil {
		return nil, lifecycleFailure("update.check-unavailable")
	}
	checked, err := s.lifecycleCheck(ctx, id)
	if err != nil || checked == nil {
		return nil, lifecycleFailure("update.check-unavailable")
	}
	skipped := false
	policySkipped := false
	for _, key := range slices.Sorted(maps.Keys(current.Model.Services)) {
		if !lifecycleServiceSelected(services, key) {
			continue
		}
		img := current.Services[key]
		row, ok := checked.ServiceUpdates[key]
		if !ok || row.UpdateInfo == nil {
			return nil, lifecycleFailure("update.check-unavailable")
		}
		info := row.UpdateInfo
		if !info.HasUpdate {
			if info.Error != "" || info.State == "unknown" || info.State == "error" {
				report.Report(key, dto.PreparationFailed)
				return nil, lifecycleFailure("update.check-unavailable")
			}
			if request.ExpectedManifest == "" {
				report.Report(key, dto.PreparationCurrent)
				continue
			}
		}
		if current.Model.Services[key].Build != nil {
			return nil, bindingFailure(key, "build-service")
		}
		selected := img.Reference
		kind := "rebuild"
		if lifecycleTagPolicyVersion(info, img.Reference, current.Model.Services[key].Labels) {
			if dto.ObservedExecutionFromContext(ctx).Mode == "scheduled" && !imageref.HasExplicitUpdatePolicy(current.Model.Services[key].Labels) {
				skipped = true
				policySkipped = true
				continue
			}
			// Prove the source before registry reselection can hide a binding refusal.
			if current.Model.Services[key].Labels[envWriteLabel] == "true" {
				if err := lifecycleEnvEligibility(current, key, s.lifecycleEnvAutoInject(ctx)); err != nil {
					return nil, err
				}
			} else if _, err := lifecycleVersionFiles(current, []dto.ImageSelection{{Service: key, SourceReference: img.Reference, Reference: img.Reference, Kind: "rebuild"}}); err != nil {
				return nil, err
			}
			tag, err := s.lifecycleSelectedTag(ctx, key, img.Reference, current.Model.Services[key].Labels, info.LatestVersion)
			if err != nil {
				return nil, err
			}
			selected, err = lifecycleVersionReference(key, img.Reference, tag)
			if err != nil {
				return nil, err
			}
			kind = "version"
		}
		if err = lifecycleValidateRebuildSharing(current, []dto.ImageSelection{{Kind: kind, SourceReference: img.Reference}}, services); err != nil {
			return nil, err
		}
		if err = guard.ValidateReference(selected); err != nil {
			return nil, err
		}
		platform, err := identity.ParsePlatform(img.Platform)
		if err != nil {
			return nil, lifecycleFailure("update.check-unavailable")
		}
		report.Report(key, dto.PreparationChecking)
		observation, err := s.containerRegistryService.PlatformImage(ctx, selected, platform.Registry())
		if err != nil {
			report.Report(key, dto.PreparationFailed)
			return nil, err
		}
		if observation.Digest == "" || observation.ConfigDigest == "" {
			report.Report(key, dto.PreparationFailed)
			return nil, lifecycleFailure("update.check-unavailable")
		}
		if request.ExpectedManifest != "" && observation.Digest != request.ExpectedManifest {
			return nil, lifecycleFailure("update.candidate-changed")
		}
		c, e := s.dockerService.GetClient(ctx)
		if e != nil {
			return nil, lifecycleFailure("update.check-unavailable")
		}
		inspected, e := c.ImageInspect(ctx, img.ImageID)
		if e != nil {
			return nil, lifecycleFailure("update.check-unavailable")
		}
		local, e := identity.Resolve(ctx, c, inspected.InspectResponse, img.Platform, nil)
		if e != nil {
			return nil, e
		}
		candidate, e := identity.NewCandidate(observation.Digest, observation.ConfigDigest, platform)
		if e != nil {
			return nil, e
		}
		expected, e := local.Expected(candidate)
		if e != nil {
			return nil, e
		}
		selection := dto.ImageSelection{Service: key, SourceReference: img.Reference, Reference: selected, Digest: observation.Digest, ImageID: expected.String(), Platform: img.Platform, Kind: kind}
		if lifecycleSelectionCurrent(current, selection) {
			report.Report(key, dto.PreparationCurrent)
			skipped = true
			continue
		}
		report.Report(key, dto.PreparationUpdate)
		intent.Selections = append(intent.Selections, selection)
	}
	if len(intent.Selections) == 0 && policySkipped {
		return nil, lifecycleFailure("update.auto-excluded")
	}
	if len(intent.Selections) == 0 && skipped {
		return nil, lifecycleFailure("job.skipped")
	}
	if policySkipped && len(intent.Selections) > 0 {
		intent.Request.Service = ""
		intent.Request.Services = nil
		for _, selection := range intent.Selections {
			intent.Request.Services = append(intent.Request.Services, selection.Service)
		}
		if err = lifecycleValidateServiceScope(current, intent.Request.Services); err != nil {
			return nil, err
		}
	}
	intent, err = filterLifecycleCandidates(ctx, current, intent, func(services []string) error {
		return s.requireImageDriftAccepted(ctx, id, services, nil, intent.Request.DriftUnavailableAccepted)
	})
	if err != nil {
		return nil, err
	}
	if _, err = lifecycleVersionFiles(current, intent.Selections, s.lifecycleEnvAutoInject(ctx)); err != nil {
		return nil, err
	}
	return intent, nil
}

// lifecyclePreparationRows lists the selected services, or every service with an
// image for a whole-stack update, in model order.
func lifecyclePreparationRows(current *life.Snapshot, services []string) []string {
	rows := []string{}
	for _, key := range slices.Sorted(maps.Keys(current.Model.Services)) {
		if lifecycleServiceSelected(services, key) && (len(services) > 0 || strings.TrimSpace(current.Model.Services[key].Image) != "") {
			rows = append(rows, key)
		}
	}
	return rows
}
func immutableLifecycleReference(sel dto.ImageSelection) (string, error) {
	named, err := reference.ParseNormalizedNamed(sel.Reference)
	if err != nil || !strings.HasPrefix(sel.Digest, "sha256:") {
		return "", lifecycleFailure("update.target-changed")
	}
	return reference.TrimNamed(named).String() + "@" + sel.Digest, nil
}

func lifecycleVersionReference(service, source, version string) (string, error) {
	if refusal := referenceBindingFailure(service, source); refusal != nil {
		return "", refusal
	}
	base := source
	if colon := strings.LastIndex(source, ":"); colon > strings.LastIndex(source, "/") {
		base = source[:colon]
	}
	selected := base + ":" + version
	if guard.ValidateReference(selected) != nil {
		return "", bindingFailure(service, "unparsable")
	}
	return selected, nil
}

// lifecycleSelectedTag resolves the literal tag behind a checked tag-policy
// version: observations carry the selected version, execution needs the tag,
// including a pattern's surrounding text or a "v". A different selection than
// the checked version is refused rather than installed.
func (s *ProjectService) lifecycleSelectedTag(ctx context.Context, service, ref string, labels map[string]string, version string) (string, error) {
	policy, err := tagpolicy.Resolve(ref, updater.DefaultLabelPolicy().TagPolicy(labels))
	if err != nil {
		return "", lifecycleFailure("update.check-unavailable")
	}
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return "", bindingFailure(service, "unparsable")
	}
	tagged, ok := named.(reference.Tagged)
	if !ok {
		return "", bindingFailure(service, "unparsable")
	}
	// The tag list is this service's own registry lookup: report it like the platform lookup.
	report := preparation.FromContext(ctx)
	report.Report(service, dto.PreparationChecking)
	tags, err := s.containerRegistryService.ListImageTags(ctx, ref, nil)
	if err != nil {
		report.Report(service, dto.PreparationFailed)
		return "", lifecycleFailure("update.check-unavailable")
	}
	selected, err := tagpolicy.Select(tagged.Tag(), tags, policy)
	if err != nil {
		return "", lifecycleFailure("update.check-unavailable")
	}
	selectedVersion, err := tagpolicy.Version(selected, policy)
	if err != nil || strings.TrimPrefix(selectedVersion, "v") != strings.TrimPrefix(version, "v") {
		return "", lifecycleFailure("update.target-changed")
	}
	return selected, nil
}

// Only a tag-policy version moves the reference; without one the candidate is
// the same reference and a newer version label is a rebuild.
func lifecycleTagPolicyVersion(info *imageDTO.UpdateInfo, ref string, labels map[string]string) bool {
	if info.State != "version" || info.LatestVersion == "" {
		return false
	}
	policy, err := tagpolicy.Resolve(ref, updater.DefaultLabelPolicy().TagPolicy(labels))
	return err == nil && policy.Strategy != "digest"
}
