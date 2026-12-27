// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original proofs for snapshots without unreadable files, consumer states and password files.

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
	"github.com/moby/moby/api/types/mount"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/policies"
	dto "github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

func snapshotOutput(id string) string {
	return `{"id":"` + strings.Repeat(id, 64) + `","summary":{"total_bytes_processed":6}}`
}

func incompleteFixture(t *testing.T) *runtimePlan {
	t.Helper()
	f := newRuntimePlan(t)
	f.stdout, f.stderr = snapshotOutput("b"), "[WARN] error: archival /volume/private: Error: Failed to open ReadSourceOpen"
	f.exitFor = map[string]int64{"backup": 3}
	f.service.deps.EncryptionKey = "synthetic-encryption-key-at-least-32-bytes"
	f.service.deps.ResolveBackupVolume = func(context.Context) (string, error) { return "arcane-backups", nil }
	f.volumeState = map[string]map[string]string{"arcane-backups": {}, "data": {}}
	require.NoError(t, f.service.deps.DB.AutoMigrate(&event.Event{}))
	f.service.deps.Events = event.NewEventService(f.service.deps.DB, nil, nil)
	return f
}

func incompleteRun(t *testing.T, f *runtimePlan, trigger string, retention int) (*volume.Backup, error) {
	t.Helper()
	entry := &volume.Backup{ID: "run-" + trigger, VolumeName: "data", CreatedAt: time.Now().UTC(), Status: "running", Trigger: trigger, Destination: "local", Format: volume.BackupFormatRustic}
	require.NoError(t, f.service.deps.Store.Save(t.Context(), entry))
	plan := backupPlanInternal{localEnabled: true, destination: "local", policy: &policies.VolumeBackupPolicy{RetentionCount: retention}}
	err := f.service.completeBackupInternal(t.Context(), entry, f.service.executeBackupInternal(t.Context(), entry, user.SystemUser, plan))
	var stored volume.Backup
	require.NoError(t, f.service.deps.DB.Table("volume_backups").First(&stored, "id = ?", entry.ID).Error)
	return &stored, err
}

func TestIncompleteSnapshotIsStoredAsPartialAndDisplacesNothing(t *testing.T) {
	f := incompleteFixture(t)
	old := volume.Backup{ID: "complete", VolumeName: "data", CreatedAt: time.Now().UTC().Add(-time.Hour), Status: "succeeded", Trigger: "scheduled", LocalSnapshotID: strings.Repeat("a", 64)}
	require.NoError(t, f.service.deps.DB.Table("volume_backups").Create(&old).Error)
	stored, err := incompleteRun(t, f, "scheduled", 1)
	require.NotContains(t, err.Error(), "panicked")
	require.Equal(t, "partial", stored.Status)
	require.Equal(t, codeSourceUnreadable, stored.ErrorCode)
	require.Equal(t, strings.Repeat("b", 64), stored.LocalSnapshotID)
	require.True(t, stored.Incomplete)
	for _, created := range f.creates {
		require.NotEqual(t, "forget", created.Cmd[0], "the complete snapshot must stay")
	}
}

func TestExitThreeWithoutASnapshotIsAFailure(t *testing.T) {
	f := incompleteFixture(t)
	f.stdout = ""
	stored, err := incompleteRun(t, f, "scheduled", 1)
	require.Error(t, err)
	require.Equal(t, "failed", stored.Status)
	require.Empty(t, stored.LocalSnapshotID)
	require.False(t, stored.Incomplete)
}

func TestIncompleteSafetySnapshotReportsItsCause(t *testing.T) {
	f := incompleteFixture(t)
	f.service.deps.Store.Create = f.service.deps.Store.Save
	_, err := f.service.safetyBackupInternal(t.Context(), "data", user.SystemUser)
	var problem *dto.Problem
	require.True(t, errors.As(err, &problem), "%v", err)
	require.Equal(t, codeSourceUnreadable, problem.Code)
}

func TestRetentionLimitsIncompleteSnapshotsSeparately(t *testing.T) {
	f := newRuntimePlan(t)
	at := time.Now().UTC()
	add := func(rows ...string) {
		require.NoError(t, f.service.deps.DB.Exec("DELETE FROM volume_backups").Error)
		for i, id := range rows {
			row := volume.Backup{ID: id, VolumeName: "data", Trigger: "scheduled", Status: "succeeded", LocalSnapshotID: id, CreatedAt: at.Add(-time.Duration(i) * time.Hour), Incomplete: strings.HasPrefix(id, "i")}
			require.NoError(t, f.service.deps.DB.Table("volume_backups").Create(&row).Error)
		}
	}
	expired := func(keep int) []string {
		rows, err := f.service.retentionCandidates(t.Context(), "data", "", "scheduled", keep)
		require.NoError(t, err)
		ids := []string{}
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		return ids
	}
	add("i1", "i2", "i3", "i4", "c1", "c2")
	require.Equal(t, []string{"i3", "i4"}, expired(2), "four incomplete runs keep both complete snapshots")
	add("c1", "i1", "c2", "i2", "c3")
	require.Equal(t, []string{"i2", "c3"}, expired(2), "incomplete ones leave once they are older than the kept set")
	add("i1", "i2")
	require.Empty(t, expired(2))
}

func TestConsumersIncludeRestartLoopsAndPausedContainers(t *testing.T) {
	rows := []container.Summary{}
	for _, state := range []container.ContainerState{container.StateRunning, container.StateRestarting, container.StatePaused, container.StateExited, container.StateCreated, container.StateDead} {
		rows = append(rows, container.Summary{ID: string(state), Names: []string{"/" + string(state)}, State: state, Mounts: []container.MountPoint{{Type: mount.TypeVolume, Name: "data"}, {Type: mount.TypeBind, Source: "/srv/app"}}})
	}
	started := []string{}
	svc := startupService(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(rows))
	}), &started)
	for _, name := range []string{"data", volume.BindKey("/srv/app")} {
		consumers, err := svc.listConsumers(t.Context(), name, true)
		require.NoError(t, err)
		ids := []string{}
		for _, consumer := range consumers {
			ids = append(ids, consumer.ID)
		}
		require.Equal(t, []string{"running", "restarting", "paused"}, ids, name)
	}
}

func TestRestartFailureKeepsTheIncompleteMarker(t *testing.T) {
	f := incompleteFixture(t)
	f.service.deps.StartContainer = nil
	f.service.deps.StopContainer = func(context.Context, string, user.Actor) error { return nil }
	entry := &volume.Backup{ID: "both", VolumeName: "data", CreatedAt: time.Now().UTC(), Status: "running", Trigger: "manual", Destination: "local", Format: volume.BackupFormatRustic, ErrorCode: "volume.backup.restart-failed"}
	require.Error(t, f.service.completeBackupInternal(t.Context(), entry, f.service.executeBackupInternal(t.Context(), entry, user.SystemUser, backupPlanInternal{localEnabled: true})))
	require.Equal(t, "volume.backup.restart-failed", entry.ErrorCode)
	require.True(t, entry.Incomplete)
}

func TestOverviewDoesNotCountAnIncompleteSnapshotAsSuccess(t *testing.T) {
	record := overviewRecord{Status: "partial", LocalSnapshotID: "snapshot"}
	require.True(t, record.successful())
	record.Incomplete = true
	require.False(t, record.successful())
}
