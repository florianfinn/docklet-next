// Source: docklet-next/issues/647
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original platform-proof tests for project update summaries.

package project

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	projectdetails "github.com/florianfinn/docklet-next/backend/internal/project/children/details"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
)

func platformDescriptor(arch string) *ocispec.Descriptor {
	return &ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Digest: digest.Digest("sha256:" + strings.Repeat("e", 64)), Platform: &ocispec.Platform{OS: "linux", Architecture: arch}}
}

func sharedInfo(ref, state string, hasUpdate bool) *imagetypes.UpdateInfo {
	return &imagetypes.UpdateInfo{ImageRef: ref, State: state, HasUpdate: hasUpdate, CheckTime: time.Date(2026, 11, 29, 6, 0, 0, 0, time.UTC), ObservedPlatform: "linux/amd64"}
}

// A runtime-only stack runs one image on two platforms. Only the amd64 container
// is proven; the arm64 service gets its own empty envelope, so the web never
// falls back to the amd64 reference entry, and the project is not up to date.
func TestRuntimeOnlyMixedPlatformsNeverBorrowAnotherPlatform(t *testing.T) {
	for _, tc := range []struct {
		name           string
		webRef, armRef string
		reversed       bool
		update         bool
	}{
		{name: "current", webRef: "nginx:latest", armRef: "nginx:latest"},
		{name: "reversed", webRef: "nginx:latest", armRef: "nginx:latest", reversed: true},
		{name: "equivalent spellings", webRef: "docker.io/library/nginx:latest", armRef: "nginx:latest"},
		{name: "proven update kept", webRef: "nginx:latest", armRef: "nginx:latest", update: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := "current"
			if tc.update {
				state = "rebuild"
			}
			base := map[string]*imagetypes.UpdateInfo{tc.webRef: sharedInfo(tc.webRef, "current", false)}
			services := []projecttypes.RuntimeService{
				{Name: "web", Image: tc.webRef, ContainerID: "web-1", ImageManifestDescriptor: platformDescriptor("amd64")},
				{Name: "worker", Image: tc.armRef, ContainerID: "worker-1", ImageManifestDescriptor: platformDescriptor("arm64")},
			}
			if tc.reversed {
				services[0], services[1] = services[1], services[0]
			}
			scoped := map[string]*imagetypes.UpdateInfo{"web-1": sharedInfo(tc.webRef, state, tc.update)}
			summary := runtimeUpdateSummary([]string{tc.webRef, tc.armRef}, base, services, scoped)

			require.NotNil(t, summary.ServiceUpdates["web"].UpdateInfo)
			require.Equal(t, state, summary.ServiceUpdates["web"].UpdateInfo.State)
			worker, ok := summary.ServiceUpdates["worker"]
			require.True(t, ok, "the unproven service needs its own envelope")
			require.Nil(t, worker.UpdateInfo)
			require.NotEqual(t, "up_to_date", summary.Status)
			if tc.update {
				require.Equal(t, "has_update", summary.Status, "a proven update stays visible")
			} else {
				require.Less(t, summary.CheckedImageCount, summary.ImageCount)
			}
			// The wire form keeps the envelope without a result.
			encoded, err := json.Marshal(summary.ServiceUpdates["worker"])
			require.NoError(t, err)
			require.JSONEq(t, `{"imageRef":"`+tc.armRef+`"}`, string(encoded))
		})
	}
}

// Containers on the observed platform, and classic rows without a shared
// index, keep the reference result: the default platform does not regress.
func TestRuntimeOnlyDefaultPlatformKeepsReferenceResult(t *testing.T) {
	for _, observed := range []string{"linux/amd64", ""} {
		ref := "nginx:latest"
		info := sharedInfo(ref, "current", false)
		info.ObservedPlatform = observed
		var descriptor *ocispec.Descriptor
		if observed != "" {
			descriptor = platformDescriptor("amd64")
		}
		services := []projecttypes.RuntimeService{{Name: "web", Image: ref, ContainerID: "web-1", ImageManifestDescriptor: descriptor}, {Name: "web", Image: ref, ContainerID: "web-2", ImageManifestDescriptor: descriptor}}
		summary := runtimeUpdateSummary([]string{ref}, map[string]*imagetypes.UpdateInfo{ref: info}, services, nil)
		require.Equal(t, "up_to_date", summary.Status, observed)
		require.Equal(t, "current", summary.ServiceUpdates["web"].UpdateInfo.State)
	}
}

