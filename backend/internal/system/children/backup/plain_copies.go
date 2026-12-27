// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original replacement and listing of unencrypted Hub archives that earlier versions copied.

package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/backuptarget"
	"github.com/florianfinn/docklet-next/backend/internal/kv"
	backuptypes "github.com/florianfinn/docklet-next/types/backup"
)

const (
	plainCopiesKey   = "hub_backup_plain_copies:"
	plainCopiesLimit = 500
	// A few archives of at most 2 GiB on a slow share.
	plainReplaceLimit = 6 * time.Hour
)

// replacePlainCopies runs after a committed backup with a successful copy, when the target is known to
// answer. The backup is over, so neither its admission nor its cancellation is involved; the
// maintenance drain cancels it. It replaces the recorded plain copies whose archive still exists here,
// then notes the plain archives without a record, which stay until a person deletes them. A failure
// is retried after the next copy.
func (s *Service) replacePlainCopies(ctx context.Context, targetID string) {
	if !s.copies.replaceMu.TryLock() {
		return
	}
	defer s.copies.replaceMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, plainReplaceLimit)
	defer cancel()
	release, err := s.maintenance.AdmitCancel(cancel)
	if err != nil {
		return
	}
	defer release()
	if err := s.replaceRecordedCopies(ctx, targetID); err != nil {
		slog.WarnContext(ctx, "Unencrypted Hub archives on a backup target were not replaced", "targetId", targetID, "error", err)
	}
	if err := s.notePlainCopies(ctx, targetID); err != nil {
		slog.WarnContext(ctx, "Unencrypted Hub archives on a backup target could not be listed", "targetId", targetID, "error", err)
	}
}

func (s *Service) plainCopyRuns(ctx context.Context, targetID string) ([]*backuptypes.SystemBackupRun, error) {
	var ids []string
	if err := s.db.WithContext(ctx).Table("system_backup_runs").
		Where("copy_target_id = ? AND copy_state = ? AND copy_format = ? AND archive_name IS NOT NULL", targetID, backuptypes.SystemBackupCopySucceeded, backuptypes.SystemBackupCopyPlain).
		Order("created_at").Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return nil, err
	}
	return s.store.RunsByID(ctx, ids)
}

func (s *Service) replaceRecordedCopies(ctx context.Context, targetID string) error {
	rows, err := s.plainCopyRuns(ctx, targetID)
	if err != nil {
		return err
	}
	var failures []error
	for _, run := range rows {
		if ctx.Err() != nil {
			break
		}
		if _, err := os.Stat(filepath.Join(s.backupDir(), run.ArchiveName)); err != nil {
			continue
		}
		if err := s.replaceCopy(ctx, run); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", run.ID, err))
		}
	}
	return errors.Join(append(failures, ctx.Err())...)
}

// replaceCopy changes the record last, so an interruption repeats the other steps.
func (s *Service) replaceCopy(ctx context.Context, run *backuptypes.SystemBackupRun) error {
	if err := s.writeArchiveCopy(ctx, run); err != nil {
		return err
	}
	if err := s.removeCopyFiles(ctx, run, ""); err != nil {
		return err
	}
	changed := s.db.WithContext(ctx).Table("system_backup_runs").Where("id = ?", run.ID).Update("copy_format", backuptypes.SystemBackupCopyEncrypted)
	if changed.Error == nil && changed.RowsAffected == 0 {
		// Retention or a person removed the backup meanwhile; its copy must not outlive it.
		return s.removeCopyFiles(ctx, run, encryptedSuffix)
	}
	return changed.Error
}

