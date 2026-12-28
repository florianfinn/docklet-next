// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original volume ownership and backup metadata for a stack rename.

package project

import (
	"context"

	"gorm.io/gorm"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/volumes"
	projecttypes "github.com/florianfinn/docklet-next/types/project"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

// StackVolumes is what a stack needs from the volume service: for a rename exclusive names, and backup
// schedules and history that follow the volumes in the transaction of the project row; for a destroy
// the removal of a volume together with its schedules.
type StackVolumes interface {
	LockForRename(names []string) (release func(), err error)
	PrepareRenameTargets(ctx context.Context, names []string) (retained []string, err error)
	DeleteVolume(ctx context.Context, name string, force bool, user usertypes.Actor) error
	MoveBackupsInDB(tx *gorm.DB, oldName, newName string, except []string) error
}

// SetStackVolumes connects the volume service, which is built after this one.
func (s *ProjectService) SetStackVolumes(volumes StackVolumes) { s.stackVolumes = volumes }

// lockRenamedVolumes owns the old and new names of a planned migration. The plan was made before, so
// it then checks again that nobody uses the source or created the target.
func (s *ProjectService) lockRenamedVolumes(ctx context.Context, migration volume.Migration) (func(), error) {
	source, ok := migration.(volume.JournalSource)
	if !ok || s.stackVolumes == nil {
		return func() {}, nil
	}
	release, err := s.stackVolumes.LockForRename(renamedNames(source.JournalVolumes()))
	if err != nil {
		return nil, err
	}
	cli, err := s.dockerService.GetClient(ctx)
	for _, entry := range source.JournalVolumes() {
		if err == nil {
			err = volumes.EnsureRenameTargetAbsent(ctx, cli, entry.NewName)
		}
		if err == nil {
			err = volumes.EnsureRenameSourceDetached(ctx, cli, entry.OldName)
		}
	}
	if err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func renamedNames(entries []volume.JournalVolume) []string {
	var names []string
	for _, entry := range entries {
		names = append(names, entry.OldName, entry.NewName)
	}
	return names
}

// recoverPendingRename completes or reverts an unfinished rename while it owns the volume names.
func (s *ProjectService) recoverPendingRename(ctx context.Context, projectID string) error {
	journal, err := s.updates.PendingJournal(ctx, projectID)
	if err != nil {
		return err
	}
	if journal != nil && s.stackVolumes != nil {
		release, err := s.stackVolumes.LockForRename(renamedNames(journal.Volumes))
		if err != nil {
			return err
		}
		defer release()
	}
	return s.updates.RecoverProject(ctx, projectID)
}

// prepareRenamedBackups records in the journal, before any effect, what a rollback must not move.
func (s *ProjectService) prepareRenamedBackups(ctx context.Context, journal *projecttypes.RenameJournal) error {
	if journal == nil || len(journal.Volumes) == 0 || s.stackVolumes == nil {
		return nil
	}
	names := make([]string, 0, len(journal.Volumes))
	for _, entry := range journal.Volumes {
		names = append(names, entry.NewName)
	}
	retained, err := s.stackVolumes.PrepareRenameTargets(ctx, names)
	if err != nil {
		return err
	}
	journal.MovesBackups, journal.RetainedBackups = true, retained
	return nil
}

func (s *ProjectService) moveRenamedBackups(tx *gorm.DB, journal *projecttypes.RenameJournal, forward bool) error {
	if journal == nil || s.stackVolumes == nil {
		return nil
	}
	for _, entry := range journal.Volumes {
		from, to, except := entry.OldName, entry.NewName, []string(nil)
		if !forward {
			from, to, except = entry.NewName, entry.OldName, journal.RetainedBackups
		}
		if err := s.stackVolumes.MoveBackupsInDB(tx, from, to, except); err != nil {
			return err
		}
	}
	return nil
}
