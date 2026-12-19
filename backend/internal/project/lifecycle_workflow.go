// Source: docklet-next/docs/design/images-updates.md
// Revision: 5a7a7ad39c1817a3d222bc84c0cf91d433d48f0d
// Retrieved: 2026-10-25
// License: Apache-2.0
// Deviations: Runtime-owned stack update/restore; mandatory points and exact local images; M18 service-scoped effects and verification. M21 #438: candidate scans and verified manifest binding. M24 observed own-point recovery and committed-effect point visibility. M34 #548: recorded Compose environment inputs. Restore point retention tags recheck the desired beside-stack env files. Verified updates acknowledge the stored update checks they installed. #833: subfolder Compose base in lifecycle capture. M60 #844: opt-in owned interpolation updates with executor snapshot proof and file identity guards.

package project

import (
	"bytes"
	"context"
	"errors"
	compose "github.com/compose-spec/compose-go/v2/types"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projectDTO "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/moby/moby/client"
	"go.getarcane.app/acfs"
	acfstypes "go.getarcane.app/acfs/types"
	"go.getarcane.app/updater/refs"
	"os"
	"path/filepath"
)

func (s *ProjectService) ExecuteImageLifecycle(ctx context.Context, id, run, registration string, intent *dto.LifecycleIntent, actor user.Actor) (result *dto.LifecycleResult, resultErr error) {
	ctx = s.composeInputContext(ctx)
	result = &dto.LifecycleResult{RunID: run, VolumeDataIncluded: false}
	execution := &lifecycleExecution{observed: dto.ObservedExecutionFromContext(ctx).Mode != ""}
	ctx = context.WithValue(ctx, lifecycleExecutionKey{}, execution)
	var rollbackSource, rollbackDesired *life.Snapshot
	selectedImages := false
	// The .env path guards stay open until recovery has written back through them
	// and the run has settled; they close last.
	var envGuards []*envPathGuard
	defer func() {
		defer func() {
			for _, guard := range envGuards {
				guard.close()
			}
		}()
		var uncertain *dto.UncertainImageEffect
		if resultErr != nil && execution.observed && execution.hadEffect && !errors.As(resultErr, &uncertain) {
			if ctx.Err() != nil {
				result.Recovery = &dto.RecoveryResult{Outcome: "interrupted"}
			} else {
				execution.recoveryRan = true
				if err := s.recoverOwnPoint(ctx, run, registration, execution, rollbackDesired, actor, result); err != nil {
					resultErr = err
				}
			}
		}
		if resultErr != nil && selectedImages && !execution.recoveryRan && (!execution.observed || ctx.Err() == nil && !lifecycleUncertain(resultErr)) && intent != nil && intent.Request.PointID == "" {
			if err := s.reconcileFailedRebuild(context.WithoutCancel(ctx), run, rollbackSource, rollbackDesired, intent.Selections); err != nil {
				resultErr = &dto.UncertainImageEffect{Cause: err}
			}
		}
		if !execution.hadEffect {
			result.RestorePointID = ""
		}
		if resultErr != nil && result.RestorePointID != "" {
			if err := s.lifecycleStore().FailedAttempt(context.WithoutCancel(ctx), result.RestorePointID); err != nil {
				resultErr = &dto.UncertainImageEffect{Cause: err}
			}
		}
		if execution.observed {
			if errors.As(resultErr, &uncertain) {
				result.Recovery = nil
			} else if result.Recovery == nil {
				result.Recovery = &dto.RecoveryResult{Outcome: "not-needed"}
			}
		}
		if resultErr != nil {
			result.HTTPStatus = imageDTO.Neutral(resultErr, "update.deploy-failed", 500).Status
			result.Code = imageDTO.Neutral(resultErr, "update.deploy-failed", 500).Problem.Code
		}
		s.recordLifecycleResult(context.WithoutCancel(ctx), run, result)
	}()
	if err := requireRecordedAttribution(ctx); err != nil {
		return result, err
	}
	if actor.ID == "" || actor.ID == user.SystemUser.ID {
		return result, lifecycleFailure("update.invalid-target")
	}
	if err := s.checkIntentExternal(ctx, id, registration, intent); err != nil {
		return result, err
	}
	p, current, err := s.lifecycleCurrent(ctx, id, registration)
	if err != nil {
		return result, err
	}
	if intent == nil || current.TargetIdentity != intent.TargetIdentity || current.SavedRevision != intent.SavedRevision || lifecycleObserved(current) != intent.ObservedRevision {
		return result, lifecycleFailure("update.target-changed")
	}
	if !intent.Request.VerifiedService() {
		return result, lifecycleFailure("update.invalid-target")
	}
	intent, err = filterLifecycleCandidates(ctx, current, intent, func(services []string) error {
		return s.requireImageDriftAccepted(ctx, id, services, nil, intent.Request.DriftUnavailableAccepted)
	})
	if err != nil {
		return result, err
	}
	services := intent.Request.SelectedServices()
	if err := s.verifyExpectedCandidate(ctx, intent); err != nil {
		return result, err
	}
	if intent.Request.PointID != "" {
		services = nil // Restore points always describe the complete stack.
	}
	if err = lifecycleValidateServiceScope(current, services); err != nil {
		return result, err
	}
	for _, selection := range intent.Selections {
		if !lifecycleServiceSelected(services, selection.Service) {
			return result, lifecycleFailure("update.invalid-target")
		}
	}
	selections, err := lifecycleExecutableSelections(current, intent.Selections, intent.Request.PointID != "")
	if err != nil {
		return result, err
	}
	owned := *intent
	owned.Selections = selections
	intent = &owned
	if err = appliedStackCandidates(ctx, intent.Selections, result); err != nil {
		return result, err
	}

	if err = s.preflightLifecycleWrites(ctx, p, current); err != nil {
		return result, err
	}
	var desired, source *life.Snapshot
	source = current
	state := "partial-source"
	store := s.lifecycleStore()
	if intent.Request.PointID != "" {
		point, saved, e := store.Point(ctx, intent.Request.PointID)
		if e != nil {
			return result, e
		}
		if point.TargetID != id || point.TargetIdentity != current.TargetIdentity || point.RegistrationID != registration || point.Revision != intent.PointRevision {
			return result, lifecycleFailure("restore.unavailable")
		}
		if err := s.checkLifecycleExternal(ctx, current, saved); err != nil {
			return result, err
		}
		if !lifecycleFilesEqual(current, saved) && !intent.Request.ReplaceConfiguration {
			return result, lifecycleFailure("update.config-drift")
		}
		if err = uniqueLifecycleReferences(saved); err != nil {
			return result, err
		}
		if err = s.preflightLifecycleWrites(ctx, p, saved); err != nil {
			return result, err
		}
		desired = saved
		if baseline, _, e := store.Baseline(ctx, current); e == nil && baseline.SavedRevision == current.SavedRevision && lifecycleConfiguration(baseline) == lifecycleConfiguration(current) {
			state = "settled"
		}
	} else {
		baseline, revision, e := store.Baseline(ctx, current)
		if e != nil {
			return result, e
		}
		if revision != intent.BaselineRevision || baseline.SavedRevision != current.SavedRevision {
			return result, lifecycleFailure("update.config-drift")
		}
		if lifecycleConfiguration(baseline) != lifecycleConfiguration(current) {
			return result, lifecycleFailure("update.baseline-unavailable")
		}
		if len(intent.Selections) == 0 {
			return result, nil
		}
		state = "settled"
		desired, err = lifecycleVersionFiles(current, intent.Selections, s.lifecycleEnvAutoInject(ctx))
		if err != nil {
			return result, err
		}
		// Only an env rewrite acquires the no-link descriptor guard. Captured restore
		// inputs continue through the confined lifecycle writer without this opt-in rule.
		for _, file := range desired.Files {
			if file.Path != ".env" {
				continue
			}
			unchanged := false
			for _, old := range current.Files {
				if old.Path == file.Path && old.Present == file.Present && bytes.Equal(old.Content, file.Content) {
					unchanged = true
				}
			}
			if unchanged {
				continue
			}
			guard, e := openEnvPath(p.Path, true)
			if e != nil {
				return result, e
			}
			envGuards = append(envGuards, guard)
			ctx = context.WithValue(ctx, envPathGuardKey{}, guard)
		}
		// Apply the active configuration even if an init service has exited or
		// its container was removed. The pre-point retains actual source state.
		for key, img := range desired.Services {
			if !lifecycleServiceSelected(services, key) {
				continue
			}
			img.Present = true
			desired.Services[key] = img
		}
	}
	if _, err = lifecycleOrderedModel(desired); err != nil {
		return result, err
	}
	release, err := s.imageService.ImageGuard().Acquire(ctx)
	if err != nil {
		return result, err
	}
	leased := true
	defer func() {
		if leased {
			release()
		}
	}()
	if intent.Request.PointID != "" {
		point, _, e := store.Point(ctx, intent.Request.PointID)
		if e != nil {
			return result, e
		}
		if e = s.verifyLifecyclePoint(ctx, point, desired); e != nil {
			return result, e
		}
		if e = s.checkLifecycleSharing(ctx, current, desired); e != nil {
			return result, e
		}
	}
	// Refresh both identity and source revisions after lease acquisition, before
	// any point/tag/file effect. No source/candidate is rediscovered here.
	if err := s.checkLifecycleExternal(ctx, current, desired); err != nil {
		return result, err
	}
	_, latest, err := s.lifecycleCurrent(ctx, id, registration)
	if err != nil || latest.SavedRevision != current.SavedRevision || lifecycleObserved(latest) != lifecycleObserved(current) {
		return result, lifecycleFailure("update.target-changed")
	}
	source.RunID = run
	point, err := store.Prepare(ctx, source, run, intent.Request.PointID, state)
	if err != nil {
		return result, err
	}
	result.RestorePointID = point.ID
	execution.point = point
	if err = s.lifecyclePinPoint(ctx, point, source, desired); err != nil {
		return result, err
	}
	rollbackSource, rollbackDesired = current, desired
	selectedImages = true
	imageScope := lifecycleImageScope(desired, services)
	lifecycleReportPlan(ctx, desired, services, intent.Request.PointID != "")
	if err = s.lifecycleSelectImages(ctx, run, imageScope, intent.Selections, current.SavedRevision, intent.ObservedRevision); err != nil {
		return result, err
	}
	for key, img := range imageScope.Services {
		desired.Services[key] = img
	}
	release()
	leased = false
	if !lifecycleFilesEqual(current, desired) {
		if err = s.lifecycleEffect(ctx, run); err != nil {
			return result, err
		}
		if err = s.lifecycleWrite(ctx, p, current, desired, actor); err != nil {
			return result, err
		}
	}
	if err := s.checkLifecycleExternal(ctx, current, desired); err != nil {
		return result, err
	}
	fresh, err := s.lifecycleInputs(ctx, p)
	if err != nil {
		return result, err
	}
	if !lifecycleFilesEqual(fresh, desired) || life.Hash(fresh.Model) != life.Hash(desired.Model) {
		return result, lifecycleFailure("update.target-changed")
	}
	// Deploy from actual freshly loaded files, with complete frozen service IDs.
	desired.Model = fresh.Model
	desired.SavedRevision = fresh.SavedRevision
	// Restart dependents join the deploy with their current images: they are
	// verified before any effect and checked after the deploy like the
	// requested services, while image selection stays on the request.
	services, err = lifecycleWithRestartDependents(desired, services, intent.Request.PointID != "")
	if err != nil {
		return result, err
	}
	if err = s.verifyLifecycleReferences(ctx, desired, services...); err != nil {
		return result, err
	}
	if err = store.Invalidate(ctx, id); err != nil {
		return result, lifecycleFailure("update.persistence-failed")
	}
	if err = s.lifecycleEffect(ctx, run); err != nil {
		return result, err
	}
	execution.enteredDeploy = true
	if err = s.deployLifecycle(ctx, desired, intent.Request.PointID != "", current, services...); err != nil {
		if lifecycleUncertain(err) {
			return result, err
		}
		var problem *imageDTO.OperationError
		if errors.As(err, &problem) {
			return result, problem
		}
		code := "update.deploy-failed"
		if intent.Request.PointID != "" {
			code = "restore.deploy-failed"
		}
		return result, imageDTO.Failure(code, 500)
	}
	observed := *desired
	if err = s.lifecycleObserve(ctx, &observed); err != nil {
		return result, lifecycleFailure("restore.image-mismatch")
	}
	for key, expected := range desired.Services {
		if !lifecycleServiceSelected(services, key) {
			continue
		}
		actual := observed.Services[key]
		if expected.Present && actual.Present && !lifecycleMatchesExpected(actual, expected) {
			code := "update.target-changed"
			if intent.Request.PointID != "" {
				code = "restore.image-mismatch"
			}
			return result, lifecycleFailure(code)
		}
	}
	for _, actual := range observed.Containers {
		expected, modeled := desired.Services[actual.Service]
		if !modeled || !expected.Present || actual.OneOff || !lifecycleServiceSelected(services, actual.Service) {
			continue
		}
		if !lifecycleMatchesExpected(actual, expected) {
			code := "update.target-changed"
			if intent.Request.PointID != "" {
				code = "restore.image-mismatch"
			}
			return result, lifecycleFailure(code)
		}
	}
	if execution.observed {
		verdict := s.observeLifecycle(ctx, desired, false, services)
		if !verdict.Pass {
			if verdict.Cancelled {
				return result, context.Canceled
			}
			return result, lifecycleFailure("update.unstable")
		}
	}
	observed.RunID = run
	observed.RegistrationID = registration
	if err = store.SaveBaseline(ctx, &observed); err != nil {
		result.BaselineCode = "update.baseline-unavailable"
		_ = store.Invalidate(context.WithoutCancel(ctx), id)
	}
	s.acknowledgeInstalledUpdates(ctx, id, intent.Selections, &observed)
	result.Verified = true
	return result, nil
}
func (s *ProjectService) preflightLifecycleWrites(ctx context.Context, p *Project, snap *life.Snapshot) error {
	for _, f := range snap.Files {
		entry, err := (acfs.Root{Path: p.Path}).Stat(ctx, "/"+f.Path, acfstypes.StatOptions{})
		if errors.Is(err, os.ErrNotExist) {
			if !f.Present {
				continue
			}
			parent := filepath.ToSlash(filepath.Dir(f.Path))
			if parent == "." {
				parent = ""
			}
			entry, err = (acfs.Root{Path: p.Path}).Stat(ctx, "/"+parent, acfstypes.StatOptions{})
			if err == nil && entry.IsDirectory && !entry.IsSymlink && os.FileMode(entry.UnixMode).Perm()&0222 != 0 {
				continue
			}
		}
		if err != nil || entry.IsSymlink || entry.IsDirectory || os.FileMode(entry.UnixMode).Perm()&0222 == 0 {
			return bindingFailure("", "unwritable-file")
		}
	}
	return nil
}
func (s *ProjectService) verifyLifecycleReferences(ctx context.Context, snap *life.Snapshot, services ...string) error {
	c, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return lifecycleFailure("update.target-changed")
	}
	for key, img := range snap.Services {
		if !img.Present || !lifecycleServiceSelected(services, key) {
			continue
		}
		found, e := c.ImageInspect(ctx, img.Reference)
		if e != nil || found.InspectResponse.ID != img.ImageID {
			return lifecycleFailure("update.target-changed")
		}
	}
	return ctx.Err()
}
func (s *ProjectService) deployLifecycle(ctx context.Context, snap *life.Snapshot, restore bool, source *life.Snapshot, services ...string) error {
	ctx = s.composeInputContext(ctx)
	if err := requireRecordedAttribution(ctx); err != nil {
		return err
	}
	if err := s.checkLifecycleExternal(ctx, snap, source); err != nil {
		return err
	}
	// This model is ephemeral: actual files remain the sole source on later deploy.
	model, orderErr := lifecycleDeployModel(snap, services)
	if orderErr != nil {
		return orderErr
	}
	if len(services) > 0 {
		for key := range model.Services {
			if !lifecycleServiceSelected(services, key) {
				delete(model.Services, key)
			}
		}
		ctx = projects.WithComposeOrphansPreserved(ctx)
	}
	present := []string{}
	stopped := []string{}
	for key, svc := range model.Services {
		expected := snap.Services[key]
		if !expected.Present {
			delete(model.Services, key)
			continue
		}
		if svc.Image == "" {
			svc.Image = expected.Reference
		}
		svc.Platform = expected.Platform
		svc.PullPolicy = "never"
		svc.Build = nil
		for dependency := range svc.DependsOn {
			if _, selected := model.Services[dependency]; !selected || !snap.Services[dependency].Present {
				delete(svc.DependsOn, dependency)
			}
		}
		model.Services[key] = svc
		present = append(present, key)
		if restore && !expected.Running {
			stopped = append(stopped, key)
		}
	}
	slices.Sort(present)
	if len(present) > 0 {
		_, err := s.composeCoordinator.Deploy(ctx, projectDTO.ComposeDeployment{ProjectID: snap.TargetID, ProjectPath: projects.ModelStackRoot(model), Options: &projectDTO.DeployOptions{PullPolicy: "never", ForceRecreate: true}, WaitTimeout: time.Minute, Load: func(context.Context) (*compose.Project, error) {
			if err := s.verifyLifecycleReferences(ctx, snap, services...); err != nil {
				return nil, err
			}
			return model, nil
		}, BeforeCreate: func(ctx context.Context) error {
			p, err := s.getMutableProject(ctx, snap.TargetID)
			if err != nil || targetLifecycleIdentity(p) != snap.TargetIdentity {
				return lifecycleFailure("update.target-changed")
			}
			if err := s.checkLifecycleExternal(ctx, snap, source); err != nil {
				return err
			}
			latest, err := s.lifecycleInputs(ctx, p)
			if err != nil || latest.SavedRevision != snap.SavedRevision {
				return lifecycleFailure("update.target-changed")
			}
			observedSource := *source
			if err = s.lifecycleObserve(ctx, &observedSource); err != nil || lifecycleObserved(&observedSource) != lifecycleObserved(source) {
				return lifecycleFailure("update.target-changed")
			}
			if err = s.verifyLifecycleReferences(ctx, snap, services...); err != nil {
				return err
			}
			if err := lifecycleBeforeRecoveryEffect(ctx); err != nil {
				return err
			}
			lifecycleMarkRecoveryEffect(ctx)
			return s.lifecycleStopSignals(ctx, source, services...)
		}, ResolveImages: func(context.Context) (projectDTO.ComposeImageOperations, error) {
			return projectDTO.ComposeImageOperations{Exists: func(ctx context.Context, ref string) (bool, error) {
				c, e := s.dockerService.GetClient(ctx)
				if e != nil {
					return false, e
				}
				_, e = c.ImageInspect(ctx, ref)
				return e == nil, e
			}}, nil
		}})
		if err != nil {
			return err
		}
	}
	c, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return err
	}
	if restore {
		listed, e := c.ContainerList(ctx, client.ContainerListOptions{All: true})
		if e != nil {
			return e
		}
		for _, item := range listed.Items {
			if item.Labels["com.docker.compose.project"] != model.Name {
				continue
			}
			if strings.EqualFold(item.Labels["com.docker.compose.oneoff"], "true") {
				continue
			}
			key := item.Labels["com.docker.compose.service"]
			expected := snap.Services[key]
			if !expected.Present {
				if _, owned := source.Model.Services[key]; !owned {
					continue
				}
				prior, captured := source.Containers[item.ID]
				if !captured || prior.OneOff || prior.Service != key || prior.ImageID != item.ImageID {
					return lifecycleFailure("restore.image-mismatch")
				}
			}
			if !expected.Present || slices.Contains(stopped, key) {
				signal := model.Services[key].StopSignal
				if signal == "" {
					signal = lifecycleSourceStopSignal(source, key)
				}
				if _, e = c.ContainerStop(ctx, item.ID, client.ContainerStopOptions{Signal: signal}); e != nil {
					return e
				}
			}
			if !expected.Present {
				if _, e = c.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{RemoveVolumes: false, Force: false}); e != nil {
					return e
				}
			}
		}
	}
	return nil
}
func (s *ProjectService) reconcileFailedRebuild(ctx context.Context, run string, before, after *life.Snapshot, selections []dto.ImageSelection) error {
	needs := false
	for _, sel := range selections {
		if sel.Kind == "rebuild" {
			needs = true
		}
	}
	if !needs {
		return nil
	}
	release, err := s.imageService.ImageGuard().Acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	c, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return err
	}
	for _, sel := range selections {
		if sel.Kind != "rebuild" {
			continue
		}
		old := before.Services[sel.Service]
		current, e := c.ImageInspect(ctx, sel.Reference)
		if e != nil {
			return lifecycleFailure("update.target-changed")
		}
		if current.InspectResponse.ID == old.ImageID {
			continue
		}
		if current.InspectResponse.ID != sel.ImageID {
			return lifecycleFailure("update.target-changed")
		}
		// The compensating re-tag reads no env input, so recorded files never gate it.
		if _, e = c.ImageTag(ctx, client.ImageTagOptions{Source: old.ImageID, Target: old.Reference}); e != nil {
			return lifecycleFailure("image.tag-failed")
		}
		verified, e := c.ImageInspect(ctx, old.Reference)
		if e != nil || verified.InspectResponse.ID != old.ImageID {
			return lifecycleFailure("update.target-changed")
		}
	}
	return nil
}

