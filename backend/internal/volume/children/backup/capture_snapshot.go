// Source: getarcaneapp/arcane/backend/internal/volume/children/backup/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed S3 backup destinations; M12 backup foundation; M12 persisted volume lifecycle and legacy restore cut.; Remove legacy archive and centralized volume execution; preserve historical metadata deletion and safety pins; notification and Auto Heal contracts and delivery for #296; M16 bind mounts and backup completion.

package backup

import (
	"context"
	"fmt"
	"github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/volume/bindpath"
	"github.com/florianfinn/docklet-next/backend/pkg/scheduler/jobcontext"
	"github.com/florianfinn/docklet-next/types/scheduler"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/moby/moby/client"
	"log/slog"
)

func (s *Service) createLocalBackupSnapshotInternal(ctx context.Context, dockerClient *client.Client, entry *volume.Backup) error {
	repository, repoErr := s.repositoryFor(ctx, dockerClient, string(entry.Destination), false)
	if repoErr != nil {
		return repoErr
	}
	password, passwordErr := s.volumeBackupPasswordInternal(ctx, dockerClient, repository)
	if passwordErr != nil {
		return passwordErr
	}
	if err := jobcontext.Progress(ctx, scheduler.TargetOutcome{ResourceType: "backup_destination", ID: entry.ID + ":local", Status: scheduler.Running}); err != nil {
		return err
	}
	sourceMount := volumeSourceMountInternal(entry.VolumeName)
	if volume.IsBindKey(entry.VolumeName) {
		source, err := bindpath.Check(ctx, dockerClient, s.deps.DB, entry.VolumeName)
		if err != nil {
			return err
		}
		image, err := s.deps.HelperImage(ctx, dockerClient)
		if err != nil {
			return err
		}
		kind, err := bindpath.Witness(ctx, dockerClient, image, source, s.deps.Exec)
		if err != nil {
			return err
		}
		sourceMount = bindpath.SourceMount(source, kind, true)
	} else {
		// Directly before the engine container: the run may have waited long for the repository.
		before := repository.BeforeRun
		repository.BeforeRun = func(ctx context.Context) error {
			if before != nil {
				if err := before(ctx); err != nil {
					return err
				}
			}
			return s.requireVolume(ctx, entry.VolumeName)
		}
	}
	input := backup.RootSnapshotInput(sourceMount, backup.RunSnapshotTag(entry.ID))
	input.Sources = []string{"/volume"}
	localSnapshot, err := s.deps.Engine.CreateSnapshot(
		ctx,
		dockerClient,
		repository,
		password,
		entry.VolumeName,
		input,
	)
	if err != nil {
		return fmt.Errorf("failed to create local Rustic snapshot: %w", err)
	}
	entry.LocalSnapshotID = localSnapshot.ID
	entry.Incomplete = localSnapshot.Incomplete
	entry.Size = localSnapshot.Size
	if saveLocalBackupErr := s.deps.Store.Save(ctx, entry); saveLocalBackupErr != nil {
		return saveLocalBackupErr
	}
	if progressErr := jobcontext.Progress(
		ctx,
		scheduler.TargetOutcome{
			ResourceType: "backup_destination",
			ID:           entry.ID + ":local",
			Status:       scheduler.Succeeded,
			Message:      localSnapshot.ID,
		},
	); progressErr != nil {
		return progressErr
	}
	return nil
}

func (s *Service) logBackupDeleteEventInternal(ctx context.Context, volumeName, backupID string, user *usertypes.Actor) {
	actingUser := user
	if actingUser == nil {
		actingUser = &usertypes.SystemUser
	}
	if logErr := s.deps.Events.LogVolumeEvent(
		ctx,
		event.EventTypeVolumeBackupDelete,
		volumeName,
		volumeName,
		actingUser.ID,
		actingUser.Username,
		"0",
		database.JSON{
			"action":    "backup_delete",
			"backup_id": backupID,
		},
	); logErr != nil {
		slog.WarnContext(ctx, "could not log volume backup delete event", "volume", volumeName, "error", logErr)
	}
}
