// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for runs that meet a restore or a backup with stopped containers.

package activity

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mobycontainer "github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"

	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	p "github.com/florianfinn/docklet-next/types/project"
	dto "github.com/florianfinn/docklet-next/types/updater"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

type volumeProject struct {
	observedAdapterProject
	runs []string
	held func() bool
}

func (v *volumeProject) ResolveRuntimeProjectIdentity(context.Context, string, string) (p.Reference, bool, error) {
	return p.Reference{ID: "stack", Name: "stack"}, true, nil
}
func (v *volumeProject) RuntimeVolumeKeys(_ context.Context, _, point string) ([]string, error) {
	if point != "" {
		return []string{"stack_data", "volume of " + point}, nil
	}
	return []string{"stack_data"}, nil
}
func (v *volumeProject) record(name string) error {
	if v.held != nil && !v.held() && name != "stop" && name != "down" {
		name += " without hold"
	}
	v.runs = append(v.runs, name)
	return nil
}
func (v *volumeProject) DeployProject(context.Context, string, usertypes.Actor, *p.DeployOptions) error {
	return v.record("deploy")
}
func (v *volumeProject) RedeployProject(context.Context, string, usertypes.Actor, *p.DeployOptions) error {
	return v.record("redeploy")
}
func (v *volumeProject) RestartProject(context.Context, string, []string, usertypes.Actor) error {
	return v.record("restart")
}
func (v *volumeProject) StopProject(context.Context, string, usertypes.Actor) error {
	return v.record("stop")
}
func (v *volumeProject) DownProject(context.Context, string, usertypes.Actor) error {
	return v.record("down")
}
func (v *volumeProject) ExecuteImageLifecycle(context.Context, string, string, string, *dto.LifecycleIntent, usertypes.Actor) (*dto.LifecycleResult, error) {
	return nil, v.record("update")
}

type volumeContainer struct {
	observedAdapterContainer
	project *volumeProject
}

func (v *volumeContainer) GetContainerByID(_ context.Context, id string) (*mobycontainer.InspectResponse, error) {
	return &mobycontainer.InspectResponse{ID: id, Name: "/app", Config: &mobycontainer.Config{}, Mounts: []mobycontainer.MountPoint{
		{Type: "volume", Name: "app_data", Source: "/var/lib/docker/volumes/app_data/_data"}, {Type: "bind", Source: "/srv/app"}, {Type: "tmpfs"},
	}}, nil
}
func (v *volumeContainer) StartContainer(context.Context, string, usertypes.Actor) error {
	return v.project.record("start")
}
func (v *volumeContainer) RestartContainer(context.Context, string, usertypes.Actor) error {
	return v.project.record("restart container")
}
func (v *volumeContainer) StopContainer(context.Context, string, usertypes.Actor) error {
	return v.project.record("stop")
}
func (v *volumeContainer) ExecuteContainerImage(context.Context, string, string, bool, usertypes.Actor) error {
	return v.project.record("update container")
}

var volumeContainerID = strings.Repeat("c", 64)

func volumeCommand(operation RuntimeOperation) RuntimeCommand {
	command := RuntimeCommand{Operation: operation, ProposedRunID: "run", Target: RuntimeTarget{Kind: "stack", ID: "stack", Name: new("stack")}}
	if strings.Contains(string(operation), "container") {
		command.Target = RuntimeTarget{Kind: "container", ID: volumeContainerID, Name: new("app")}
	}
	return command
}

func volumeAdapter() (*RuntimeServiceAdapter, *volumeProject) {
	project := &volumeProject{}
	return NewRuntimeServiceAdapter(project, &volumeContainer{project: project}), project
}

