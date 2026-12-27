// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the volumes that a stack run holds.

package project

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/types/volume"
)

func TestStackRunHoldsVolumesOfTheModelAndOfItsContainers(t *testing.T) {
	db := setupProjectTestDB(t)
	projectsDir := t.TempDir()
	settingsService, err := newSettingsServiceForTest(t, t.Context(), db)
	require.NoError(t, err)
	require.NoError(t, settingsService.SetStringSetting(t.Context(), "projectsDirectory", projectsDir))
	rows := []container.Summary{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			_ = json.NewEncoder(w).Encode(rows)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)
	svc := NewProjectService(db, settingsService, nil, nil, &docker.DockerClientService{Client: newTestDockerClient(t, server)}, nil, nil, config.Load(), nil, nil)
	path := createComposeProjectDir(t, projectsDir, "shop")
	compose := "services:\n  db:\n    image: example/db:1\n    volumes:\n      - data:/data\n      - shared:/shared\n      - /srv/shop:/srv\n      - /cache\nvolumes:\n  data: {}\n  shared:\n    external: true\n    name: common\n"
	require.NoError(t, os.WriteFile(filepath.Join(path, "compose.yaml"), []byte(compose), 0o644))
	require.NoError(t, db.Create(&Project{ID: "shop", Name: "shop", DirName: new("shop"), Path: path, Status: ProjectStatusStopped}).Error)

	keys, err := svc.RuntimeVolumeKeys(t.Context(), "shop")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"shop_data", "common", volume.BindKey("/srv/shop")}, keys, "also before the first start")

	rows = []container.Summary{
		{ID: "own", Labels: map[string]string{api.ProjectLabel: "shop"}, Mounts: []container.MountPoint{{Type: "volume", Name: "former"}}},
		{ID: "foreign", Labels: map[string]string{api.ProjectLabel: "blog"}, Mounts: []container.MountPoint{{Type: "volume", Name: "blog_data"}}},
	}
	require.NoError(t, os.WriteFile(filepath.Join(path, "compose.yaml"), []byte("services: ["), 0o644))
	keys, err = svc.RuntimeVolumeKeys(t.Context(), "shop")
	require.NoError(t, err)
	require.Equal(t, []string{"former"}, keys, "an unreadable Compose file leaves the containers")
}
