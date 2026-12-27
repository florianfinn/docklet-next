// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for the start, audit and limits of the work on older Hub archive copies.

package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/backuptarget"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	dto "github.com/florianfinn/docklet-next/types/backup"
	usertypes "github.com/florianfinn/docklet-next/types/user"
)

// The work outlives the backup, whose context ends with its activity.
func TestABackupWithACopyReplacesOlderPlainCopies(t *testing.T) {
	f, dir := plainCopyFixture(t)
	db, cfg := archiveFixture(t)
	var target backuptarget.Target
	require.NoError(t, f.service.db.First(&target).Error)
	require.NoError(t, db.Create(&target).Error)
	require.NoError(t, os.WriteFile(filepath.Join(cfg.BackupDir, "earlier.tar"), []byte("archive"), 0o600))
	require.NoError(t, db.Exec("INSERT INTO system_backup_runs(id,created_at,status,trigger,size,archive_name,copy_target_id,copy_state) VALUES('earlier',?,'succeeded','scheduled',7,'earlier.tar',?,'succeeded')", time.Now().Add(-time.Hour), target.ID).Error)
	keep := func(context.Context, *dto.SystemBackupRun) error { return nil }
	s := NewService(Dependencies{DB: db, Config: cfg, Activity: activity.NewActivityService(db, nil), Docker: f.service.docker, RecoveryKeys: f.service.recoveryKeys, Store: Store{
		CreateRun: keep, SaveRun: keep,
		Policy: func(context.Context, string) (*dto.SystemBackupPolicy, error) {
			return &dto.SystemBackupPolicy{ID: "daily", TargetID: target.ID, Enabled: true, RetentionCount: 7}, nil
		},
		ExpiredRunIDs: func(context.Context, string, int) ([]string, error) { return nil, nil },
		CommitRunTx:   func(*gorm.DB, *dto.SystemBackupRun, []string) error { return nil },
		RunsByID: func(context.Context, []string) ([]*dto.SystemBackupRun, error) {
			return []*dto.SystemBackupRun{{ID: "earlier", ArchiveName: "earlier.tar", Size: 7, CopyTargetID: target.ID, CopyFormat: dto.SystemBackupCopyPlain, CopyState: dto.SystemBackupCopySucceeded}}, nil
		},
	}})
	ctx, end := context.WithCancel(t.Context())
	_, err := s.CreateBackup(ctx, usertypes.SystemUser, dto.SystemBackupTriggerScheduled, dto.CreateSystemBackupRequest{PolicyID: "daily"})
	end()
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		var format string
		return db.Table("system_backup_runs").Where("id = 'earlier'").Pluck("copy_format", &format).Error == nil && format == dto.SystemBackupCopyEncrypted
	}, 20*time.Second, 20*time.Millisecond)
	require.NoFileExists(t, filepath.Join(dir, "earlier.tar"))
	require.FileExists(t, filepath.Join(dir, "earlier.tar.age"))
	s.copies.replaceMu.Lock() // The listing after it uses the database, too.
	defer s.copies.replaceMu.Unlock()
}

func TestADatabaseErrorNeverReplacesTheCopyKey(t *testing.T) {
	f := newCopyFixture(t)
	require.NoError(t, f.service.ensureCopyKey(t.Context()))
	key, err := f.service.CopyKey(t.Context())
	require.NoError(t, err)
	broken := errors.New("synthetic read failure")
	require.NoError(t, f.service.db.Callback().Query().After("gorm:query").Register("fail", func(tx *gorm.DB) {
		if _, count := tx.Statement.Dest.(*int64); !count {
			_ = tx.AddError(broken)
		}
	}))
	require.ErrorIs(t, f.service.repairCopyKey(t.Context()), broken)
	require.NoError(t, f.service.db.Callback().Query().Remove("fail"))
	after, err := f.service.CopyKey(t.Context())
	require.NoError(t, err)
	require.Equal(t, key, after)
}

func TestDeletingAPlainArchiveIsRecorded(t *testing.T) {
	f, dir := plainCopyFixture(t)
	require.NoError(t, f.service.db.AutoMigrate(&event.Event{}))
	f.service.SetEvents(event.NewEventService(f.service.db, nil, nil))
	f.service.store.Policies = func(context.Context) ([]dto.SystemBackupPolicy, error) { return nil, nil }
	require.NoError(t, f.service.notePlainCopies(t.Context(), f.run.CopyTargetID))
	ctx := context.WithValue(t.Context(), usertypes.CurrentUserContextKey{}, &user.User{BaseModel: database.BaseModel{ID: "admin-id"}, Username: "admin"})
	_, err := (&Handler{service: f.service}).DeletePlainCopy(ctx, &PlainCopyInput{TargetID: f.run.CopyTargetID, ID: "orphan"})
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(dir, "orphan.tar"))
	var recorded []event.Event
	require.NoError(t, f.service.db.Find(&recorded).Error)
	require.Len(t, recorded, 1)
	require.Equal(t, event.EventTypeVolumeBackupDelete, recorded[0].Type)
	require.Equal(t, "admin", *recorded[0].Username)
	require.Equal(t, "orphan", recorded[0].Metadata["backupId"])
	require.Equal(t, f.run.CopyTargetID, recorded[0].Metadata["targetId"])
}

func TestUploadsDeriveOneKeyAtATime(t *testing.T) {
	f := newCopyFixture(t)
	recipient, err := age.NewScryptRecipient("SYNTHETIC")
	require.NoError(t, err)
	recipient.SetWorkFactor(copyWorkFactor)
	var body bytes.Buffer
	w, err := age.Encrypt(&body, recipient)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	f.service.copies.deriveMu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := f.service.openUpload(t.Context(), &body, "SYNTHETIC")
		done <- err
	}()
	select {
	case <-done:
		f.service.copies.deriveMu.Unlock()
		t.Fatal("the second derivation did not wait")
	case <-time.After(200 * time.Millisecond):
	}
	f.service.copies.deriveMu.Unlock()
	require.NoError(t, <-done)
}
