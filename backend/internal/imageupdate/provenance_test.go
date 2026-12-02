// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original decoded daemon provenance and persistence regressions.

package imageupdate

import (
	"encoding/json"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	registries "github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/google/go-containerregistry/pkg/name"
	registryserver "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegistryProvenanceProducers(t *testing.T) {
	for _, tc := range []struct {
		name, api, identity                         string
		containerd, infoFail, unmatched, wantsLocal bool
	}{
		{name: "loaded", api: "1.53", containerd: true, wantsLocal: true},
		{name: "pull", api: "1.53", containerd: true, identity: `"Identity":{"Pull":[{"Repository":"registry.example.com/app"}]},`},
		{name: "build", api: "1.53", containerd: true, identity: `"Identity":{"Build":[{"Ref":"example-build"}]},`, wantsLocal: true},
		{name: "classic", api: "1.53"},
		{name: "older", api: "1.52", containerd: true},
		{name: "unknown", api: "1.53", containerd: true, infoFail: true},
		{name: "unmatched", api: "1.52", unmatched: true, wantsLocal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			registryHandler := registryserver.New()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; registryHandler.ServeHTTP(w, r) }))
			t.Cleanup(server.Close)
			repo := strings.TrimPrefix(server.URL, "http://") + "/app"
			ref := repo + ":1.0.0"
			img, err := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: "amd64"})
			require.NoError(t, err)
			tag, err := name.NewTag(ref, name.Insecure)
			require.NoError(t, err)
			require.NoError(t, remote.Write(tag, img))
			id, err := img.ConfigName()
			require.NoError(t, err)
			digest, err := img.Digest()
			require.NoError(t, err)
			imageID := id.String()
			descriptor := ""
			if tc.containerd {
				imageID = digest.String()
				descriptor = `"Descriptor":{"digest":"` + imageID + `","mediaType":"application/vnd.oci.image.manifest.v1+json"},`
			}

			// One Info per operation; a failed read is retried once (#747).
			infoCalls, perOperation := 0, 1
			if tc.infoFail {
				perOperation = 2
			}
			daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/info") {
					infoCalls++
					if tc.infoFail {
						http.Error(w, "unavailable", 500)
						return
					}
					status := []any{}
					if tc.containerd {
						status = []any{[]string{"driver-type", "io.containerd.snapshotter.v1"}}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"OSType": "linux", "Architecture": "amd64", "DriverStatus": status})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/containers/json") {
					_, _ = w.Write([]byte(`[]`))
					return
				}
				repository := repo
				if tc.unmatched {
					repository = "registry.example.com/other"
				}
				_, _ = w.Write([]byte(`{` + tc.identity + descriptor + `"Id":"` + imageID + `","Os":"linux","Architecture":"amd64","RepoDigests":["` + repository + `@` + digest.String() + `"]}`))
			}))
			t.Cleanup(daemon.Close)
			cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion(tc.api))
			require.NoError(t, err)
			t.Cleanup(func() { _ = cli.Close() })
			db := setupImageUpdateRegistryTestDBInternal(t)
			require.NoError(t, db.Create(&registries.ContainerRegistry{URL: server.URL, Enabled: true, Insecure: true, RegistryType: "generic"}).Error)
			svc := NewImageUpdateService(db, nil, registries.NewContainerRegistryService(db, nil, nil, nil), &docker.DockerClientService{Client: cli}, nil, nil, nil)
			requests = 0
			result, err := svc.ReadUpdateInfo(t.Context(), ref)
			require.NoError(t, err)
			if tc.infoFail {
				require.Equal(t, "unknown", result.State)
			} else if tc.wantsLocal {
				require.Equal(t, "local", result.State)
				require.Zero(t, requests)
			} else {
				require.Equal(t, "current", result.State)
				require.Positive(t, requests)
			}
			require.Equal(t, perOperation, infoCalls)
			snapshot, err := svc.inspectLocalImageSnapshotInternal(t.Context(), ref, nil)
			require.NoError(t, err)
			// Legacy snapshot deliberately accepts any usable digest, even another repository's.
			require.Equal(t, tc.wantsLocal && !tc.unmatched, snapshot.IsLocalBuild)
			require.Equal(t, 2*perOperation, infoCalls)
			_, nativeErr := svc.NativeObservation(t.Context(), ref, "", "linux/amd64")
			_, serviceErr := svc.NativeServiceObservation(t.Context(), ref, "", "linux/amd64", "stack", "app")
			if tc.wantsLocal {
				require.ErrorIs(t, nativeErr, ErrLocalImage)
				require.ErrorIs(t, serviceErr, ErrLocalImage)
			} else {
				require.NoError(t, nativeErr)
				require.NoError(t, serviceErr)
			}
			require.Equal(t, 4*perOperation, infoCalls)

		})
	}
}