// acknowledgeInstalledUpdates stamps the images every selected service runs after
// the verified deploy, restores included, so an older stack check cannot replace
// them; it clears the stored checks of the updated (non-restore) services whose
// candidate is that image and gives them the deployed definition's policy key. The mutable tag is never resolved again.
func (s *ProjectService) acknowledgeInstalledUpdates(ctx context.Context, projectID string, selections []dto.ImageSelection, observed *life.Snapshot) {
	running := map[string]imageupdate.InstalledImage{}
	installed := map[string]imageupdate.InstalledImage{}
	for _, sel := range selections {
		img := observed.Services[sel.Service]
		if !img.Present {
			continue
		}
		running[sel.Service] = imageupdate.InstalledImage{ImageID: img.ImageID, Digest: img.Digest}
		if sel.Kind != "restore" {
			image := running[sel.Service]
			if observed.Model != nil {
				if svc, ok := observed.Model.Services[sel.Service]; ok {
					image.PolicyKey = imageref.UpdatePolicyKey(svc.Image, svc.Labels)
					// The stack check stores the same repository and tag form.
					if parsed, err := refs.NormalizeReference(svc.Image); err == nil {
						image.Repository, image.Tag = parsed.RegistryHost+"/"+parsed.Repository, parsed.Tag
					}
				}
			}
			installed[sel.Service] = image
		}
	}
	if err := s.imageService.AcknowledgeInstalledProjectServices(ctx, projectID, running, installed); err != nil {
		slog.WarnContext(ctx, "failed to acknowledge installed image updates", "project", projectID, "error", err)
	}
}

