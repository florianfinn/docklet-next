// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for the exclusion between container runs and exclusive volume work.

package backup

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/policies"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/restore"
	dto "github.com/florianfinn/docklet-next/types/backup"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

func TestRunAndExclusiveWorkExcludeEachOther(t *testing.T) {
	parent, child, sibling := volume.BindKey("/srv/app"), volume.BindKey("/srv/app/data"), volume.BindKey("/srv/apple")
	for _, tc := range []struct {
		name, exclusive string
		run             []string
		overlap         bool
	}{
		{"same volume", "data", []string{"other", "data"}, true},
		{"other volume", "data", []string{"data2"}, false},
		{"no volume", "data", nil, false},
		{"folder above", parent, []string{child}, true},
		{"folder below", child, []string{parent}, true},
		{"similar folder name", parent, []string{sibling}, false},
		{"volume against folder", "/srv/app", []string{parent}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{}
			release, ok := s.HoldForRun(tc.run)
			require.True(t, ok)
			end, err := s.holds.claim(exclusiveWork{name: tc.exclusive})
			require.Equal(t, !tc.overlap, err == nil, "exclusive work after the run")
			if err == nil {
				end()
			}
			release()
			end, err = s.holds.claim(exclusiveWork{name: tc.exclusive})
			require.NoError(t, err)
			release, ok = s.HoldForRun(tc.run)
			require.Equal(t, !tc.overlap, ok, "run after the exclusive work")
			if ok {
				release()
			}
			end()
			end()
			release, ok = s.HoldForRun(tc.run)
			require.True(t, ok)
			release()
			require.Empty(t, s.holds.runs)
			require.Empty(t, s.holds.exclusive)
		})
	}
}

func TestUnconfirmedWriterRefusesRunsOnItsVolumeOnly(t *testing.T) {
	s := &Service{writerFences: map[string]bool{"data": true}}
	_, ok := s.HoldForRun([]string{"data"})
	require.False(t, ok)
	require.Empty(t, s.holds.runs, "a refused run leaves nothing behind")
	release, ok := s.HoldForRun([]string{"other"})
	require.True(t, ok)
	release()
}

func TestExactlyOneSideWinsAtTheSameTime(t *testing.T) {
	for range 200 {
		s := &Service{}
		var active, both atomic.Int32
		var group sync.WaitGroup
		for _, try := range []func() (func(), bool){
			func() (func(), bool) { return s.HoldForRun([]string{"data"}) },
			func() (func(), bool) {
				release, err := s.holds.claim(exclusiveWork{name: "data"})
				return release, err == nil
			},
		} {
			group.Go(func() {
				if release, ok := try(); ok {
					if active.Add(1) > 1 {
						both.Add(1)
					}
					time.Sleep(10 * time.Microsecond)
					active.Add(-1)
					release()
				}
			})
		}
		group.Wait()
		require.Zero(t, both.Load())
	}
}

func holdFixture(t *testing.T) *runtimePlan {
	t.Helper()
	f := incompleteFixture(t)
	f.exitFor = nil
	f.service.deps.Store.Create = f.service.deps.Store.Save
	f.service.deps.StopContainer = func(context.Context, string, user.Actor) error { return nil }
	require.NoError(t, f.service.deps.DB.AutoMigrate(&policies.VolumeBackupPolicy{}, &notificationoutbox.Row{}))
	return f
}

