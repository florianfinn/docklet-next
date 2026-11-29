// Source: docklet-next/issues/634
// Revision: 35f39e8729df29cabccc10a4adc42b4b68220a7c
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original build-fact scope of container check projections; #647 platform-proven fallback.

package updater

import (
	"encoding/json"
	"testing"
	"time"

	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	"github.com/stretchr/testify/require"
)

// A target missing from the check's container results falls back to the
// image-level observation, which names no build of that container (#634).
func TestContainerCheckProjectionKeepsBuildFactsWithTheirContainer(t *testing.T) {
	built := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	own := time.Date(2026, 11, 25, 6, 0, 0, 0, time.UTC)
	response := &checkDTO.Response{ImageRef: "registry.example.com/app:latest", State: "rebuild", HasUpdate: true, Platform: "linux/amd64", CurrentCreated: &built, LatestCreated: &built, ContainerUpdates: map[string]*checkDTO.Response{"present": {ImageRef: "registry.example.com/app:latest", State: "rebuild", HasUpdate: true, Platform: "linux/amd64", LatestCreated: &own}}}
	for id, want := range map[string]*time.Time{"present": &own, "removed": nil} {
		got, err := containerCheckProjection(updateTarget{Name: "app", ContainerID: id, ImageRef: response.ImageRef}, response)
		require.NoError(t, err)
		info := got.ServiceUpdates["app"].UpdateInfo
		require.NotNil(t, info)
		require.Equal(t, want, info.LatestCreated, id)
		if want == nil {
			require.Nil(t, info.CurrentCreated)
			require.Equal(t, "linux/amd64", info.Platform, "candidate bookkeeping keeps its platform")
		}
	}
}

// A removed target with a known platform takes the image-level state only on
// the observed platform; a target without descriptor platform (classic store,
// one build per image ID) keeps the fallback. The response arrives as JSON, as
// from a remote agent's check (#647, path 5).
func TestContainerCheckProjectionNeedsTheObservedPlatform(t *testing.T) {
	wire, err := json.Marshal(checkDTO.Response{ImageRef: "registry.example.com/app:latest", State: "rebuild", HasUpdate: true, Platform: "linux/amd64", CheckTime: time.Now().UTC()})
	require.NoError(t, err)
	var response checkDTO.Response
	require.NoError(t, json.Unmarshal(wire, &response))
	for platform, want := range map[string]string{"linux/arm64": "unknown", "linux/amd64": "has_update", "": "has_update", "unknown": "has_update"} {
		got, err := containerCheckProjection(updateTarget{Name: "app", ContainerID: "removed", ImageRef: response.ImageRef, Platform: platform}, &response)
		require.NoError(t, err)
		require.Equal(t, want, got.Status, platform)
		require.Equal(t, want == "has_update", got.ServiceUpdates["app"].UpdateInfo.HasUpdate, platform)
	}
}
