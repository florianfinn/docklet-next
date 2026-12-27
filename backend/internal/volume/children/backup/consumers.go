// Source: docklet-next/issues/283
// Revision: 7ccefa10105544af6787161faaf8328e4a44b45f
// Retrieved: 2026-10-28
// License: Apache-2.0
// Deviations: Original exact-container recovery ownership for volume operations; M16 bind mounts and backup completion; Docklet mounts protect state, install directory and mount roots.

package backup

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/florianfinn/docklet-next/backend/internal/volume/bindpath"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/restore"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane"
	dto "github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func (s *Service) listConsumers(ctx context.Context, name string, refuseSelf bool) ([]volume.StoppedContainer, error) {
	cli, err := s.deps.Docker.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	result, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	source := ""
	if volume.IsBindKey(name) {
		source, err = volume.BindSource(name)
		if err != nil {
			return nil, err
		}
	}
	stopped := []volume.StoppedContainer{}
	seen := map[string]bool{}
	for _, candidate := range result.Items {
		if seen[candidate.ID] || source != "" && bindpath.Helper(candidate) {
			continue
		}
		uses := source != "" && bindpath.Uses(candidate, source, true)
		if uses && bindpath.Self(candidate) {
			uses = bindpath.Protects(candidate, source)
		}
		for _, m := range candidate.Mounts {
			if source == "" && m.Name == name {
				uses = true
				break
			}
		}
		if !uses {
			continue
		}
		self := bindpath.Self(candidate)
		if refuseSelf && self {
			return nil, dto.NewProblem(409, "volume.restore.self-mounted", nil)
		}
		if self || candidate.Labels[libarcane.InternalResourceLabel] == "true" {
			continue
		}
		// A restart loop and a paused process continue on the volume as soon as Docker lets them.
		if candidate.State != container.StateRunning && candidate.State != container.StateRestarting && candidate.State != container.StatePaused {
			continue
		}
		display := name
		if len(candidate.Names) > 0 {
			display = strings.TrimPrefix(candidate.Names[0], "/")
		}
		seen[candidate.ID] = true
		stopped = append(stopped, volume.StoppedContainer{ID: candidate.ID, Name: display})
	}
	return stopped, nil
}

// Recovery uses only the recorded ID. A replacement with the same name or
// Compose labels is a different consumer and cannot inherit this permission.
func (s *Service) restartConsumers(ctx context.Context, stopped []volume.StoppedContainer, actor user.Actor) error {
	if len(stopped) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cli, err := s.deps.Docker.GetClient(ctx)
	if err != nil {
		return errors.Join(restore.ErrDockerUnavailable, err)
	}
	seen := map[string]bool{}
	var failures []error
	for _, consumer := range stopped {
		if seen[consumer.ID] {
			continue
		}
		seen[consumer.ID] = true
		current, err := cli.ContainerInspect(ctx, consumer.ID, client.ContainerInspectOptions{})
		if errdefs.IsNotFound(err) {
			continue
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if current.Container.State != nil && current.Container.State.Running {
			continue
		}
		if s.deps.StartContainer == nil {
			failures = append(failures, errors.New("container service unavailable"))
			continue
		}
		if err = s.deps.StartContainer(ctx, consumer.ID, actor); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		if _, err := cli.Ping(context.WithoutCancel(ctx), client.PingOptions{}); err != nil {
			return errors.Join(restore.ErrDockerUnavailable, err)
		}
	}
	return errors.Join(failures...)
}
