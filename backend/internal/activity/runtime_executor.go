// Source: docklet-next/docs/design/runtime-control.md
// Revision: d4229b124f079376c959142b63235f6a739be2a9711e0228ec5a63ab552f8cf0
// Retrieved: 2026-10-19
// License: Apache-2.0
// Deviations: Runtime service adapter with frozen stack image intent and fresh target preflight. M18 prepare deploy points before deploy/redeploy and preserve point hints through baseline capture; standalone image update and restore safety. M21 #438: candidate scans and verified manifest binding. M24 recovery evidence, validation and reason contracts. M25 system workload protection. M64 #533: confirmable unparented container start, stop and restart.

package activity

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/florianfinn/docklet-next/backend/internal/container/children/origin"
	"github.com/florianfinn/docklet-next/backend/internal/systemlabel"
	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
	"go.getarcane.app/sys/cgroup"
	"go.getarcane.app/updater/labels"
	"io"
	"strings"
	"time"

	containerDTO "github.com/florianfinn/docklet-next/types/container"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	mobycontainer "github.com/moby/moby/api/types/container"
	dockertypes "go.getarcane.app/docker/types"
)

type runtimeProjectPort interface {
	ResolveRuntimeProjectIdentity(context.Context, string, string) (projecttypes.Reference, bool, error)
	DeployProject(context.Context, string, usertypes.Actor, *projecttypes.DeployOptions) error
	DownProject(context.Context, string, usertypes.Actor) error
	RestartProject(context.Context, string, []string, usertypes.Actor) error
	RedeployProject(context.Context, string, usertypes.Actor, *projecttypes.DeployOptions) error
}

type runtimeContainerPort interface {
	GetContainerByID(context.Context, string) (*mobycontainer.InspectResponse, error)
	StartContainer(context.Context, string, usertypes.Actor) error
	StopContainer(context.Context, string, usertypes.Actor) error
	RestartContainer(context.Context, string, usertypes.Actor) error
}

// RuntimeServiceAdapter is constructed only by trusted local runtime setup.
// Its inputs have already passed operation and activity-read grants and carry
// canonical raw IDs; aliases and host-qualified IDs are resolved by F-d.
type RuntimeServiceAdapter struct {
	projects   runtimeProjectPort
	containers runtimeContainerPort

	holdVolumes            RuntimeVolumeHold
	volumeWait, volumePoll time.Duration
}

func NewRuntimeServiceAdapter(projects runtimeProjectPort, containers runtimeContainerPort) *RuntimeServiceAdapter {
	return &RuntimeServiceAdapter{projects: projects, containers: containers}
}

var _ RuntimeExecutor = (*RuntimeServiceAdapter)(nil)
var _ RuntimeTargetResolver = (*RuntimeServiceAdapter)(nil)

func (a *RuntimeServiceAdapter) ResolveRuntimeTarget(ctx context.Context, target RuntimeTarget) (RuntimeResolvedTarget, error) {
	return a.ResolveAcknowledgedRuntimeTarget(ctx, target, "")
}

func (a *RuntimeServiceAdapter) ResolveAcknowledgedRuntimeTarget(ctx context.Context, target RuntimeTarget, digest string) (RuntimeResolvedTarget, error) {
	if a == nil {
		return RuntimeResolvedTarget{}, errors.New("runtime services unavailable")
	}
	switch target.Kind {
	case "stack":
		if a.projects == nil || target.ID == "" || target.ParentProjectID != nil {
			return RuntimeResolvedTarget{}, errors.New("invalid runtime stack target")
		}
		ref, found, used, err := a.resolveProjectIdentity(ctx, target.ID, "", digest)
		if err != nil {
			return RuntimeResolvedTarget{}, err
		}
		if !found || ref.ID != target.ID {
			return RuntimeResolvedTarget{}, errors.New("runtime stack identity unavailable")
		}
		return RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "stack", ID: ref.ID, Name: &ref.Name}, PeerOverrides: used}, nil
	case "container":
		if a.containers == nil || a.projects == nil || !runtimeFullContainerID(target.ID) {
			return RuntimeResolvedTarget{}, errors.New("invalid canonical container ID")
		}
		inspect, err := a.containers.GetContainerByID(ctx, target.ID)
		if err != nil {
			return RuntimeResolvedTarget{}, err
		}
		if inspect == nil || inspect.ID != target.ID || inspect.Config == nil {
			return RuntimeResolvedTarget{}, errors.New("container inspection identity unavailable")
		}
		fields := origin.Detect(inspect.Config.Labels)
		currentID, currentErr := cgroup.CurrentContainerID()
		_, hasProject := inspect.Config.Labels["com.docker.compose.project"]
		resolved := RuntimeResolvedTarget{Target: RuntimeTarget{Kind: "container", ID: inspect.ID}, Origin: &fields, ReplacementRunID: inspect.Config.Labels["io.docklet.run"], ComposeProjectLabel: hasProject, Protected: systemlabel.SelfProtected(inspect.Config.Labels, labels.ShouldDisableArcaneServerRedeploy(inspect.Config.Labels, inspect.ID, currentID, currentErr))}
		if name := strings.TrimPrefix(inspect.Name, "/"); name != "" {
			resolved.Target.Name = &name
		}
		if composeName, managed := inspect.Config.Labels["com.docker.compose.project"]; managed {
			resolved.ComposeManaged = true
			if composeName != "" {
				ref, found, unreadable, scanned, err := a.resolveParentIdentity(ctx, composeName, digest)
				if err != nil {
					return RuntimeResolvedTarget{}, err
				}
				if found {
					resolved.Target.ParentProjectID = &ref.ID
				} else if warning := imageDTO.NewRuntimeParentWarning(inspect.ID, composeName, unreadable); scanned && warning != nil {
					resolved.Parent = &RuntimeParentState{Warning: *warning, Acknowledged: digest != "" && digest == warning.Digest}
				}
			}
		}
		return resolved, nil
	default:
		return RuntimeResolvedTarget{}, errors.New("unsupported runtime target kind")
	}
}

