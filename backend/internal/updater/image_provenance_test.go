// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original configured producer provenance regressions.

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
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	engineAPI "go.getarcane.app/updater"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestComposeProvenanceGate(t *testing.T) {
	for _, tc := range []struct {
		name, api, identity                         string
		containerd, infoFail, unmatched, wantsLocal bool
	}{
		{name: "loaded", api: "1.53", containerd: true, wantsLocal: true},
		{name: "build", api: "1.53", containerd: true, identity: `"Identity":{"Build":[{"Ref":"example-build"}]},`, wantsLocal: true},
		{name: "pull", api: "1.53", containerd: true, identity: `"Identity":{"Pull":[{"Repository":"registry.example.com/app"}]},`},
		{name: "classic", api: "1.53"},
		{name: "older", api: "1.52", containerd: true},
		{name: "unknown", api: "1.53", containerd: true, infoFail: true},
		{name: "unmatched-classic", api: "1.53", unmatched: true},
		{name: "unmatched-containerd", api: "1.53", containerd: true, unmatched: true, identity: `"Identity":{"Pull":[{"Repository":"registry.example.com/app"}]},`, wantsLocal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFixture(t)
			registryRequests := 0
			handler := registryserver.New()
			registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { registryRequests++; handler.ServeHTTP(w, r) }))
			t.Cleanup(registry.Close)
			repo := strings.TrimPrefix(registry.URL, "http://") + "/app"
			ref := repo + ":latest"
			img, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: "amd64"})
			require.NoError(t, err)
			tag, err := name.NewTag(ref, name.Insecure)
			require.NoError(t, err)
			require.NoError(t, remote.Write(tag, img))
			configID, err := img.ConfigName()
			require.NoError(t, err)
			id := configID.String()
			digest, err := img.Digest()
			require.NoError(t, err)
			descriptor := ""
			if tc.containerd {
				id = digest.String()
				descriptor = `"Descriptor":{"digest":"` + id + `","mediaType":"application/vnd.oci.image.manifest.v1+json"},`
			}

			daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/info"):
					if tc.infoFail {
						http.Error(w, "unavailable", 500)
						return
					}
					status := []any{}
					if tc.containerd {
						status = []any{[]string{"driver-type", "io.containerd.snapshotter.v1"}}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"DriverStatus": status, "OSType": "linux", "Architecture": "amd64"})
				case strings.Contains(r.URL.Path, "/images/"):
					repository := repo
					if tc.unmatched {
						repository = "registry.example.com/other"
					}
					_, _ = w.Write([]byte(`{` + tc.identity + descriptor + `"Id":"` + id + `","Os":"linux","Architecture":"amd64","RepoDigests":["` + repository + `@` + digest.String() + `"]}`))
				case strings.Contains(r.URL.Path, "/distribution/"):
					registryRequests++
					_ = json.NewEncoder(w).Encode(map[string]any{"Descriptor": map[string]any{"digest": digest.String()}})
				default:
					_, _ = w.Write([]byte(`[]`))
				}
			}))
			t.Cleanup(daemon.Close)
			c, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion(tc.api))
			require.NoError(t, err)
			t.Cleanup(func() { _ = c.Close() })
			dock := &docker.DockerClientService{Client: c}
			require.NoError(t, f.db.Create(&registries.ContainerRegistry{URL: registry.URL, Enabled: true, Insecure: true, RegistryType: "generic"}).Error)
			reg := registries.NewContainerRegistryService(f.db, func(context.Context) (registries.RegistryDaemonClient, error) { return c, nil }, kv.NewKVService(f.db), f.s.deps.Settings, registry.Client())
			engine, err := engineAPI.New(engineAPI.Config{DockerClientProvider: fakeDockerClientProviderInternal{client: c}, RegistryDigestResolver: reg})
			require.NoError(t, err)
			svc := &UpdaterService{engine: engine, deps: updaterDependenciesInternal{Docker: dock, ImageUpdates: imageupdate.NewImageUpdateService(f.db, nil, reg, dock, nil, nil, nil)}}
			registryRequests = 0
			record := svc.checkProjectServiceInternal(t.Context(), "stack", compose.ServiceConfig{Name: "app", Image: ref, Labels: map[string]string{"com.getarcaneapp.arcane.updater.strategy": "digest"}})
			if tc.wantsLocal {
				require.Equal(t, "local", record.UpdateInfo().State)
				require.Nil(t, record.LastError)
				require.Zero(t, registryRequests)
				// Rebuild advice needs the running image's own observation, not only the service row.
				var observed imageupdate.ImageUpdateRecord
				require.NoError(t, f.db.First(&observed, "id = ?", id).Error, "the local image gets its own observation")
				require.Equal(t, "local", observed.UpdateInfo().State)
			} else {
				if tc.unmatched {
					require.Equal(t, "local", record.UpdateInfo().State)
				} else {
					require.NotEqual(t, imageupdate.UpdateTypeLocal, record.UpdateType)
				}
				require.Positive(t, registryRequests)
				if !tc.infoFail && !tc.unmatched {
					require.Equal(t, "current", record.UpdateInfo().State)
				}
			}
		})
	}
}
