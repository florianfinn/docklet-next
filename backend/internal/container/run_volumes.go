// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original exclusion of direct container starts during a restore or a backup with stopped containers.

package container

import (
	"context"
	"strings"

	"github.com/moby/moby/api/types/container"

	"github.com/florianfinn/docklet-next/types/backup"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

// SetRunVolumes connects the volume owner of this host.
func (s *ContainerService) SetRunVolumes(hold func(keys []string) (release func(), ok bool)) {
	s.holdVolumes = hold
}

func (s *ContainerService) holdRunVolumes(keys []string) (func(), error) {
	if s.holdVolumes == nil {
		return func() {}, nil
	}
	release, ok := s.holdVolumes(keys)
	if !ok {
		return nil, backup.NewProblem(409, "volume.workspace-busy", nil)
	}
	return release, nil
}

// StartFreeContainer starts a container of a bulk action unless a restore or a backup with stopped
// containers owns one of its volumes.
func (s *ContainerService) StartFreeContainer(ctx context.Context, c container.Summary, user usertypes.Actor) error {
	var keys []string
	for _, mount := range c.Mounts {
		if key := volume.MountKey(string(mount.Type), mount.Name, mount.Source); key != "" {
			keys = append(keys, key)
		}
	}
	release, err := s.holdRunVolumes(keys)
	if err != nil {
		return err
	}
	defer release()
	return s.StartContainer(ctx, c.ID, user)
}

// requestedVolumes reads the volumes and bind mounts of a container that does not exist yet.
func requestedVolumes(host *container.HostConfig) []string {
	if host == nil {
		return nil
	}
	var keys []string
	add := func(kind, source string) {
		if key := volume.MountKey(kind, source, source); key != "" {
			keys = append(keys, key)
		}
	}
	for _, bind := range host.Binds {
		source, _, mounted := strings.Cut(bind, ":")
		switch {
		case !mounted:
		case strings.HasPrefix(source, "/"):
			add("bind", source)
		default:
			add("volume", source)
		}
	}
	for _, mount := range host.Mounts {
		add(string(mount.Type), mount.Source)
	}
	return keys
}
