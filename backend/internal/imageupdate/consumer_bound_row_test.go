// Source: docklet-next/issues/647
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original proof that consumer-bound reads leave the image-level row alone.

package imageupdate

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	registryService "github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/google/go-containerregistry/pkg/name"
	registryServer "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/require"
)

// The image-level row is the daemon-default observation. A read bound to one
// consumer's platform returns that consumer's result but never overwrites the
// row other consumers read (#647, path 1).
func TestConsumerBoundReadKeepsImageLevelRow(t *testing.T) {
	server := httptest.NewServer(registryServer.New())
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "http://")
	ref := host + "/app:stable"
	tag, err := name.NewTag(ref, name.Insecure)
	require.NoError(t, err)
	original, err := random.Image(256, 1)
	require.NoError(t, err)
	cfg, err := original.ConfigFile()
	require.NoError(t, err)
	cfg.OS, cfg.Architecture = "linux", "amd64"
	original, err = mutate.ConfigFile(original, cfg)
	require.NoError(t, err)
	oldDigest, err := original.Digest()
	require.NoError(t, err)
	oldID, err := original.ConfigName()
	require.NoError(t, err)
	next := *cfg
	next.Config.Labels = map[string]string{"synthetic-generation": "next"}
	updated, err := mutate.ConfigFile(original, &next)
	require.NoError(t, err)
	require.NoError(t, remote.Write(tag, updated, remote.WithContext(t.Context())))

	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/info") {
			_, _ = w.Write([]byte(`{"OSType":"linux","Architecture":"amd64"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"Id":%q,"RepoDigests":[%q],"Os":"linux","Architecture":"amd64","Config":{}}`, oldID.String(), host+"/app@"+oldDigest.String())
	}))
	defer daemon.Close()
	db := setupImageUpdateRegistryTestDBInternal(t)
	require.NoError(t, db.Create(&registryService.ContainerRegistry{URL: server.URL, Enabled: true, Insecure: true, RegistryType: "generic"}).Error)
	svc := NewImageUpdateService(db, nil, registryService.NewContainerRegistryService(db, nil, nil, nil), &docker.DockerClientService{Client: newImageUpdateTestDockerClientInternal(t, daemon)}, nil, nil, nil)

	seeded := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&ImageUpdateRecord{ID: oldID.String(), ImageID: oldID.String(), Repository: host + "/app", Tag: "stable", CheckTime: seeded, UpdateType: "digest"}).Error)

	bound, err := svc.readImageObservationAt(t.Context(), ref, "linux/amd64", nil, false)
	require.NoError(t, err)
	require.Equal(t, "rebuild", bound.State, "the consumer still gets its own result")
	var row ImageUpdateRecord
	require.NoError(t, db.First(&row, "id = ?", oldID.String()).Error)
	require.True(t, row.CheckTime.Equal(seeded), "a consumer-bound read must not overwrite the image-level row")
	require.False(t, row.HasUpdate)

	_, err = svc.readImageObservation(t.Context(), ref)
	require.NoError(t, err)
	require.NoError(t, db.First(&row, "id = ?", oldID.String()).Error)
	require.True(t, row.HasUpdate, "the daemon-default read writes the row")
}