// Unknown and unchecked entries are shown but never count as checked; an
// error still counts as an error.
func TestUnknownEntriesNeverCountAsChecked(t *testing.T) {
	ref := "nginx:latest"
	for _, tc := range []struct {
		info   imagetypes.UpdateInfo
		status string
		errors int
	}{
		{imagetypes.UpdateInfo{State: "unknown"}, "unknown", 0},
		{imagetypes.UpdateInfo{State: "unchecked"}, "unknown", 0},
		{imagetypes.UpdateInfo{State: "unknown", Error: "The update check could not be completed."}, "error", 1},
		{imagetypes.UpdateInfo{State: "current"}, "up_to_date", 0},
	} {
		summary := buildUpdateInfoSummary([]string{ref}, map[string]*imagetypes.UpdateInfo{ref: &tc.info})
		require.Equal(t, tc.status, summary.Status, tc.info.State)
		require.Equal(t, tc.errors, summary.ErrorCount)
		require.Equal(t, tc.info.State == "current", summary.CheckedImageCount == 1)
		require.Contains(t, summary.UpdateInfoByRef, ref, "the entry stays visible")
	}
	mixed := buildUpdateInfoSummary([]string{"a:1", "b:1"}, map[string]*imagetypes.UpdateInfo{"a:1": {State: "current"}, "b:1": {State: "unknown"}})
	require.Equal(t, "unknown", mixed.Status)
	require.Equal(t, 1, mixed.CheckedImageCount)
}

// A configured digest service pinned to another platform never takes the
// shared reference result, and a clean result observed on another platform
// never clears its update preview.
func TestConfiguredServiceNeedsItsOwnPlatform(t *testing.T) {
	ref := "registry.example.com/app:latest"
	labels := types.Labels{"com.getarcaneapp.arcane.updater.strategy": "digest"}
	byRef := map[string]*imagetypes.UpdateInfo{ref: sharedInfo(ref, "rebuild", true)}
	for _, pinned := range []string{"", "linux/amd64", "linux/arm64"} {
		service := types.ServiceConfig{Name: "web", Image: ref, Platform: pinned, Labels: labels}
		info := BuildConfiguredUpdateInfo("project", []types.ServiceConfig{service}, byRef, nil).ServiceUpdates["web"].UpdateInfo
		require.Equal(t, pinned != "linux/arm64", info != nil, pinned)
	}

	// Preview: the arm64 service's own row reports an update; the shared amd64
	// row and a runtime result share its clean check.
	clean := sharedInfo(ref, "current", false)
	clean.CurrentDigest, clean.LatestDigest = "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("a", 64)
	service := types.ServiceConfig{Name: "web", Image: ref, Platform: "linux/arm64", Labels: labels}
	record := imageupdate.ImageUpdateRecord{ID: "service", ProjectID: "project", ServiceName: "web", PolicyKey: imageref.UpdatePolicyKey(ref, labels), Repository: "registry.example.com/app", Tag: "latest", CheckTime: clean.CheckTime.Add(-time.Hour), HasUpdate: true, UpdateType: "digest", Platform: new("native-v1:containerd:linux/arm64"), CurrentDigest: new("sha256:" + strings.Repeat("b", 64)), LatestDigest: new("sha256:" + strings.Repeat("c", 64))}
	runtime := *clean
	summary := BuildConfiguredUpdateInfo("project", []types.ServiceConfig{service}, map[string]*imagetypes.UpdateInfo{ref: clean}, []imageupdate.ImageUpdateRecord{record}, map[string]*imagetypes.UpdateInfo{"web": &runtime})
	require.True(t, summary.HasUpdate, "another platform's clean result must not clear the preview")
}