func TestBackupThatStopsContainersMeetsARun(t *testing.T) {
	f := holdFixture(t)
	release, ok := f.service.HoldForRun([]string{"data"})
	require.True(t, ok)
	var problem *dto.Problem
	_, err := f.service.CreateBackup(t.Context(), "data", user.SystemUser, "manual", volume.CreateBackupRequest{StopContainers: true})
	require.ErrorAs(t, err, &problem)
	require.Equal(t, "volume.workspace-busy", problem.Code)
	var rows int64
	require.NoError(t, f.service.deps.DB.Table("volume_backups").Count(&rows).Error)
	require.Zero(t, rows, "a person is refused at once")
	_, err = f.service.CreateBackup(t.Context(), "data", user.SystemUser, "manual", volume.CreateBackupRequest{})
	require.NoError(t, err, "a plain backup only reads")
	release()
	_, err = f.service.CreateBackup(t.Context(), "data", user.SystemUser, "manual", volume.CreateBackupRequest{StopContainers: true})
	require.NoError(t, err, "the refused operation left no lock")
	require.Empty(t, f.service.holds.exclusive)
}

// A run cannot start the consumers between their stop and their restart.
func TestStoppedConsumersStayDownDuringTheBackup(t *testing.T) {
	f := holdFixture(t)
	held := map[string]bool{}
	check := func(step string) {
		release, ok := f.service.HoldForRun([]string{"data"})
		if ok {
			release()
		}
		held[step] = !ok
	}
	f.onEngineImage = func() { check("snapshot") }
	_, err := f.service.CreateBackup(t.Context(), "data", user.SystemUser, "scheduled", volume.CreateBackupRequest{StopContainers: true})
	require.NoError(t, err)
	check("afterwards")
	require.Equal(t, map[string]bool{"snapshot": true, "afterwards": false}, held)
}

func TestScheduledBackupWaitsWithoutHoldingAnythingAndThenFails(t *testing.T) {
	f := holdFixture(t)
	release, ok := f.service.HoldForRun([]string{"data"})
	require.True(t, ok)
	f.service.deps.AlreadyRunning = errors.New("already running")
	require.NoError(t, f.service.deps.DB.Create(&policies.VolumeBackupPolicy{BaseModel: database.BaseModel{ID: "policy"}, VolumeName: "data", Enabled: true, Schedule: "0 0 2 * * *", LocalEnabled: true, StopContainers: true}).Error)
	acquire := f.service.acquireScheduled
	_, _, err := acquire(t.Context(), "data", true, false)
	require.ErrorIs(t, err, f.service.deps.AlreadyRunning, "the run waits like behind another backup")
	unlock, free := f.service.deps.Locks.TryLock("data")
	require.True(t, free, "a waiting backup holds nothing")
	unlock()
	_, end, err := acquire(t.Context(), "data", true, true)
	require.NoError(t, err, "after the wait it goes on")
	end()
	_, err = f.service.scheduledBackupInternal(t.Context(), "data", "policy")
	require.ErrorContains(t, err, "volume.workspace-busy")
	var row volume.Backup
	require.NoError(t, f.service.deps.DB.Table("volume_backups").Take(&row).Error)
	require.Equal(t, "volume.workspace-busy", row.ErrorCode)
	var notices int64
	require.NoError(t, f.service.deps.DB.Model(&notificationoutbox.Row{}).Count(&notices).Error)
	require.EqualValues(t, 1, notices)
	release()
}

func TestRestoreClaimsTheVolumeThatItWrites(t *testing.T) {
	f := holdFixture(t)
	release, ok := f.service.HoldForRun([]string{"data"})
	require.True(t, ok)
	_, _, err := f.service.lifecycle.Effects.Admit(t.Context(), "data", "")
	var problem *dto.Problem
	require.ErrorAs(t, err, &problem)
	require.Equal(t, "volume.workspace-busy", problem.Code)
	_, end, err := f.service.lifecycle.Effects.Admit(t.Context(), "data", "copy")
	require.NoError(t, err, "a restore into a new volume does not touch the source")
	_, ok = f.service.HoldForRun([]string{"copy"})
	require.False(t, ok, "the new volume is only half written")
	end()
	release()
	_, end, err = f.service.lifecycle.Effects.Admit(t.Context(), "data", "")
	require.NoError(t, err)
	_, ok = f.service.HoldForRun([]string{"data"})
	require.False(t, ok)
	end()
	release, ok = f.service.HoldForRun([]string{"data"})
	require.True(t, ok)
	release()
}

