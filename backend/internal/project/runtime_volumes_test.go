// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for the volumes that a stack run holds.

package project

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compose "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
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

	keys, err := svc.RuntimeVolumeKeys(t.Context(), "shop", "")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"shop_data", "common", volume.BindKey("/srv/shop")}, keys, "also before the first start")

	rows = []container.Summary{
		{ID: "own", Labels: map[string]string{api.ProjectLabel: "shop"}, Mounts: []container.MountPoint{{Type: "volume", Name: "former"}}},
		{ID: "foreign", Labels: map[string]string{api.ProjectLabel: "blog"}, Mounts: []container.MountPoint{{Type: "volume", Name: "blog_data"}}},
	}
	require.NoError(t, os.WriteFile(filepath.Join(path, "compose.yaml"), []byte("services: ["), 0o644))
	keys, err = svc.RuntimeVolumeKeys(t.Context(), "shop", "")
	require.NoError(t, err)
	require.Equal(t, []string{"former"}, keys, "an unreadable Compose file leaves the containers")
}

// Restore of a point whose Compose file mounts another volume than the current one.
func TestRestoreOfAPointHoldsTheVolumesOfThePoint(t *testing.T) {
	f := newLifecycleFixture(t)
	file := filepath.Join(f.project.Path, "compose.yaml")
	with := func(name string) string {
		return lifecycleOriginal + "    volumes:\n      - " + name + ":/data\nvolumes:\n  " + name + ": {}\n"
	}
	require.NoError(t, os.WriteFile(file, []byte(with("before")), 0o600))
	f.establishBaseline()
	require.NoError(t, os.WriteFile(file, []byte(with("after")), 0o600))
	f.normalDeploy = true
	out := runDeployPoint(t, f, activity.RuntimeDeployProject)
	require.Equal(t, activityDTO.StatusSuccess, out.Status)
	point := out.ImageLifecycle.RestorePointID
	require.NotEmpty(t, point)
	f.normalDeploy = false
	_, current, err := f.service.lifecycleCurrent(t.Context(), f.project.ID, f.registration)
	require.NoError(t, err)
	intent, err := f.service.PrepareImageLifecycle(t.Context(), f.project.ID, f.registration, dto.LifecycleRequest{PointID: point, ExpectedRevision: current.SavedRevision, ReplaceConfiguration: true})
	require.NoError(t, err)
	keys, err := f.service.RuntimeVolumeKeys(t.Context(), f.project.ID, point)
	require.NoError(t, err)
	var started []string
	f.up = func(_ context.Context, model *compose.Project) error {
		for _, v := range model.Volumes {
			started = append(started, v.Name)
		}
		return nil
	}
	restored := f.wait(f.admit(intent))
	require.Equal(t, activityDTO.StatusSuccess, restored.Status)
	require.Equal(t, []string{"example-stack_before"}, started)
	require.Subset(t, keys, started)
}
