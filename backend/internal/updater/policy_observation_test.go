// Source: docklet-next/docs/design/update-policies.md
// Revision: cdfe93c3dd2557cb21586ae542ebc05cae9bc0af
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Real registry manifests and controlled Docker reads feed the actual configured-service producer.

package updater

import (
	"context"
	"encoding/json"
	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/kv"
	registries "github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/google/go-containerregistry/pkg/name"
	registryserver "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	registryTypes "github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/updater"
	"go.getarcane.app/updater/labels"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPolicyConfiguredObservationHasComparableCandidateWithoutEffects(t *testing.T) {
	testPolicyNativeObservation(t, "classic", false)
}
func TestProjectPolicyIdentityRoles(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		for _, equal := range []bool{false, true} {
			t.Run(store+map[bool]string{true: "/same-config", false: "/changed-config"}[equal], func(t *testing.T) { testPolicyNativeObservation(t, store, equal) })
		}
	}
}
func testPolicyNativeObservation(t *testing.T, store string, sameConfig bool, options ...string) {
	f := newPolicyFixture(t)
	requested, arch, variant, moved, fenced := "linux/amd64", "amd64", "", "", false
	for _, option := range options {
		if option == "install-fence" {
			fenced = true
		} else if strings.HasPrefix(option, "moved-") {
			moved = option
		} else {
			requested = option
			arch = "arm"
			variant = "v7"
			if strings.Contains(option, "arm64") {
				arch = "arm64"
				variant = "v8"
			}
		}
	}
	registry := httptest.NewServer(registryserver.New(registryserver.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(registry.Close)
	repository := strings.TrimPrefix(registry.URL, "http://") + "/example/app"
	makeImage := func(marker string) v1.Image {
		built := map[string]time.Time{"old": time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC), "next": time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)}[marker]
		img, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: arch, Variant: variant, Created: v1.Time{Time: built}, Config: v1.Config{Labels: map[string]string{"org.opencontainers.image.version": "1.0.0", "example.marker": marker}}})
		require.NoError(t, err)
		return img
	}
	old, next := makeImage("old"), makeImage("next")
	if sameConfig {
		next = mutate.MediaType(old, registryTypes.OCIManifestSchema1)
	}
	oldDigest, err := old.Digest()
	require.NoError(t, err)
	nextDigest, err := next.Digest()
	require.NoError(t, err)
	id, err := old.ConfigName()
	require.NoError(t, err)
	for tag, img := range map[string]v1.Image{"retained": old, "1.0.0": next} {
		ref, err := name.NewTag(repository+":"+tag, name.Insecure)
		require.NoError(t, err)
		if arch == "amd64" {
			require.NoError(t, remote.Write(ref, img, remote.WithContext(t.Context())))
		} else {
			descriptorVariant := ""
			if arch == "arm64" {
				descriptorVariant = "v8"
			}
			index := mutate.AppendManifests(empty.Index, mutate.IndexAddendum{Add: img, Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: arch, Variant: descriptorVariant}}})
			require.NoError(t, remote.WriteIndex(ref, index, remote.WithContext(t.Context())))
		}
	}
	effects := 0
	var onContainerList func()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			effects++
			w.WriteHeader(500)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/info") {
			_, _ = w.Write([]byte(`{"OSType":"linux","Architecture":"x86_64"}`))
			return
		}
		if strings.Contains(r.URL.Path, "/distribution/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"Descriptor": map[string]any{"digest": nextDigest.String()}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			// The container list follows the local identity reads and precedes the candidate lookup.
			if onContainerList != nil {
				defer onContainerList()
			}
			if moved != "" {
				listed := id.String()
				if store == "containerd" {
					listed = "sha256:" + strings.Repeat("d", 64)
				}
				if moved == "moved-listed" {
					listed = "sha256:" + strings.Repeat("f", 64)
				}
				_ = json.NewEncoder(w).Encode([]any{map[string]any{"Id": "consumer", "ImageID": listed, "Labels": map[string]string{"com.docker.compose.project": "example-stack", "com.docker.compose.service": "app"}}})
			} else {
				_, _ = w.Write([]byte("[]"))
			}
			return
		}
		if strings.Contains(r.URL.Path, "/containers/consumer/json") {
			local := id.String()
			if store == "containerd" {
				local = "sha256:" + strings.Repeat("d", 64)
			}
			if moved == "moved-inspected" {
				local = "sha256:" + strings.Repeat("f", 64)
			}
			row := map[string]any{"Image": local}
			if store == "containerd" {
				row["ImageManifestDescriptor"] = map[string]any{"digest": oldDigest.String(), "mediaType": "application/vnd.oci.image.manifest.v1+json", "platform": map[string]any{"os": "linux", "architecture": arch, "variant": variant}}
			}
			_ = json.NewEncoder(w).Encode(row)
			return
		}
		if strings.Contains(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/json") {
			localID := id.String()
			if store == "containerd" {
				localID = "sha256:" + strings.Repeat("d", 64)
				if r.URL.Query().Get("platform") != "" {
					localID = oldDigest.String()
				}
			}
			// An unqualified containerd inspect may describe another platform's config.
			created := "2026-11-12T08:00:00Z"
			if store == "containerd" && r.URL.Query().Get("platform") == "" {
				created = "2026-01-01T00:00:00Z"
			}
			row := map[string]any{"Id": localID, "Created": created, "Os": "linux", "Architecture": arch, "Variant": variant, "RepoDigests": []string{repository + "@" + oldDigest.String()}, "Config": map[string]any{"Labels": map[string]string{"org.opencontainers.image.version": "1.0.0"}}}
			if store == "containerd" {
				mediaType := "application/vnd.oci.image.index.v1+json"
				if r.URL.Query().Get("platform") != "" {
					mediaType = "application/vnd.oci.image.manifest.v1+json"
				}
				row["Descriptor"] = map[string]any{"digest": localID, "mediaType": mediaType}
			}
			_ = json.NewEncoder(w).Encode(row)
			return
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.49"), client.WithHTTPClient(daemon.Client()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	dockerSvc := &docker.DockerClientService{Client: cli}
	registrySvc := registries.NewContainerRegistryService(f.db, func(context.Context) (registries.RegistryDaemonClient, error) { return cli, nil }, kv.NewKVService(f.db), f.s.deps.Settings, registry.Client())
	observed := imageupdate.NewImageUpdateService(f.db, f.s.deps.Settings, registrySvc, dockerSvc, nil, nil, nil)
	engine, err := updater.New(updater.Config{DockerClientProvider: fakeDockerClientProviderInternal{client: cli}, RegistryDigestResolver: registrySvc})
	require.NoError(t, err)
	service := &UpdaterService{engine: engine, deps: updaterDependenciesInternal{ImageUpdates: observed, RegistryDigestResolver: registrySvc}}
	fence := observed.ProjectInstallFence("example-stack")
	if fenced {
		// The install stamp of the candidate is recorded right after the check captured A (#803).
		nextConfig, e := next.ConfigName()
		require.NoError(t, e)
		installed := map[string]imageupdate.InstalledImage{"app": {ImageID: nextConfig.String()}}
		if store == "containerd" {
			installed["app"] = imageupdate.InstalledImage{ImageID: "sha256:" + strings.Repeat("d", 64), Digest: nextDigest.String()}
		}
		key := installed["app"].ImageID
		if store == "containerd" {
			key = installed["app"].Digest
		}
		acked := imageupdate.ImageUpdateRecord{ID: "project::example-stack::app", ProjectID: "example-stack", ServiceName: "app", Repository: repository, Tag: "1.0.0", CheckTime: time.Now().UTC(), Platform: new("native-v1:" + store + ":linux/amd64"), CurrentDigest: &key, LatestDigest: &key, UpdateType: imageupdate.UpdateTypeDigest}
		require.NoError(t, f.db.Create(&acked).Error)
		onContainerList = func() {
			onContainerList = nil
			require.NoError(t, observed.MarkProjectServicesInstalled(t.Context(), "example-stack", installed, installed))
		}
	}
	record := service.checkProjectServiceInternal(t.Context(), "example-stack", compose.ServiceConfig{Name: "app", Platform: requested, Image: repository + ":1.0.0", Labels: map[string]string{labels.LabelUpdateStrategy: "digest"}}, "example-stack")
	if fenced {
		require.Nil(t, onContainerList, "the stamp happened during the observation")
		require.Nil(t, record.LastError)
		require.True(t, record.HasUpdate, "the check observed A with candidate B")
		got, err := observed.SaveProjectChecks(t.Context(), "example-stack", fence, []imageupdate.ImageUpdateRecord{record})
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.False(t, got[0].HasUpdate, "the answer is the acknowledged row")
		var stored imageupdate.ImageUpdateRecord
		require.NoError(t, f.db.First(&stored, "id = ?", "project::example-stack::app").Error)
		require.False(t, stored.HasUpdate)
		require.Equal(t, *stored.LatestDigest, *stored.CurrentDigest)
		fresh, err := observed.SaveProjectChecks(t.Context(), "example-stack", observed.ProjectInstallFence("example-stack"), []imageupdate.ImageUpdateRecord{record})
		require.NoError(t, err)
		require.True(t, fresh[0].HasUpdate, "a save under a fence taken after the stamp is not dropped")
		return
	}
	if moved != "" {
		require.NotNil(t, record.LastError)
		require.False(t, record.HasUpdate)
		require.Zero(t, effects)
		return
	}
	if record.LastError != nil {
		t.Fatalf("configured observation failed: %s", *record.LastError)
	}
	require.NotNil(t, record.Platform)
	wantPlatform := requested
	if arch == "arm" {
		wantPlatform = "linux/arm/v7"
	}
	if arch == "arm64" {
		wantPlatform = "linux/arm64"
	}
	require.Equal(t, wantPlatform, record.UpdateInfo().Platform)
	require.NotNil(t, record.CurrentDigest)
	if store == "classic" {
		require.Equal(t, id.String(), *record.CurrentDigest)
	} else {
		require.Equal(t, oldDigest.String(), *record.CurrentDigest)
	}
	require.NotNil(t, record.LatestDigest)
	nextConfig, e := next.ConfigName()
	require.NoError(t, e)
	if store == "classic" {
		require.Equal(t, nextConfig.String(), *record.LatestDigest)
	} else {
		require.Equal(t, nextDigest.String(), *record.LatestDigest)
	}
	want := "rebuild"
	if store == "classic" && sameConfig {
		want = "current"
	}
	require.Equal(t, want, record.UpdateInfo().State)
	require.Equal(t, want != "current", record.HasUpdate)
	// The configured stack check stores both image config build times.
	wantLatest := "2026-11-24T06:00:00Z"
	if sameConfig {
		wantLatest = "2026-11-12T08:00:00Z"
	}
	require.NotNil(t, record.CurrentCreated)
	require.NotNil(t, record.LatestCreated)
	require.Equal(t, "2026-11-12T08:00:00Z", record.CurrentCreated.Format(time.RFC3339))
	require.Equal(t, wantLatest, record.LatestCreated.Format(time.RFC3339))
	require.Zero(t, effects)
}

// A stack check whose registry-backed A→B observation overlaps an install
// stamp keeps the acknowledged row, on the classic and containerd stores (#803).
func TestProjectCheckInstallFenceStores(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		t.Run(store, func(t *testing.T) { testPolicyNativeObservation(t, store, false, "install-fence") })
	}
}

func TestPolicyMovedTagFenceStores(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		for _, moved := range []string{"moved-listed", "moved-inspected"} {
			t.Run(store+"/"+moved, func(t *testing.T) { testPolicyNativeObservation(t, store, false, moved) })
		}
	}
}
func TestPolicyARMPlatformsStores(t *testing.T) {
	for _, store := range []string{"classic", "containerd"} {
		for _, platform := range []string{"linux/arm", "linux/arm/v7", "linux/arm64", "linux/arm64/v8"} {
			t.Run(store+"/"+platform, func(t *testing.T) { testPolicyNativeObservation(t, store, false, platform) })
		}
	}
}
