// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original test that the real application connects runs, containers and prune to the volume owner.

package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mobycontainer "github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"uuid"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/di"
	"github.com/florianfinn/docklet-next/backend/internal/system"
	"github.com/florianfinn/docklet-next/backend/internal/volume"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	"github.com/florianfinn/docklet-next/types/backup"
	systemtypes "github.com/florianfinn/docklet-next/types/system"
	"github.com/florianfinn/docklet-next/types/user"
)

// The volume "data" has a backup writer whose removal Docker does not confirm, and the backup stopped
// the container of the application.
func TestApplicationConnectsRunsAndPruneToTheVolumeOwner(t *testing.T) {
	app, plain := strings.Repeat("a", 64), strings.Repeat("b", 64)
	rows := []mobycontainer.Summary{
		{ID: "writer", State: "running", Labels: map[string]string{"docklet.backup-volume": "data"}},
		{ID: app, Names: []string{"/app"}, State: "exited", Mounts: []mobycontainer.MountPoint{{Type: "volume", Name: "data"}}},
		{ID: plain, Names: []string{"/plain"}, State: "exited"},
	}
	var mu sync.Mutex
	var effects []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		i := slices.IndexFunc(rows, func(c mobycontainer.Summary) bool { return strings.Contains(path, "/containers/"+c.ID) })
		switch {
		case strings.HasSuffix(path, "/_ping"):
			w.Header().Set("Api-Version", "1.52")
		case strings.HasSuffix(path, "/version"):
			_, _ = w.Write([]byte(`{"Version":"29.0.0","ApiVersion":"1.52","MinAPIVersion":"1.44"}`))
		case strings.HasSuffix(path, "/events"):
			mu.Unlock()
			<-r.Context().Done()
			mu.Lock()
		case strings.HasSuffix(path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(rows)
		case strings.HasSuffix(path, "/containers/writer/json"):
			http.Error(w, `{"message":"unconfirmed"}`, http.StatusServiceUnavailable)
		case i > 0 && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": rows[i].ID, "Name": rows[i].Names[0], "Config": map[string]any{}, "State": map[string]any{}, "Mounts": rows[i].Mounts})
		case i > 0 || strings.HasSuffix(path, "/containers/create"):
			effects = append(effects, r.Method+" "+path[strings.Index(path, "/containers/"):])
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(daemon.Close)
	taken := func() []string {
		mu.Lock()
		defer mu.Unlock()
		defer func() { effects = nil }()
		return effects
	}

	cfg := &config.Config{DatabaseURL: sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), Environment: config.AppEnvironmentTest, AppUrl: "http://127.0.0.1", Listen: "127.0.0.1", Port: "0",
		DockerHost: "tcp://" + daemon.Listener.Addr().String(), ProjectsDirectory: t.TempDir(), EncryptionKey: "test-only-encryption-key-32-chars"}
	db, err := initializeDBAndMigrateInternal(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Exec("INSERT INTO volume_backups(id, created_at, volume_name, size, status, stopped_containers) VALUES('interrupted', ?, 'data', 0, 'running', ?)",
		time.Now().UTC(), `[{"id":"`+app+`","name":"app"}]`).Error)
	appCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var runtime *activity.RuntimeService
	var containers *container.ContainerService
	var systems *system.SystemService
	var volumes *volume.VolumeService
	application := fx.New(applicationOptions(appCtx, cfg, db, cancel, di.AppFailure(func(error) { cancel() })), fx.Populate(&runtime, &containers, &systems, &volumes))
	require.NoError(t, application.Err())
	startCtx, stopStart := context.WithTimeout(t.Context(), 30*time.Second)
	defer stopStart()
	require.NoError(t, application.Start(startCtx))
	t.Cleanup(func() {
		ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		require.NoError(t, application.Stop(ctx))
	})
	require.True(t, volumes.BackupWriterFenced("data"))
	taken()

	admitted, err := runtime.Admit(t.Context(), activity.RuntimeCommand{Store: runtime.LocalStore(), Key: uuid.NewV4().String(), Actor: user.Actor{ID: "operator", Username: "Operator"},
		Operation: activity.RuntimeStartContainer, Target: activity.RuntimeTarget{Kind: "container", ID: app, Name: new("app")}})
	require.NoError(t, err)
	run, err := runtime.WaitLocal(t.Context(), activity.RuntimeRunReference{Store: runtime.LocalStore(), RunID: admitted.ActivityID})
	require.NoError(t, err)
	require.NotNil(t, run.ImageLifecycle)
	require.Equal(t, "runtime.volume-busy", run.ImageLifecycle.Code)

	var problem *backup.Problem
	_, err = containers.CreateContainer(t.Context(), &mobycontainer.Config{Image: "app"}, &mobycontainer.HostConfig{Binds: []string{"data:/data"}}, nil, "new", user.SystemUser, nil)
	require.ErrorAs(t, err, &problem)
	require.Empty(t, taken(), "nothing started")

	result, _, err := systems.PruneScheduled(t.Context(), "0", systemtypes.PruneAllRequest{Containers: &systemtypes.PruneContainersOptions{Mode: systemtypes.PruneContainerModeStopped}})
	require.NoError(t, err)
	require.Equal(t, []string{plain}, result.ContainersPruned)
	require.Equal(t, []string{"DELETE /containers/" + plain}, taken())
}
