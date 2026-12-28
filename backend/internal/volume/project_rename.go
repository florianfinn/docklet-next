// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original volume ownership and backup metadata for a stack rename.

package volume

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"

	dto "github.com/florianfinn/docklet-next/types/backup"
)

// LockForRename owns every volume name of a rename until release. A running backup, restore, file
// change, container run or unconfirmed engine container refuses it, and it refuses new container runs.
func (s *VolumeService) LockForRename(names []string) (release func(), err error) {
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	var releases []func()
	release = func() {
		for _, unlock := range slices.Backward(releases) {
			unlock()
		}
	}
	for _, name := range names {
		unlock, acquired := s.workspaceLocks.TryLock(name)
		if acquired {
			releases = append(releases, unlock)
		}
		unclaim, claimErr := s.backup.ClaimForRename(name)
		if claimErr == nil {
			releases = append(releases, unclaim)
		}
		if !acquired || claimErr != nil || s.backup.WriterFenced(name) {
			release()
			return nil, dto.NewProblem(409, "volume.workspace-busy", &volumeWorkspaceBusyError{name: name})
		}
	}
	return release, nil
}

// HoldForRun registers a run that can start containers with these volumes. ok is false while a
// restore or a backup with stopped containers owns one of them.
func (s *VolumeService) HoldForRun(keys []string) (release func(), ok bool) {
	return s.backup.HoldForRun(keys)
}

// StoppedByBackup reports a container that an unfinished backup or restore stopped and starts again.
func (s *VolumeService) StoppedByBackup(ctx context.Context, id string) (bool, error) {
	return s.backup.StoppedByBackup(ctx, id)
}

// PrepareRenameTargets clears schedules that a deleted volume left at a new name and returns the IDs
// of its backup history, which a rollback must leave there. The caller owns the names.
func (s *VolumeService) PrepareRenameTargets(ctx context.Context, names []string) ([]string, error) {
	var retained []string
	for _, name := range names {
		s.backup.RemovePolicies(ctx, name)
		for table, where := range map[string]string{"volume_backups": "volume_name = @name", "volume_restore_runs": "volume_name = @name OR new_volume_name = @name"} {
			var ids []string
			if err := s.db.WithContext(ctx).Table(table).Where(where, map[string]any{"name": name}).Pluck("id", &ids).Error; err != nil {
				return nil, fmt.Errorf("read backup history of %s: %w", name, err)
			}
			retained = append(retained, ids...)
		}
	}
	return retained, nil
}

// MoveBackupsInDB moves backup history, restore history and the schedule of a volume to another name.
// Repeating it changes nothing. Rows in except stay, and a schedule never replaces an existing one.
func (s *VolumeService) MoveBackupsInDB(tx *gorm.DB, oldName, newName string, except []string) error {
	keep := func(query *gorm.DB) *gorm.DB {
		if len(except) == 0 {
			return query
		}
		return query.Where("id NOT IN ?", except)
	}
	if err := keep(tx.Model(&VolumeBackup{}).Where("volume_name = ?", oldName)).Update("volume_name", newName).Error; err != nil {
		return fmt.Errorf("rename volume backup history: %w", err)
	}
	if err := keep(tx.Table("volume_restore_runs").Where("volume_name = ?", oldName)).Update("volume_name", newName).Error; err != nil {
		return fmt.Errorf("rename volume restore history: %w", err)
	}
	if err := keep(tx.Table("volume_restore_runs").Where("new_volume_name = ?", oldName)).Update("new_volume_name", newName).Error; err != nil {
		return fmt.Errorf("rename restore destination history: %w", err)
	}
	if err := s.backup.RenamePolicies(tx, oldName, newName); err != nil {
		return fmt.Errorf("rename volume backup policies: %w", err)
	}
	return nil
}