// An update observed on amd64 never reaches a project whose only consumer of
// that reference runs on arm64; a proven amd64 consumer keeps it (S1-1).
func TestUnprovenBaseUpdateNeverReachesTheSummary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		arches []string
		want   string
	}{
		{"arm64 only", []string{"arm64"}, "unknown"},
		{"arm64 first, amd64 proven by the base", []string{"arm64", "amd64"}, "has_update"},
		{"amd64 proven by the base, arm64 second", []string{"amd64", "arm64"}, "has_update"},
		{"replicas of one service, arm64 first", []string{"arm64", "amd64"}, "has_update"},
		{"replicas of one service, amd64 first", []string{"amd64", "arm64"}, "has_update"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := "docker.io/library/nginx:latest"
			base := map[string]*imagetypes.UpdateInfo{ref: sharedInfo(ref, "rebuild", true)}
			var services []projecttypes.RuntimeService
			replicas := strings.HasPrefix(tc.name, "replicas")
			for i, arch := range tc.arches {
				name := arch
				if replicas {
					name = "web"
				}
				services = append(services, projecttypes.RuntimeService{Name: name, Image: "nginx:latest", ContainerID: arch + string(rune('0'+i)), ImageManifestDescriptor: platformDescriptor(arch)})
			}
			summary := runtimeUpdateSummary([]string{"nginx:latest"}, base, services, nil)
			require.Equal(t, tc.want, summary.Status)
			require.Equal(t, tc.want == "has_update", summary.HasUpdate)
			if replicas {
				require.Nil(t, summary.ServiceUpdates["web"].UpdateInfo, "one unproven replica leaves its service without a result")
				return
			}
			require.Nil(t, summary.ServiceUpdates["arm64"].UpdateInfo)
		})
	}
}

// After a configured platform edit, the container still running the old
// platform gives the service no result, neither as state nor to clear its
// preview; a container on the configured platform keeps both (S1-2).
func TestConfiguredPlatformEditIgnoresTheOldContainer(t *testing.T) {
	ref := "registry.example.com/app:latest"
	for _, strategy := range []string{"digest", "tag"} {
		labels := types.Labels{"com.getarcaneapp.arcane.updater.strategy": strategy}
		for _, pinned := range []string{"linux/arm64", "linux/amd64"} {
			t.Run(strategy+"/"+pinned, func(t *testing.T) {
				service := types.ServiceConfig{Name: "web", Image: ref, Platform: pinned, Labels: labels}
				running := []projecttypes.RuntimeService{{Name: "web", Image: ref, ContainerID: "web-1", ContainerLabels: map[string]string(labels), ImageManifestDescriptor: platformDescriptor("amd64")}}
				scoped := map[string]*imagetypes.UpdateInfo{"web-1": sharedInfo(ref, "current", false)}
				runtime := projectdetails.ConfiguredRuntimeServiceUpdateInfo([]types.ServiceConfig{service}, running, scoped)
				summary := BuildConfiguredUpdateInfo("project", []types.ServiceConfig{service}, nil, nil, runtime)
				info := summary.ServiceUpdates["web"].UpdateInfo
				if pinned == "linux/arm64" {
					require.Nil(t, info, "an amd64 container's result is no result for an arm64 service")
					require.NotEqual(t, "up_to_date", summary.Status)
				} else {
					require.NotNil(t, info)
					require.Equal(t, "up_to_date", summary.Status)
				}

				// Preview: the service's own row reports an update; a clean result of
				// another platform must not clear it.
				record := imageupdate.ImageUpdateRecord{ID: "service", ProjectID: "project", ServiceName: "web", PolicyKey: imageref.UpdatePolicyKey(ref, labels), Repository: "registry.example.com/app", Tag: "latest", CheckTime: time.Date(2026, 11, 29, 5, 0, 0, 0, time.UTC), HasUpdate: true, UpdateType: "digest", Platform: new("native-v1:containerd:" + pinned), CurrentDigest: new("sha256:" + strings.Repeat("b", 64)), LatestDigest: new("sha256:" + strings.Repeat("c", 64))}
				previewed := BuildConfiguredUpdateInfo("project", []types.ServiceConfig{service}, nil, []imageupdate.ImageUpdateRecord{record}, runtime)
				if pinned == "linux/arm64" {
					require.True(t, previewed.HasUpdate, "another platform's clean result must not clear the preview")
				}
			})
		}
	}
}
