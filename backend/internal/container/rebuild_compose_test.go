// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original container details Compose mapping regressions.

package container

import (
	"context"
	"testing"

	containertypes "github.com/florianfinn/docklet-next/types/container"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	"github.com/stretchr/testify/require"
)

func TestContainerDetailsComposeMappingOnlyWithAdvice(t *testing.T) {
	calls := 0
	s := &ContainerService{rebuildCompose: func(_ context.Context, labels map[string]string, _ string) *imagetypes.RebuildCompose {
		calls++
		return &imagetypes.RebuildCompose{Source: imagetypes.RebuildComposeBuild, Project: labels["com.docker.compose.project"], Service: labels["com.docker.compose.service"], ProjectPath: "/srv/projects/demo"}
	}}
	labels := map[string]string{"com.docker.compose.project": "demo", "com.docker.compose.service": "app"}
	advice := &imagetypes.RebuildAdvice{ImageID: "img", FindingCount: 1, HighestSeverity: "HIGH"}
	original := &imagetypes.UpdateInfo{State: "local", RebuildAdvice: advice}
	details := containertypes.Details{UpdateInfo: original}
	details.Labels = labels
	s.attachRebuildComposeInternal(t.Context(), &details)
	require.Equal(t, &imagetypes.RebuildCompose{Source: "build", Project: "demo", Service: "app", ProjectPath: "/srv/projects/demo"}, details.UpdateInfo.RebuildAdvice.Compose)
	require.Nil(t, advice.Compose, "the decorated advice is copied, not edited")
	require.Nil(t, original.RebuildAdvice.Compose)

	plain := containertypes.Details{UpdateInfo: &imagetypes.UpdateInfo{State: "local"}}
	plain.Labels = labels
	s.attachRebuildComposeInternal(t.Context(), &plain)
	require.Nil(t, plain.UpdateInfo.RebuildAdvice, "no advice, no mapping")
	standalone := containertypes.Details{UpdateInfo: &imagetypes.UpdateInfo{State: "local", RebuildAdvice: &imagetypes.RebuildAdvice{ImageID: "img", FindingCount: 1}}}
	s.attachRebuildComposeInternal(t.Context(), &standalone)
	require.Nil(t, standalone.UpdateInfo.RebuildAdvice.Compose, "a container without Compose labels gets no mapping")
	require.Equal(t, 1, calls)
}