func TestRunsThatStartContainersHoldTheirVolumes(t *testing.T) {
	container := []string{"app_data", volume.BindKey("/srv/app")}
	for operation, keys := range map[RuntimeOperation][]string{
		RuntimeDeployProject: {"stack_data"}, RuntimeRedeployProject: {"stack_data"}, RuntimeRestartProject: {"stack_data"}, RuntimeUpdateProject: {"stack_data"}, RuntimeRestoreProject: {"stack_data"},
		RuntimeStartContainer: container, RuntimeRestartContainer: container, RuntimeUpdateContainer: container, RuntimeRestoreContainerImage: container,
	} {
		t.Run(string(operation), func(t *testing.T) {
			adapter, project := volumeAdapter()
			held := false
			project.held = func() bool { return held }
			adapter.UseVolumes(func(got []string) (func(), bool) {
				require.Equal(t, keys, got)
				held = true
				return func() { held = false }, true
			})
			require.NoError(t, adapter.ExecuteRuntime(t.Context(), volumeCommand(operation), io.Discard))
			require.Len(t, project.runs, 1)
			require.NotContains(t, project.runs[0], "without hold")
			require.False(t, held, "the hold ends with the run")
		})
	}
}

func TestReturnToARestorePointHoldsItsVolumes(t *testing.T) {
	adapter, _ := volumeAdapter()
	var held []string
	adapter.UseVolumes(func(keys []string) (func(), bool) { held = keys; return func() {}, true })
	command := volumeCommand(RuntimeRestoreProject)
	command.Options.Lifecycle = &dto.LifecycleIntent{Request: dto.LifecycleRequest{PointID: "point"}}
	require.NoError(t, adapter.ExecuteRuntime(t.Context(), command, io.Discard))
	require.Equal(t, []string{"stack_data", "volume of point"}, held)
}

func TestHubWaitsLongerThanAnyAgentRun(t *testing.T) {
	require.Greater(t, runtimeRemoteWait, runtimeLimit(RuntimeCommand{Operation: RuntimeUpdateProject, Options: RuntimeOptions{Lifecycle: &dto.LifecycleIntent{Policy: &dto.PolicyBinding{}}}}))
}

func TestManualRunEndsAsBusyDuringARestore(t *testing.T) {
	for _, operation := range []RuntimeOperation{RuntimeDeployProject, RuntimeStartContainer, RuntimeUpdateContainer, RuntimeUpdateProject} {
		t.Run(string(operation), func(t *testing.T) {
			adapter, project := volumeAdapter()
			asked := 0
			adapter.UseVolumes(func([]string) (func(), bool) { asked++; return nil, false })
			adapter.volumeWait, adapter.volumePoll = 100*time.Millisecond, time.Millisecond
			var recorded *dto.LifecycleResult
			ctx := dto.WithResultSink(t.Context(), func(result dto.LifecycleResult) { recorded = &result })
			err := adapter.ExecuteRuntime(ctx, volumeCommand(operation), io.Discard)
			var target *RuntimeTargetError
			require.ErrorAs(t, err, &target)
			require.Empty(t, project.runs, "nothing was started")
			require.Equal(t, 1, asked, "a person is not kept waiting")
			result := runtimeResultInternal(&runtimeOwnerInternal{ctx: ctx}, err, nil, false, time.Now())
			checked := checkedTerminalLifecycle("run", result.state, string(result.code), false, recorded)
			status, code := runtimeWaitFailure(activitytypes.RuntimeSnapshot{Activity: activitytypes.Activity{Status: activitytypes.StatusFailed, ImageLifecycle: checked}}, nil)
			require.Equal(t, 409, status)
			require.EqualValues(t, "runtime.volume-busy", code)
		})
	}
}

func TestStoppingIsPossibleDuringARestore(t *testing.T) {
	for _, operation := range []RuntimeOperation{RuntimeStopProject, RuntimeDownProject, RuntimeStopContainer} {
		adapter, project := volumeAdapter()
		adapter.UseVolumes(func([]string) (func(), bool) { t.Error("stop asked for the volumes"); return nil, false })
		require.NoError(t, adapter.ExecuteRuntime(t.Context(), volumeCommand(operation), io.Discard))
		require.Len(t, project.runs, 1)
	}
}

