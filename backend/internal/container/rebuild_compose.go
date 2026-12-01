// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original Compose mapping attachment for container details.

package container

import (
	"context"

	containertypes "github.com/florianfinn/docklet-next/types/container"
)

// attachRebuildComposeInternal adds the Compose mapping to advice on container
// details only; the advice was copied by the decorator, so this edits no shared result.
func (s *ContainerService) attachRebuildComposeInternal(ctx context.Context, details *containertypes.Details) {
	if details.UpdateInfo == nil || details.UpdateInfo.RebuildAdvice == nil {
		return
	}
	project, service := details.Labels["com.docker.compose.project"], details.Labels["com.docker.compose.service"]
	if project == "" || service == "" {
		return
	}
	resolve := s.rebuildCompose
	if resolve == nil && s.projectService != nil {
		resolve = s.projectService.RebuildCompose
	}
	if resolve == nil {
		return
	}
	mapped := resolve(ctx, project, service)
	if mapped == nil {
		return
	}
	advice := *details.UpdateInfo.RebuildAdvice
	advice.Compose = mapped
	info := *details.UpdateInfo
	info.RebuildAdvice = &advice
	details.UpdateInfo = &info
}