// The first operation to end would start the shared container under the other one.
func TestExclusiveWorkOnASharedContainerWaits(t *testing.T) {
	f := holdFixture(t)
	f.service.deps.AlreadyRunning = errors.New("already running")
	f.containers = []container.Summary{
		{ID: "app", State: "running", Mounts: []container.MountPoint{{Type: "volume", Name: "data"}, {Type: "volume", Name: "data2"}}},
		{ID: "hub", State: "running", Labels: map[string]string{"io.docklet.system": "hub"}, Mounts: []container.MountPoint{{Type: "volume", Name: "data"}, {Type: "volume", Name: "data3"}}},
	}
	_, end, err := f.service.acquireScheduled(t.Context(), "data", true, false)
	require.NoError(t, err)
	for _, waited := range []bool{false, true} {
		_, _, err = f.service.acquireScheduled(t.Context(), "data2", true, waited)
		require.ErrorIs(t, err, f.service.deps.AlreadyRunning, "it waits as long as the other backup runs")
	}
	_, _, err = f.service.lifecycle.Effects.Admit(t.Context(), "data2", "")
	var problem *dto.Problem
	require.ErrorAs(t, err, &problem)
	require.Equal(t, "volume.workspace-busy", problem.Code)
	_, other, err := f.service.acquireScheduled(t.Context(), "data3", true, false)
	require.NoError(t, err, "nobody stops the hub, so it is not shared")
	other()
	_, other, err = f.service.acquireScheduled(t.Context(), "data2", false, false)
	require.NoError(t, err, "a plain backup only reads")
	other()
	end()
	_, end, err = f.service.acquireScheduled(t.Context(), "data2", true, false)
	require.NoError(t, err)
	end()
	require.Empty(t, f.service.holds.exclusive)
}

func TestPruneProtectsContainersThatABackupStartsAgain(t *testing.T) {
	f := newRuntimePlan(t)
	db := f.service.deps.DB
	stopped := func(id string) []volume.StoppedContainer { return []volume.StoppedContainer{{ID: id, Name: id}} }
	at := time.Now().UTC()
	require.NoError(t, db.Table("volume_backups").Create(&volume.Backup{ID: "running", VolumeName: "a", Status: "running", CreatedAt: at, StoppedContainers: stopped("backup-running")}).Error)
	require.NoError(t, db.Table("volume_backups").Create(&volume.Backup{ID: "done", VolumeName: "a", Status: "succeeded", CreatedAt: at, StoppedContainers: stopped("backup-done")}).Error)
	for id, status := range map[string]string{"restore-running": "running", "restore-pending": "failed", "restore-done": "succeeded"} {
		require.NoError(t, db.Create(&restore.Run{ID: id, VolumeName: "a", Kind: "full", Mode: "replace", Phase: "writing", Status: status, PendingRestart: id == "restore-pending",
			StoppedContainers: new(`[{"id":"` + id + `","name":"app"}]`), StartedAt: at}).Error)
	}
	for id, want := range map[string]bool{"backup-running": true, "backup-done": false, "restore-running": true, "restore-pending": true, "restore-done": false, "unknown": false} {
		got, err := f.service.StoppedByBackup(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, want, got, id)
	}
}

// Compose keeps a slash at the end of a bind source.
func TestRunHoldsKnowAFolderWithASlashAtTheEnd(t *testing.T) {
	for source, free := range map[string]bool{"/srv/data": false, "/srv/data/": false, "/srv/data/sub/": false, "/srv/database/": true} {
		var holds runHolds
		_, err := holds.claim(exclusiveWork{name: volume.BindKey("/srv/data")})
		require.NoError(t, err)
		_, started := holds.run([]string{volume.MountKey("bind", "", source)})
		require.Equal(t, free, started, source)
	}
}
