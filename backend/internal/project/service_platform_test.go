// Source: docklet-next/issues/634
// Revision: 35f39e8729df29cabccc10a4adc42b4b68220a7c
// Retrieved: 2026-11-26
// License: Apache-2.0
// Deviations: Original build-fact scope of configured service observations; #647 another pinned platform gets no result.

package project

import (
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	"github.com/stretchr/testify/require"
)

// A service's own row applies only on its pinned platform; after a
// platform-only Compose edit the row names another platform and gives no result.
func TestConfiguredServiceRecordScopesPinnedPlatform(t *testing.T) {
	built := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	ref := "registry.example.com/app:latest"
	for _, pinned := range []string{"", "linux/amd64", "linux/arm64"} {
		t.Run(pinned, func(t *testing.T) {
			service := types.ServiceConfig{Name: "web", Image: ref, Platform: pinned}
			record := imageupdate.ImageUpdateRecord{ID: "service", ProjectID: "project", ServiceName: "web", PolicyKey: imageref.UpdatePolicyKey(ref, nil), Repository: "registry.example.com/app", Tag: "latest", CheckTime: time.Now().UTC(), HasUpdate: true, Platform: new("native-v1:classic:linux/amd64"), CurrentDigest: new("sha256:" + strings.Repeat("a", 64)), LatestDigest: new("sha256:" + strings.Repeat("b", 64)), CurrentCreated: &built, LatestCreated: &built}
			summary := BuildConfiguredUpdateInfo("project", []types.ServiceConfig{service}, nil, []imageupdate.ImageUpdateRecord{record})
			info := summary.ServiceUpdates["web"].UpdateInfo
			if pinned == "linux/arm64" {
				require.Nil(t, info, "another platform's observation is no result for this service")
				require.False(t, summary.HasUpdate)
				require.Zero(t, summary.CheckedImageCount)
				return
			}
			require.NotNil(t, info)
			require.True(t, info.HasUpdate)
			require.Equal(t, "linux/amd64", info.Platform)
			require.NotNil(t, info.LatestCreated)
		})
	}
}
