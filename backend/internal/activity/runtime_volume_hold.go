// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original exclusion of container runs during a restore or a backup with stopped containers.

package activity

import (
	"context"
	"errors"
	"time"

	mobycontainer "github.com/moby/moby/api/types/container"

	updaterDTO "github.com/florianfinn/docklet-next/types/updater"
	"github.com/florianfinn/docklet-next/types/volume"
)

const (
	runtimeVolumeBusyCode = "runtime.volume-busy"
	// runtimeVolumeWait bounds how long a scheduled update waits for a restore or backup.
	runtimeVolumeWait = 15 * time.Minute
	runtimeVolumePoll = 2 * time.Second
	// runtimeRemoteWait outlasts the longest run of an agent.
	runtimeRemoteWait = runtimeWorkflowLimit + runtimeVolumeWait + 5*time.Minute
)

// RuntimeVolumeHold registers the volumes of a run on this host. ok is false while a restore or a
// backup with stopped containers owns one of them.
type RuntimeVolumeHold func(keys []string) (release func(), ok bool)

// UseVolumes connects the volume owner of this host.
func (a *RuntimeServiceAdapter) UseVolumes(hold RuntimeVolumeHold) {
	a.holdVolumes, a.volumeWait, a.volumePoll = hold, runtimeVolumeWait, runtimeVolumePoll
}

var errRuntimeVolumeBusy = errors.New("a restore or backup uses a volume of the target")

// acquireVolumes runs before the first effect of every run that can start a container. A manual run
// is refused at once; a scheduled one waits. Stopping is always possible.
func (a *RuntimeServiceAdapter) acquireVolumes(ctx context.Context, command RuntimeCommand) (release func(), err error) {
	if a.holdVolumes == nil {
		return func() {}, nil
	}
	switch command.Operation {
	case RuntimeStopProject, RuntimeDownProject, RuntimeStopContainer:
		return func() {}, nil
	}
	keys, err := a.volumeKeys(ctx, command)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(a.volumeWait)
	for {
		if release, ok := a.holdVolumes(keys); ok {
			return release, nil
		}
		if !runtimeScheduled(command) || !time.Now().Before(deadline) {
			return nil, errRuntimeVolumeBusy
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(a.volumePoll):
		}
	}
}

func (a *RuntimeServiceAdapter) volumeKeys(ctx context.Context, command RuntimeCommand) ([]string, error) {
	target := command.Target
	if target.Kind == "stack" {
		if port, ok := a.projects.(interface {
			RuntimeVolumeKeys(ctx context.Context, projectID, pointID string) ([]string, error)
		}); ok {
			point := ""
			if command.Options.Lifecycle != nil {
				point = command.Options.Lifecycle.Request.PointID
			}
			return port.RuntimeVolumeKeys(ctx, target.ID, point)
		}
		return nil, nil
	}
	inspect, err := a.containers.GetContainerByID(ctx, target.ID)
	if err != nil {
		return nil, err
	}
	return RuntimeMountKeys(inspect.Mounts), nil
}

// RuntimeMountKeys names the volumes and bind mounts of a container like the backup module does.
func RuntimeMountKeys(mounts []mobycontainer.MountPoint) []string {
	var keys []string
	for _, m := range mounts {
		if key := volume.MountKey(string(m.Type), m.Name, m.Source); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

func runtimeScheduled(command RuntimeCommand) bool {
	observed, ok := runtimeObservedExecution(command)
	return ok && observed.Mode == "scheduled"
}

// runtimeLimit adds the possible wait of a scheduled run, so its work keeps the normal limit.
func runtimeLimit(command RuntimeCommand) time.Duration {
	if runtimeScheduled(command) {
		return runtimeWorkflowLimit + runtimeVolumeWait
	}
	return runtimeWorkflowLimit
}

// recordVolumeBusy names the refusal on every kind of run; nothing was changed.
func recordVolumeBusy(ctx context.Context, command RuntimeCommand, observed bool) {
	result := updaterDTO.LifecycleResult{RunID: command.ProposedRunID, Code: runtimeVolumeBusyCode, HTTPStatus: 409}
	if observed {
		result.Recovery = &updaterDTO.RecoveryResult{Outcome: "not-needed"}
	}
	updaterDTO.RecordLifecycleResult(ctx, result)
}
