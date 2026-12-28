// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for protected containers, honest results and tracked prune activities.

package prune

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	networkservice "github.com/florianfinn/docklet-next/backend/internal/network"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/sqlitestore"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	"github.com/florianfinn/docklet-next/types/system"
)

type inUseFixture struct {
	svc      *Service
	db       *gorm.DB
	activity *activity.ActivityService
	removed  []string
	fail     string
	onRemove func()
}

func newInUseFixture(t *testing.T) *inUseFixture {
	t.Helper()
	f := &inUseFixture{}
	now := time.Now()
	rows := []container.Summary{}
	for id, state := range map[string]container.ContainerState{"old": "exited", "held": "exited", "new": "created", "runs": "running"} {
		created := now.Add(-48 * time.Hour)
		if id == "new" {
			created = now
		}
		rows = append(rows, container.Summary{ID: id, State: state, Created: created.Unix(), SizeRw: 100, Labels: map[string]string{"id": id},
			NetworkSettings: &container.NetworkSettingsSummary{Networks: map[string]*network.EndpointSettings{id + "_net": {NetworkID: id + "-net-id"}}}})
	}
	slices.SortFunc(rows, func(a, b container.Summary) int { return strings.Compare(a.ID, b.ID) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		name := path[strings.LastIndex(path, "/")+1:]
		if f.fail != "" && strings.HasSuffix(path, f.fail) {
			http.Error(w, `{"message":"daemon failed"}`, 500)
			return
		}
		switch {
		case strings.HasSuffix(path, "/system/df"):
			_ = json.NewEncoder(w).Encode(map[string]any{"ContainerUsage": map[string]any{"Items": rows}, "Containers": rows})
		case strings.HasSuffix(path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(rows)
		case strings.HasSuffix(path, "/networks"):
			_ = json.NewEncoder(w).Encode([]network.Network{{ID: "old-net-id", Name: "old_net", Scope: "local"}, {ID: "held-net-id", Name: "held_net", Scope: "local"}})
		case strings.Contains(path, "/networks/") && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(network.Inspect{Network: network.Network{ID: name, Name: strings.Replace(name, "-net-id", "_net", 1)}})
		case strings.Contains(path, "/containers/") && strings.HasSuffix(path, "/json"):
			id := strings.Split(path, "/")[3]
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "State": map[string]any{"Running": id == "runs"}, "Config": map[string]any{"Labels": map[string]string{"id": id}}})
		case r.Method == http.MethodDelete:
			f.removed = append(f.removed, name)
			if f.onRemove != nil {
				f.onRemove()
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected Docker request: %s %s", r.Method, path)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(server.Close)
	cli, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.52"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })
	wrapped, err := database.InitializeHub(t.Context(), sqlitestore.URL(filepath.Join(t.TempDir(), "hub.db")), database.MigrationOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, wrapped.Close()) })
	f.db = wrapped.DB
	f.activity = activity.NewActivityService(wrapped, nil)
	daemon := docker.NewDockerClientService(t.Context(), nil, nil, nil).WithClient(cli)
	f.svc = NewService(time.UTC, func(context.Context) (*client.Client, error) { return cli, nil }, f.activity, nil, nil,
		networkservice.NewNetworkService(wrapped, daemon, event.NewEventService(wrapped, nil, nil)))
	f.svc.SetContainerGuard(func(_ context.Context, id string, labels map[string]string) (bool, error) {
		require.Equal(t, id, labels["id"], "the guard sees the labels of the container")
		return id == "held", nil
	})
	return f
}

func (f *inUseFixture) prune(t *testing.T, scheduled bool, request system.PruneAllRequest) (*system.PruneAllResult, error) {
	t.Helper()
	run := f.svc.PruneAll
	if scheduled {
		run = f.svc.PruneScheduled
	}
	result, started, err := run(t.Context(), "0", request)
	require.True(t, started)
	return result, err
}

func TestPruneKeepsContainersAndNetworksInUse(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		for mode, removed := range map[system.PruneContainerMode][]string{system.PruneContainerModeStopped: {"new", "old"}, system.PruneContainerModeOlderThan: {"old"}} {
			t.Run(fmt.Sprintf("scheduled=%t/%s", scheduled, mode), func(t *testing.T) {
				f := newInUseFixture(t)
				result, err := f.prune(t, scheduled, system.PruneAllRequest{Containers: &system.PruneContainersOptions{Mode: mode, Until: "24h"}})
				require.NoError(t, err)
				require.True(t, result.Success, "%v", result.Errors)
				require.Equal(t, removed, result.ContainersPruned)
				require.Equal(t, removed, f.removed)
				require.EqualValues(t, 100*len(removed), result.ContainerSpaceReclaimed)
				require.EqualValues(t, 100*len(removed), result.SpaceReclaimed)
			})
		}
		t.Run(fmt.Sprintf("scheduled=%t/networks", scheduled), func(t *testing.T) {
			f := newInUseFixture(t)
			result, err := f.prune(t, scheduled, system.PruneAllRequest{Networks: &system.PruneNetworksOptions{Mode: system.PruneNetworkModeUnused}})
			require.NoError(t, err)
			require.True(t, result.Success, "%v", result.Errors)
			require.Equal(t, []string{"old-net-id"}, result.NetworksDeleted, "a container that starts again needs its network")
		})
	}
}

func TestPruneWithoutACutoffRemovesNothing(t *testing.T) {
	f := newInUseFixture(t)
	result, err := f.prune(t, false, system.PruneAllRequest{Containers: &system.PruneContainersOptions{Mode: system.PruneContainerModeOlderThan}})
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Empty(t, f.removed)
}

func TestAbortedScheduledPruneIsReportedAsFailed(t *testing.T) {
	f := newInUseFixture(t)
	f.fail = "/containers/old/json"
	result, err := f.prune(t, true, system.PruneAllRequest{Containers: &system.PruneContainersOptions{Mode: system.PruneContainerModeStopped}})
	require.Error(t, err)
	require.False(t, result.Success)
	require.NotEmpty(t, result.Errors)
	var row activity.Activity
	require.NoError(t, f.db.Take(&row).Error)
	require.Equal(t, activitytypes.StatusFailed, row.Status)
}

func TestLongScheduledPruneKeepsItsActivity(t *testing.T) {
	f := newInUseFixture(t)
	swept := false
	f.onRemove = func() {
		if swept {
			return
		}
		swept = true
		require.NoError(t, f.db.Model(&activity.Activity{}).Where("1 = 1").Update("started_at", time.Now().Add(-time.Hour)).Error)
		_, err := f.activity.FailAbandonedActivities(t.Context())
		require.NoError(t, err)
	}
	_, err := f.prune(t, true, system.PruneAllRequest{Containers: &system.PruneContainersOptions{Mode: system.PruneContainerModeStopped}})
	require.NoError(t, err)
	require.True(t, swept)
	var row activity.Activity
	require.NoError(t, f.db.Take(&row).Error)
	require.Equal(t, activitytypes.StatusSuccess, row.Status)
}
