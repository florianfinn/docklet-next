// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original volume ownership and backup metadata for a stack rename.

package project

import (
	"context"

	"gorm.io/gorm"

	projecttypes "github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/volume"
)

// RenameVolumes is what a stack rename needs from the volume service: exclusive names, and backup
// schedules and history that follow the volumes in the transaction of the project row.
type RenameVolumes interface {
	LockForRename(names []string) (release func(), err error)
	PrepareRenameTargets(ctx context.Context, names []string) (retained []string, err error)
	MoveBackupsInDB(tx *gorm.DB, oldName, newName string, except []string) error
}

// SetRenameVolumes connects the volume service, which is built after this one.
func (s *ProjectService) SetRenameVolumes(volumes RenameVolumes) { s.renameVolumes = volumes }

// lockRenamedVolumes owns the old and new names of a planned migration.
func (s *ProjectService) lockRenamedVolumes(migration volume.Migration) (func(), error) {
	source, ok := migration.(volume.JournalSource)
	if !ok || s.renameVolumes == nil {
		return func() {}, nil
	}
	var names []string
	for _, entry := range source.JournalVolumes() {
		names = append(names, entry.OldName, entry.NewName)
	}
	return s.renameVolumes.LockForRename(names)
}

// prepareRenamedBackups records in the journal, before any effect, what a rollback must not move.
func (s *ProjectService) prepareRenamedBackups(ctx context.Context, journal *projecttypes.RenameJournal) error {
	if journal == nil || len(journal.Volumes) == 0 || s.renameVolumes == nil {
		return nil
	}
	names := make([]string, 0, len(journal.Volumes))
	for _, entry := range journal.Volumes {
		names = append(names, entry.NewName)
	}
	retained, err := s.renameVolumes.PrepareRenameTargets(ctx, names)
	if err != nil {
		return err
	}
	journal.MovesBackups, journal.RetainedBackups = true, retained
	return nil
}

func (s *ProjectService) moveRenamedBackups(tx *gorm.DB, journal *projecttypes.RenameJournal, forward bool) error {
	if journal == nil || s.renameVolumes == nil {
		return nil
	}
	for _, entry := range journal.Volumes {
		from, to, except := entry.OldName, entry.NewName, []string(nil)
		if !forward {
			from, to, except = entry.NewName, entry.OldName, journal.RetainedBackups
		}
		if err := s.renameVolumes.MoveBackupsInDB(tx, from, to, except); err != nil {
			return err
		}
	}
	return nil
}