func TestScheduledUpdateWaitsForTheRestore(t *testing.T) {
	scheduled := volumeCommand(RuntimeUpdateProject)
	scheduled.Options.Lifecycle = &dto.LifecycleIntent{Policy: &dto.PolicyBinding{PolicyID: "policy", ChildID: "child"}}
	setup := func(free func(call int32) bool) (*RuntimeServiceAdapter, *volumeProject, *atomic.Int32) {
		adapter, project := volumeAdapter()
		calls := &atomic.Int32{}
		adapter.UseVolumes(func([]string) (func(), bool) { return func() {}, free(calls.Add(1)) })
		require.Equal(t, 15*time.Minute, adapter.volumeWait)
		adapter.volumePoll = time.Millisecond
		return adapter, project, calls
	}
	t.Run("runs afterwards", func(t *testing.T) {
		adapter, project, calls := setup(func(call int32) bool { return call > 3 })
		require.NoError(t, adapter.ExecuteRuntime(t.Context(), scheduled, io.Discard))
		require.Equal(t, []string{"update"}, project.runs)
		require.EqualValues(t, 4, calls.Load())
	})
	t.Run("ends as busy after the limit", func(t *testing.T) {
		adapter, project, calls := setup(func(int32) bool { return false })
		adapter.volumeWait = 20 * time.Millisecond
		var recorded *dto.LifecycleResult
		ctx := dto.WithResultSink(t.Context(), func(result dto.LifecycleResult) { recorded = &result })
		err := adapter.ExecuteRuntime(ctx, scheduled, io.Discard)
		require.Error(t, err)
		require.Greater(t, calls.Load(), int32(1))
		require.Empty(t, project.runs)
		result := runtimeResultInternal(&runtimeOwnerInternal{ctx: ctx}, err, nil, false, time.Now())
		checked := checkedTerminalLifecycle("run", result.state, string(result.code), true, recorded)
		require.Equal(t, "runtime.volume-busy", checked.Code)
		require.Equal(t, "not-needed", checked.Recovery.Outcome)
	})
	t.Run("cancelled while waiting", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		adapter, project, _ := setup(func(call int32) bool {
			if call == 2 {
				cancel()
			}
			return false
		})
		require.ErrorIs(t, adapter.ExecuteRuntime(ctx, scheduled, io.Discard), context.Canceled)
		require.Empty(t, project.runs)
	})
}

func TestScheduledRunKeepsItsWorkTimeAfterTheWait(t *testing.T) {
	scheduled := volumeCommand(RuntimeUpdateProject)
	require.Equal(t, 30*time.Minute, runtimeLimit(scheduled))
	scheduled.Options.Lifecycle = &dto.LifecycleIntent{Policy: &dto.PolicyBinding{PolicyID: "policy"}}
	require.Equal(t, 45*time.Minute, runtimeLimit(scheduled))
}

func TestPruneProtectionChecksRunsButNotUnknownStacks(t *testing.T) {
	f := b1Fixture(t)
	parent := "example-stack"
	known := true
	f.resolver.resolve = func(_ context.Context, v RuntimeTarget) (RuntimeResolvedTarget, error) {
		if known && v.Kind == "container" {
			v.ParentProjectID = &parent
		}
		return RuntimeResolvedTarget{Target: v, ComposeManaged: v.Kind == "container"}, nil
	}
	prune := func(id string, labels map[string]string) bool {
		held, err := f.service.HeldForPrune(t.Context(), id, labels)
		require.NoError(t, err)
		return held
	}
	require.False(t, prune("container", nil))
	run := Activity{ID: "deploy", EnvironmentID: "0", Type: activitytypes.TypeProjectDeploy, Status: activitytypes.StatusRunning, GateScope: "stack:" + parent, GateKey: "deploy"}
	require.NoError(t, f.store.svc.db.Create(&run).Error)
	require.True(t, prune("container", nil), "created by the running deploy of its stack")
	known = false
	require.False(t, prune("container", nil), "a Compose container of an unknown stack stays prunable")
	recreate := Activity{ID: "recreate", EnvironmentID: "0", Type: activitytypes.TypeContainerRedeploy, Status: activitytypes.StatusRunning, GateScope: "container:original", GateKey: "recreate"}
	require.NoError(t, f.store.svc.db.Create(&recreate).Error)
	require.True(t, prune("original", nil), "the stopped original of a running recreate is its way back")
}

// ShortVolumeWait shortens the wait of a scheduled run for tests with the real transport.
func ShortVolumeWait(a *RuntimeServiceAdapter) {
	a.volumeWait, a.volumePoll = 20*time.Millisecond, time.Millisecond
}
