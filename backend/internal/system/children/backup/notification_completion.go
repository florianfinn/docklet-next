// Source: getarcaneapp/arcane/backend/internal/system/children/backup/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Replaced Rustic system recovery with coordinated SQLite archives; retained the separate volume-backup coordinator; notification and Auto Heal contracts and delivery for #296; interruption is classified before the terminal save; M16 bind mounts and backup completion. Release baseline migration source propagation.

package backup

import (
	"context"
	"errors"
	"github.com/florianfinn/docklet-next/backend/internal/notification/backupnotify"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	backuptypes "github.com/florianfinn/docklet-next/types/backup"
	"os"
	"path/filepath"
	"time"
)

func (s *Service) finishRun(workCtx context.Context, run *backuptypes.SystemBackupRun) error {
	archive, size, err := s.snapshotArchive(workCtx, run.ActivityID, run.ID)
	var migration int64
	if err == nil {
		info, validateErr := validateArchive(workCtx, filepath.Join(s.backupDir(), archive), mustNewestMigration(s.db.MigrationOptions()), s.db.MigrationOptions())
		err, migration = validateErr, info.migration
	}
	now := time.Now().UTC()
	run.CompletedAt = &now
	status := activitytypes.StatusSuccess
	code := "backup.completed"
	var detail *string
	if err != nil {
		run.Status = backuptypes.SystemBackupStatusFailed
		run.ErrorCode = backuptypes.SystemBackupErrorFailed
		status, code = activitytypes.StatusFailed, "backup.failed"
		if workCtx.Err() != nil {
			status, code = activitytypes.StatusCancelled, "backup.interrupted"
			run.ErrorCode = backuptypes.SystemBackupErrorInterrupted
		}
		detail = &code
	} else {
		run.Status = backuptypes.SystemBackupStatusRunning
		run.ArchiveName, run.Size, run.MigrationVersion, run.ArchiveVersion = archive, size, migration, archiveVersion
	}
	saveErr := s.store.SaveRun(context.WithoutCancel(workCtx), run)
	if saveErr != nil {
		if archive != "" {
			_ = os.Remove(filepath.Join(s.backupDir(), archive))
		}
		status, code = activitytypes.StatusFailed, "backup.failed"
		detail = &code
	}
	var copyErr error
	if err == nil && saveErr == nil {
		copyErr = s.copyArchive(workCtx, run)
		if copyErr != nil {
			status = activitytypes.StatusSuccess
			code = copyErr.Error()
			detail = &code
		}
	}
	// The cancelled status marks interrupted work; a determined failure notifies even when
	// shutdown arrives while it is saved.
	if saveErr == nil && status == activitytypes.StatusFailed {
		s.notifier.Terminal(context.WithoutCancel(workCtx), backupnotify.Run{ID: run.ID, Operation: "backup", Volume: "hub-database", Status: string(run.Status), Reason: code, ActivityID: run.ActivityID})
	}
	var expired []*backuptypes.SystemBackupRun
	var retentionErr error
	if err == nil && saveErr == nil && run.Trigger == backuptypes.SystemBackupTriggerScheduled {
		policy, loadErr := s.store.Policy(workCtx, run.PolicyID)
		if loadErr != nil || policy == nil {
			retentionErr = ErrSystemBackupRetention
		} else if expired, retentionErr = s.expiredRuns(workCtx, run.PolicyID, policy.RetentionCount); retentionErr != nil {
			expired = nil
		}
		if retentionErr != nil {
			code = "backup.retention_failed"
		}
	}
	if err != nil || saveErr != nil {
		_, _ = s.activityService.CompleteActivity(workCtx, run.ActivityID, status, code, detail)
		if err != nil {
			return errors.New(code)
		}
		return errors.New("backup.failed")
	}
	// Success becomes visible in the transaction that releases the run gate.
	if committed, _ := s.commitRun(workCtx, run, status, code, detail, expired); !committed {
		s.discardRun(context.WithoutCancel(workCtx), run)
		return errors.New("backup.failed")
	}
	run.Status = backuptypes.SystemBackupStatusSucceeded
	s.notifier.Terminal(context.WithoutCancel(workCtx), backupnotify.Run{ID: run.ID, Operation: "backup", Volume: "hub-database", Status: string(run.Status), Reason: code, ActivityID: run.ActivityID})
	if removeErr := s.removeExpiredArchives(context.WithoutCancel(workCtx), expired); removeErr != nil && retentionErr == nil {
		retentionErr = removeErr
	}
	if copyErr != nil {
		return copyErr
	}
	if run.CopyTargetID != "" {
		go s.replacePlainCopies(context.WithoutCancel(workCtx), run.CopyTargetID)
	}
	if retentionErr != nil {
		return ErrSystemBackupRetention
	}
	return nil
}

func (s *Service) SetNotificationDispatch(dispatch backupnotify.Dispatch) {
	s.notifier.Dispatch = dispatch
}