func (s *ProjectService) recordLifecycleResult(ctx context.Context, run string, result *dto.LifecycleResult) {
	if result != nil && result.RunID == run {
		dto.RecordLifecycleResult(ctx, *result)
	}
}

// lifecycleWithRestartDependents adds every service that depends on a selected
// service with `restart: true`, transitively. A whole-stack or restore scope is
// returned unchanged.
func lifecycleWithRestartDependents(snap *life.Snapshot, services []string, restore bool) ([]string, error) {
	if len(services) == 0 || restore {
		return services, nil
	}
	model, err := lifecycleDeployModel(snap, nil)
	if err != nil {
		return nil, err
	}
	scope := slices.Clone(services)
	for changed := true; changed; {
		changed = false
		for name, svc := range model.Services {
			if slices.Contains(scope, name) {
				continue
			}
			for dependency, condition := range svc.DependsOn {
				if condition.Restart && slices.Contains(scope, dependency) {
					scope = append(scope, name)
					changed = true
					break
				}
			}
		}
	}
	return scope, nil
}

// lifecycleReportPlan binds the deploy set before image selection, so run rows
// list every service from the first pin pull; deployLifecycle rebinds the final model.
func lifecycleReportPlan(ctx context.Context, snap *life.Snapshot, services []string, restore bool) {
	planned, err := lifecycleWithRestartDependents(snap, services, restore)
	if err != nil {
		return
	}
	model, err := lifecycleDeployModel(snap, planned)
	if err != nil {
		return
	}
	for key, svc := range model.Services {
		svc.Build = nil
		model.Services[key] = svc
	}
	projects.DeployReporterFromContext(ctx).ConfigureProject(model)
}