func (s *Service) notePlainCopies(ctx context.Context, targetID string) error {
	found := []backuptypes.SystemBackupPlainCopy{}
	err := s.withCopyDir(ctx, targetID, func(run func(args ...string) (string, error), dir string) error {
		out, err := run("sh", "-c", `for f in "$1"/*.tar "$1"/*.tar.partial; do test -f "$f" && stat -c '%s %Y %n' "$f"; done; true`, "sh", dir)
		if err != nil {
			return err
		}
		recorded, err := s.plainCopyRuns(ctx, targetID)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, row := range recorded {
			known[row.ID] = true
		}
		for line := range strings.SplitSeq(out, "\n") {
			fields := strings.SplitN(line, " ", 3)
			if len(fields) != 3 || len(found) == plainCopiesLimit {
				continue
			}
			// An interrupted copy of an earlier version left its plain partial file.
			id := strings.TrimSuffix(strings.TrimSuffix(path.Base(fields[2]), ".partial"), ".tar")
			size, sizeErr := strconv.ParseInt(fields[0], 10, 64)
			modified, timeErr := strconv.ParseInt(fields[1], 10, 64)
			if name, err := backuptypes.ArchiveNameForID(id); err != nil || name != id+".tar" || sizeErr != nil || timeErr != nil || known[id] {
				continue
			}
			known[id] = true
			found = append(found, backuptypes.SystemBackupPlainCopy{TargetID: targetID, BackupID: id, Size: size, ModifiedAt: time.Unix(modified, 0).UTC()})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.savePlainCopies(ctx, targetID, found)
}

func (s *Service) savePlainCopies(ctx context.Context, targetID string, copies []backuptypes.SystemBackupPlainCopy) error {
	store := kv.NewKVService(s.db)
	if len(copies) == 0 {
		return store.Delete(ctx, plainCopiesKey+targetID)
	}
	body, err := json.Marshal(copies)
	if err != nil {
		return err
	}
	return store.Set(ctx, plainCopiesKey+targetID, string(body))
}

// PlainCopies returns what the last copy to each target found.
func (s *Service) PlainCopies(ctx context.Context) ([]backuptypes.SystemBackupPlainCopy, error) {
	all := []backuptypes.SystemBackupPlainCopy{}
	if s.db == nil {
		return all, nil
	}
	entries, err := kv.NewKVService(s.db).ListByPrefix(ctx, plainCopiesKey)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		var copies []backuptypes.SystemBackupPlainCopy
		if err := json.Unmarshal([]byte(entry.Value), &copies); err != nil {
			return nil, err
		}
		all = append(all, copies...)
	}
	return all, nil
}

// DeletePlainCopy removes one listed unencrypted archive from its target.
func (s *Service) DeletePlainCopy(ctx context.Context, targetID, backupID string) error {
	copies, err := s.PlainCopies(ctx)
	if err != nil {
		return err
	}
	var rest []backuptypes.SystemBackupPlainCopy
	listed := false
	for _, one := range copies {
		switch {
		case one.TargetID == targetID && one.BackupID == backupID:
			listed = true
		case one.TargetID == targetID:
			rest = append(rest, one)
		}
	}
	name, err := backuptypes.ArchiveNameForID(backupID)
	if err != nil || !listed {
		return ErrSystemBackupNotFound
	}
	if err := s.withCopyDir(ctx, targetID, func(run func(args ...string) (string, error), dir string) error {
		_, err := run(removeFiles(dir, name, "", ".partial")...)
		return err
	}); err != nil {
		return errors.New(copyCode(ctx, err, "write"))
	}
	return s.savePlainCopies(ctx, targetID, rest)
}

// withCopyDir runs commands in a session on the archive folder of a target.
func (s *Service) withCopyDir(ctx context.Context, targetID string, work func(run func(args ...string) (string, error), dir string) error) error {
	session, err := s.copySession(ctx, targetID)
	if err != nil {
		return err
	}
	defer session.Close(ctx)
	cli, err := s.docker.GetClient(ctx)
	if err != nil {
		return err
	}
	exec := copyExec(cli)
	return work(func(args ...string) (string, error) {
		out, _, err := exec(ctx, session.ID, "", args)
		return out, err
	}, copyDir(session))
}

func copyDir(session *backuptarget.Session) string {
	return path.Join(session.Root, "docklet-backups", "hub")
}