func TestLocalConsumerRowsReplaceEarlierErrors(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	id := "sha256:" + strings.Repeat("a", 64)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			_, _ = w.Write([]byte(`{"DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(`{"Id":"` + id + `","RepoDigests":["registry.example.com/app@` + id + `"]}`))
		}
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	svc := NewImageUpdateService(db, nil, nil, &docker.DockerClientService{Client: cli}, nil, nil, nil)
	old := time.Now().UTC().Add(-time.Hour)
	for _, pair := range [][2]string{{"same", id}, {"other", "sha256:" + strings.Repeat("b", 64)}} {
		require.NoError(t, db.Create(&ImageUpdateRecord{ID: "container::" + pair[0], ContainerID: pair[0], ImageID: pair[1], Repository: "registry.example.com/app", Tag: "latest", CheckTime: old, LastError: new("earlier error"), Platform: new("native-v1:classic:linux/amd64"), HasUpdate: true, CurrentCreated: &old, LatestCreated: &old, LatestManifest: new(id), CurrentDigest: new(id), LatestDigest: new("sha256:" + strings.Repeat("c", 64)), LatestVersion: new("2.0")}).Error)
	}
	result, err := svc.ReadUpdateInfo(t.Context(), "registry.example.com/app:latest")
	require.NoError(t, err)
	require.Equal(t, "local", result.State)
	for _, key := range []string{"same", "other"} {
		var row ImageUpdateRecord
		require.NoError(t, db.First(&row, "id=?", "container::"+key).Error)
		require.False(t, row.HasUpdate)
		require.True(t, row.CheckTime.After(old))
		require.Nil(t, row.Platform)
		require.Nil(t, row.CurrentCreated)
		require.Nil(t, row.LatestCreated)
		require.Nil(t, row.LatestManifest)
		require.Nil(t, row.CurrentDigest, "no registry evidence survives a local or invalidated row")
		require.Nil(t, row.LatestDigest)
		require.Nil(t, row.LatestVersion)
		if key == "same" {
			require.Nil(t, row.LastError)
			require.Equal(t, "local", row.UpdateInfo().State)
		} else {
			require.NotNil(t, row.LastError)
			require.Equal(t, "error", row.UpdateInfo().State)
		}
	}
}

func TestLocalOnlyInspectFailurePreservesRows(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	const repository = "registry.example.com/app"
	const ref = repository + ":latest"
	id := "sha256:" + strings.Repeat("a", 64)
	checked := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&ImageUpdateRecord{
		ID: id, ImageID: id, Repository: repository, Tag: "latest",
		CheckTime: checked, UpdateType: UpdateTypeLocal,
	}).Error)
	var inspects atomic.Int32
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`))
			return
		}
		if strings.Contains(r.URL.Path, "/images/") {
			inspects.Add(1)
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	svc := NewImageUpdateService(db, nil, nil, &docker.DockerClientService{Client: cli}, nil, nil, nil)

	result, err := svc.ReadLocalUpdateInfo(t.Context(), ref+"@"+id)
	require.NoError(t, err)
	require.Equal(t, "unchecked", result.State)
	require.Zero(t, inspects.Load(), "digest references skip image inspection")

	_, inspectErr := svc.ReadLocalUpdateInfo(t.Context(), ref)
	var stored ImageUpdateRecord
	require.NoError(t, db.First(&stored, "id = ?", id).Error)
	require.Equal(t, "local", stored.UpdateInfo().State, "inspect failure leaves prior observations intact")
	require.True(t, checked.Equal(stored.CheckTime))
	require.Error(t, inspectErr)
	require.EqualValues(t, 1, inspects.Load())
}

// A failed container list keeps the proven image-level local result and leaves consumer rows untouched.
func TestLocalCheckSurvivesAFailedContainerList(t *testing.T) {
	db := setupImageUpdateRegistryTestDBInternal(t)
	id := "sha256:" + strings.Repeat("a", 64)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			_, _ = w.Write([]byte(`{"DriverStatus":[["driver-type","io.containerd.snapshotter.v1"]]}`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"message":"daemon busy"}`))
		default:
			_, _ = w.Write([]byte(`{"Id":"` + id + `","RepoDigests":["registry.example.com/app@` + id + `"]}`))
		}
	}))
	t.Cleanup(daemon.Close)
	cli, err := client.New(client.WithHost(daemon.URL), client.WithAPIVersion("1.53"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	svc := NewImageUpdateService(db, nil, nil, &docker.DockerClientService{Client: cli}, nil, nil, nil)
	old := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&ImageUpdateRecord{ID: "container::other", ContainerID: "other", ImageID: "sha256:" + strings.Repeat("b", 64), Repository: "registry.example.com/app", Tag: "latest", CheckTime: old, LastError: new("earlier error")}).Error)

	result, err := svc.ReadUpdateInfo(t.Context(), "registry.example.com/app:latest")
	require.NoError(t, err)
	require.Equal(t, "local", result.State)
	var stored ImageUpdateRecord
	require.NoError(t, db.First(&stored, "id = ?", id).Error)
	require.Equal(t, "local", stored.UpdateInfo().State)
	var consumer ImageUpdateRecord
	require.NoError(t, db.First(&consumer, "id = ?", "container::other").Error)
	require.True(t, old.Equal(consumer.CheckTime), "consumer rows stay untouched without an enumeration")
}
