// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for backups of missing volumes and consumers that stay down after a restart.

package backup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/restore"
	dto "github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

// Docker would create a missing volume on mount: an empty snapshot then displaces the good ones.
func TestBackupOfAMissingVolumeStoresNothingAndKeepsTheOldSnapshots(t *testing.T) {
	for _, trigger := range []string{"scheduled", "manual"} {
		t.Run(trigger, func(t *testing.T) {
			f := incompleteFixture(t)
			f.exitFor = nil
			delete(f.volumeState, "data")
			require.NoError(t, f.service.deps.DB.AutoMigrate(&notificationoutbox.Row{}))
			for _, id := range []string{"a", "c"} {
				old := volume.Backup{ID: id, VolumeName: "data", CreatedAt: time.Now().UTC().Add(-time.Hour), Status: "succeeded", Trigger: "scheduled", LocalSnapshotID: strings.Repeat(id, 64)}
				require.NoError(t, f.service.deps.DB.Table("volume_backups").Create(&old).Error)
			}
			stored, err := incompleteRun(t, f, trigger, 1)
			var problem *dto.Problem
			require.ErrorAs(t, err, &problem)
			require.Equal(t, 404, problem.Status)
			require.Equal(t, "volume.not-found", problem.Code)
			require.Equal(t, "failed", stored.Status)
			require.Equal(t, "volume.not-found", stored.ErrorCode)
			require.Empty(t, stored.LocalSnapshotID)
			for _, created := range f.creates {
				require.NotContains(t, []string{"backup", "forget"}, created.Cmd[0])
			}
			require.NotContains(t, f.volumeState, "data")
			var notices []notificationoutbox.Row
			require.NoError(t, f.service.deps.DB.Find(&notices).Error)
			require.Len(t, notices, 1)
			require.Equal(t, "volume.not-found", notices[0].Payload["reason"])
		})
	}
}

func brokenConsumerService(t *testing.T, daemonDown *bool, started *[]string) *Service {
	t.Helper()
	s := startupService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/containers/json"):
			require.NoError(t, json.NewEncoder(w).Encode([]container.Summary{}))
		case strings.HasSuffix(path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[]}`))
		case strings.HasSuffix(path, "/_ping"):
			if *daemonDown {
				w.WriteHeader(503)
				return
			}
			_, _ = w.Write([]byte("OK"))
		case strings.HasSuffix(path, "/json"):
			_, _ = w.Write([]byte(`{"Id":"consumer","State":{"Running":false}}`))
		default:
			t.Errorf("unexpected Docker request %s", path)
			http.NotFound(w, r)
		}
	}), started)
	s.deps.StartContainer = func(_ context.Context, id string, _ user.Actor) error {
		if id == "broken" {
			return errors.New("port is already allocated")
		}
		*started = append(*started, id)
		return nil
	}
	require.NoError(t, s.deps.DB.AutoMigrate(&notificationoutbox.Row{}))
	at := time.Now().UTC()
	for i, id := range []string{"broken", "healthy"} {
		stopped := []volume.StoppedContainer{{ID: id, Name: id}}
		require.NoError(t, s.deps.DB.Table("volume_backups").Create(&volume.Backup{ID: "backup-" + id, VolumeName: "backup-" + id, Status: "running", CreatedAt: at.Add(time.Duration(i) * time.Second), StoppedContainers: stopped}).Error)
		payload, err := json.Marshal(stopped)
		require.NoError(t, err)
		require.NoError(t, s.deps.DB.Create(&restore.Run{ID: "restore-" + id, VolumeName: "restore-" + id, Kind: "full", Mode: "replace", Phase: "preparing", Status: "running", StoppedContainers: new(string(payload)), StartedAt: at.Add(time.Duration(i) * time.Second)}).Error)
	}
	return s
}

func settledCodes(t *testing.T, s *Service) map[string]string {
	t.Helper()
	codes := map[string]string{}
	for _, table := range []string{"volume_backups", "volume_restore_runs"} {
		var rows []struct{ ID, Status, ErrorCode string }
		require.NoError(t, s.deps.DB.Table(table).Select("id, status, error_code").Find(&rows).Error)
		for _, row := range rows {
			codes[row.ID] = strings.TrimSpace(row.Status + " " + row.ErrorCode)
		}
	}
	return codes
}

func TestStartupSettlesAConsumerThatCannotStartAndContinues(t *testing.T) {
	down, started := false, []string{}
	s := brokenConsumerService(t, &down, &started)
	require.NoError(t, s.ReconcileStartup(t.Context(), false))
	require.Equal(t, []string{"healthy", "healthy"}, started)
	require.Equal(t, map[string]string{
		"backup-broken":   "failed volume.backup.restart-failed",
		"backup-healthy":  "failed volume.backup.interrupted",
		"restore-broken":  "failed volume.backup.restart-failed",
		"restore-healthy": "failed volume.restore.interrupted-before-write",
	}, settledCodes(t, s))
	require.False(t, s.WriterFenced("other"), "the start is settled, so new backups run")
	var notices []notificationoutbox.Row
	require.NoError(t, s.deps.DB.Order("dedup_key").Find(&notices).Error)
	require.Len(t, notices, 2, "only the applications that stay down are reported")
	require.Equal(t, "backup-broken", notices[0].Payload["volume"])
	require.Equal(t, "restore-broken", notices[1].Payload["volume"])
	require.Equal(t, "volume.backup.restart-failed", notices[1].Payload["reason"])
}

func TestStartupRetriesWhileTheDaemonDoesNotAnswer(t *testing.T) {
	down, started := true, []string{}
	s := brokenConsumerService(t, &down, &started)
	require.ErrorIs(t, s.ReconcileStartup(t.Context(), false), restore.ErrDockerUnavailable)
	require.Equal(t, "running", settledCodes(t, s)["backup-broken"])
	require.True(t, s.WriterFenced("other"))
	down = false
	require.NoError(t, s.ReconcileStartup(t.Context(), false))
	require.Equal(t, "failed volume.backup.restart-failed", settledCodes(t, s)["backup-broken"])
}

// All volumes share the local repository, so a run can wait long after its admission.
func TestVolumeRemovedWhileTheBackupWaitsForTheRepository(t *testing.T) {
	f := incompleteFixture(t)
	f.exitFor = nil
	// The engine image is resolved after the wait and before the container is created.
	f.onEngineImage = func() { delete(f.volumeState, "data") }
	stored, err := incompleteRun(t, f, "scheduled", 1)
	require.Error(t, err)
	require.Equal(t, "volume.not-found", stored.ErrorCode)
	require.Empty(t, stored.LocalSnapshotID)
}

func TestOneSlowConsumerDoesNotKeepTheOthersDown(t *testing.T) {
	previous := consumerStartLimit
	consumerStartLimit = 50 * time.Millisecond
	t.Cleanup(func() { consumerStartLimit = previous })
	down, started := false, []string{}
	s := brokenConsumerService(t, &down, &started)
	start := s.deps.StartContainer
	s.deps.StartContainer = func(ctx context.Context, id string, actor user.Actor) error {
		if id == "broken" {
			<-ctx.Done()
			return ctx.Err()
		}
		return start(ctx, id, actor)
	}
	err := s.restartConsumers(t.Context(), []volume.StoppedContainer{{ID: "broken"}, {ID: "healthy"}}, user.SystemUser)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, restore.ErrDockerUnavailable)
	require.Equal(t, []string{"healthy"}, started)
}