func runtimeFullContainerID(id string) bool {
	if len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// ExecuteRuntime rechecks identity immediately before dispatch. A changed
// scope cannot be silently executed; Docker/Compose changes after this read
// remain outside the application's atomic control.
func (a *RuntimeServiceAdapter) ExecuteRuntime(ctx context.Context, command RuntimeCommand, output io.Writer) (resultErr error) {
	parent := ctx
	recorded := false
	ctx = updaterDTO.WithResultSink(ctx, func(result updaterDTO.LifecycleResult) {
		if result.RunID == command.ProposedRunID {
			recorded = true
		}
		updaterDTO.RecordLifecycleResult(parent, result)
	})
	defer func() {
		// A compose refusal after point creation must be recorded by the producer with its code.
		if recorded {
			return
		}
		var problem *imageDTO.OperationError
		if errors.As(resultErr, &problem) && (problem.Problem.Code == "compose.env-attribution-unavailable" || problem.Problem.Code == "compose.drift-unavailable" || problem.Problem.Code == "compose.image-drift") {
			evidence := updaterDTO.LifecycleResult{RunID: command.ProposedRunID, Code: problem.Problem.Code, HTTPStatus: problem.Status}
			if _, observed := runtimeObservedExecution(command); observed {
				evidence.Recovery = &updaterDTO.RecoveryResult{Outcome: "not-needed"}
			}
			updaterDTO.RecordLifecycleResult(ctx, evidence)
		}
	}()

	observed, isObserved := runtimeObservedExecution(command)
	if isObserved {
		ctx = updaterDTO.WithObservedExecution(ctx, observed)
	}
	// An observed run's zero-effect refusal is checked evidence, not an unknown outcome.
	refuse := func(code string, status int, cause error) error {
		if isObserved {
			updaterDTO.RecordLifecycleResult(ctx, updaterDTO.LifecycleResult{RunID: command.ProposedRunID, Code: code, HTTPStatus: status, Recovery: &updaterDTO.RecoveryResult{Outcome: "not-needed"}})
		}
		return &RuntimeTargetError{Code: code, Cause: cause}
	}
	acquire := func() (func(), error) {
		release, err := a.acquireVolumes(ctx, command)
		switch {
		case err == nil:
			return release, nil
		case errors.Is(err, errRuntimeVolumeBusy):
			recordVolumeBusy(ctx, command, isObserved)
			return nil, &RuntimeTargetError{Code: runtimeVolumeBusyCode, Cause: err}
		case ctx.Err() != nil:
			return nil, ctx.Err()
		}
		return nil, refuse("runtime.target-unavailable", 503, err)
	}
	if runtimeContainerImageOperation(command.Operation) {
		if command.Options.ContainerImage != nil {
			ctx = updaterDTO.WithExpectedManifest(ctx, command.Options.ContainerImage.ExpectedManifest)
		}
		ctx = updaterDTO.WithExecutionIdentity(ctx, updaterDTO.ExecutionIdentity{RunID: command.ProposedRunID, RegistrationID: command.Store.RegistrationID})
		ctx = context.WithValue(ctx, dockertypes.ProgressWriterKey{}, output)
		port, ok := a.containers.(interface {
			ExecuteContainerImage(context.Context, string, string, bool, usertypes.Actor) error
		})
		if !ok {
			return unavailableContainerImage(ctx, command)
		}
		if command.Target.Name == nil {
			return refuse("update.target-changed", 409, nil)
		}
		release, err := acquire()
		if err != nil {
			return err
		}
		defer release()
		return port.ExecuteContainerImage(ctx, command.Target.ID, *command.Target.Name, command.Operation == RuntimeRestoreContainerImage, command.Actor)
	}
	resolved, err := a.ResolveAcknowledgedRuntimeTarget(ctx, command.Target, command.Options.AcknowledgedUncertainty)
	if err != nil {
		return refuse("runtime.target-unavailable", 503, err)
	}
	// A waived parent still meets the comparisons below: an owner that now resolves is a changed target.
	if runtimeParentRefusal(command.Operation, resolved) != nil {
		return refuse("runtime.parent-unresolved", 409, nil)
	}
	if resolved.Target.Kind != command.Target.Kind || resolved.Target.ID != command.Target.ID ||
		!runtimeEqualInternal(resolved.Target.ParentProjectID, command.Target.ParentProjectID) {
		return refuse("runtime.target-changed", 409, nil)
	}
	if command.Target.Kind == "container" && command.Target.Name != nil && (resolved.Target.Name == nil || *command.Target.Name != *resolved.Target.Name) {
		return refuse("runtime.target-changed", 409, nil)
	}
	if command.Target.Kind == "stack" && (command.Target.Name == nil || resolved.Target.Name == nil || *resolved.Target.Name != *command.Target.Name) {
		return refuse("runtime.target-changed", 409, nil)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if sink, ok := ctx.Value(runtimePeerSinkKey{}).(func(*imageDTO.RuntimePeerOverrides) error); ok {
		if err := sink(resolved.PeerOverrides); err != nil {
			return err
		}
	}
	release, err := acquire()
	if err != nil {
		return err
	}
	defer release()
	ctx = updaterDTO.WithExecutionIdentity(ctx, updaterDTO.ExecutionIdentity{RunID: command.ProposedRunID, RegistrationID: command.Store.RegistrationID})
	ctx = context.WithValue(ctx, dockertypes.ProgressWriterKey{}, output)
	switch command.Operation {
	case RuntimeUpdateProject, RuntimeRestoreProject:
		port, ok := a.projects.(runtimeImageLifecyclePort)
		if !ok {
			return refuse("update.invalid-target", 409, nil)
		}
		_, err := port.ExecuteImageLifecycle(ctx, command.Target.ID, command.ProposedRunID, command.Store.RegistrationID, command.Options.Lifecycle, command.Actor)
		return err
	case RuntimeDeployProject:
		ctx, err := a.prepareDeployPoint(ctx, command)
		if err != nil {
			return err
		}
		return a.projects.DeployProject(ctx, command.Target.ID, command.Actor, command.Options.Deploy)
	case RuntimeStopProject:
		port, ok := a.projects.(interface {
			StopProject(context.Context, string, usertypes.Actor) error
		})
		if !ok {
			return ErrRuntimeTransport
		}
		return port.StopProject(ctx, command.Target.ID, command.Actor)
	case RuntimeDownProject:
		return a.projects.DownProject(ctx, command.Target.ID, command.Actor)
	case RuntimeRestartProject:
		return a.projects.RestartProject(ctx, command.Target.ID, command.Options.RestartServices, command.Actor)
	case RuntimeRedeployProject:
		ctx, err := a.prepareDeployPoint(ctx, command)
		if err != nil {
			return err
		}
		return a.projects.RedeployProject(ctx, command.Target.ID, command.Actor, command.Options.Deploy)
	case RuntimeRecreateContainer, RuntimeRedeployContainer:
		port, ok := a.containers.(runtimeContainerRecreatePort)
		if !ok {
			return ErrRuntimeTransport
		}
		if command.Operation == RuntimeRecreateContainer {
			_, err := port.EditContainer(ctx, command.Target.ID, *command.Options.Recreate, command.Actor)
			return err
		}
		_, err := port.RedeployContainer(ctx, command.Target.ID, command.Actor)
		return err
	case RuntimeStartContainer:
		return a.containers.StartContainer(ctx, command.Target.ID, command.Actor)
	case RuntimeStopContainer:
		return a.containers.StopContainer(ctx, command.Target.ID, command.Actor)
	case RuntimeRestartContainer:
		return a.containers.RestartContainer(ctx, command.Target.ID, command.Actor)
	default:
		return &RuntimeTargetError{Code: "runtime.target-unavailable", Cause: errors.New("unsupported runtime operation")}
	}
}

type runtimeImageLifecyclePort interface {
	PrepareImageLifecycle(context.Context, string, string, updaterDTO.LifecycleRequest) (*updaterDTO.LifecycleIntent, error)
	ExecuteImageLifecycle(context.Context, string, string, string, *updaterDTO.LifecycleIntent, usertypes.Actor) (*updaterDTO.LifecycleResult, error)
	ReconcileImageLifecycle(context.Context) error
}

func (a *RuntimeServiceAdapter) PrepareImageLifecycle(ctx context.Context, id, registration string, request updaterDTO.LifecycleRequest) (*updaterDTO.LifecycleIntent, error) {
	port, ok := a.projects.(runtimeImageLifecyclePort)
	if !ok {
		return nil, &RuntimeTargetError{Code: "update.invalid-target"}
	}
	return port.PrepareImageLifecycle(ctx, id, registration, request)
}
func (a *RuntimeServiceAdapter) RuntimeSettled(ctx context.Context) {
	if port, ok := a.containers.(interface{ RuntimeSettled(context.Context) }); ok {
		port.RuntimeSettled(ctx)
	}
	if port, ok := a.projects.(runtimeImageLifecyclePort); ok {
		_ = port.ReconcileImageLifecycle(ctx)
	}
}

type runtimeContainerRecreatePort interface {
	EditContainer(context.Context, string, containerDTO.Edit, usertypes.Actor) (string, error)
	RedeployContainer(context.Context, string, usertypes.Actor) (string, error)
	RecoverRecreates(context.Context) ([]containerDTO.RecreateRecovery, []string, error)
	PruneRecreateJournals(context.Context) error
}

// Optional for legacy runtime-port doubles; the production project service
// always prepares its point before either deploy or redeploy can begin and
// refuses an unattributable deploy before taking the lease or a point.
func (a *RuntimeServiceAdapter) prepareDeployPoint(ctx context.Context, command RuntimeCommand) (context.Context, error) {
	var point updaterDTO.LifecycleResult
	merged := updaterDTO.WithResultSink(ctx, func(result updaterDTO.LifecycleResult) {
		if result.RestorePointID == "" && result.PointCode == "" {
			result.RestorePointID = point.RestorePointID
		}
		if result.PointCode == "" {
			result.PointCode = point.PointCode
		}
		point = result
		updaterDTO.RecordLifecycleResult(ctx, result)
	})
	if port, ok := a.projects.(interface {
		PrepareDeployPointWithOptions(context.Context, string, string, string, *projecttypes.DeployOptions) (context.Context, error)
	}); ok {
		return port.PrepareDeployPointWithOptions(merged, command.Target.ID, command.ProposedRunID, command.Store.RegistrationID, command.Options.Deploy)
	}
	if port, ok := a.projects.(interface {
		PrepareDeployPoint(context.Context, string, string, string) (context.Context, error)
	}); ok {
		return port.PrepareDeployPoint(merged, command.Target.ID, command.ProposedRunID, command.Store.RegistrationID)
	}
	return merged, nil
}

// resolveParentIdentity reports scanned=false for a port that cannot list unreadable
// rows; such a target keeps the hard refusal.
func (a *RuntimeServiceAdapter) resolveParentIdentity(ctx context.Context, name, digest string) (projecttypes.Reference, bool, []imageDTO.RuntimeIdentityPeer, bool, error) {
	if port, ok := a.projects.(interface {
		ResolveRuntimeParentIdentity(context.Context, string) (projecttypes.Reference, bool, []imageDTO.RuntimeIdentityPeer, error)
	}); ok {
		ref, found, unreadable, err := port.ResolveRuntimeParentIdentity(ctx, name)
		return ref, found, unreadable, true, err
	}
	ref, found, _, err := a.resolveProjectIdentity(ctx, "", name, digest)
	return ref, found, nil, false, err
}

func (a *RuntimeServiceAdapter) resolveProjectIdentity(ctx context.Context, id, name, digest string) (projecttypes.Reference, bool, *imageDTO.RuntimePeerOverrides, error) {
	if port, ok := a.projects.(interface {
		ResolveRuntimeProjectIdentityAcknowledged(context.Context, string, string, string) (projecttypes.Reference, bool, *imageDTO.RuntimePeerOverrides, error)
	}); ok {
		return port.ResolveRuntimeProjectIdentityAcknowledged(ctx, id, name, digest)
	}
	if digest != "" {
		return projecttypes.Reference{}, false, nil, errRuntimeInvalidInternal
	}
	ref, found, err := a.projects.ResolveRuntimeProjectIdentity(ctx, id, name)
	return ref, found, nil, err
}
