// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test for bulk starts and new containers during a restore, with real services and a fake daemon.

package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	mobycontainer "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

func TestBulkStartAndCreateRespectARestore(t *testing.T) {
	var mu sync.Mutex
	started, created := []string{}, 0
	rows := []mobycontainer.Summary{
		{ID: "free", Names: []string{"/free"}, State: "exited", Mounts: []mobycontainer.MountPoint{{Type: "volume", Name: "other"}}},
		{ID: "restoring", Names: []string{"/restoring"}, State: "exited", Mounts: []mobycontainer.MountPoint{{Type: "volume", Name: "data"}}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(rows)
		case strings.HasSuffix(path, "/start"):
			started = append(started, strings.Split(path, "/")[3])
			w.WriteHeader(204)
		case strings.HasSuffix(path, "/containers/create"):
			created++
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"message":"stop here"}`))
		case strings.Contains(path, "/containers/"):
			id := strings.Split(path, "/")[3]
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "/" + id, "Config": map[string]any{}, "State": map[string]any{}})
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(server.Close)
	cli, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.52"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	db, err := database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	daemon := docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(cli)
	events := event.NewEventService(db, nil, nil)
	containers := container.NewContainerService(events, daemon, nil, nil, nil)
	var asked [][]string
	containers.SetRunVolumes(func(keys []string) (func(), bool) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, keys)
		return func() {}, !slices.Contains(keys, "data")
	})
	s := &SystemService{dockerService: daemon, containerService: containers, activityService: activity.NewActivityService(db, nil)}
	result, err := s.StartAllStoppedContainers(t.Context(), "0")
	require.NoError(t, err)
	require.Equal(t, []string{"free"}, started)
	require.Equal(t, []string{"free"}, result.Started)
	require.Equal(t, []string{"restoring"}, result.Failed)
	require.Contains(t, strings.Join(result.Errors, ""), "volume.workspace-busy")

	for name, host := range map[string]*mobycontainer.HostConfig{
		"bind string":   {Binds: []string{"/srv/app:/app:ro", "data:/data"}},
		"mount":         {Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: "data", Target: "/data"}}},
		"other volumes": {Binds: []string{"other:/data"}, Mounts: []mount.Mount{{Type: mount.TypeTmpfs, Target: "/tmp"}, {Type: mount.TypeBind, Source: "/srv/x", Target: "/x"}}},
	} {
		asked, created = nil, 0
		_, err = containers.CreateContainer(t.Context(), &mobycontainer.Config{Image: "app"}, host, nil, "app", user.Actor{}, nil)
		var problem *backup.Problem
		if name == "other volumes" {
			require.NotErrorAs(t, err, &problem)
			require.Equal(t, 1, created)
			require.Equal(t, [][]string{{"other", volume.BindKey("/srv/x")}}, asked)
			continue
		}
		require.ErrorAs(t, err, &problem, name)
		require.Equal(t, "volume.workspace-busy", problem.Code)
		require.Zero(t, created)
	}
}
