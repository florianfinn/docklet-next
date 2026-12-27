// Source: getarcaneapp/arcane/backend/internal/volume/children/backup/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Split from service.go; M12 persisted safety snapshots.

package backup

import (
	"context"
	"time"
	"uuid"

	backuptypes "github.com/florianfinn/docklet-next/types/backup"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

// safetyBackupInternal takes the local pre-restore backup for a caller that already holds the volume's workspace lock.
func (s *Service) safetyBackupInternal(ctx context.Context, volumeName string, user usertypes.Actor) (string, error) {
	entry := &volume.Backup{ID: uuid.New().String(), VolumeName: volumeName, CreatedAt: time.Now().UTC(), Status: backuptypes.VolumeBackupStatusRunning, Trigger: backuptypes.VolumeBackupTriggerSafety, Destination: volume.BackupDestinationLocal, Format: volume.BackupFormatRustic}
	if err := s.deps.Store.Create(ctx, entry); err != nil {
		return "", err
	}
	err := s.executeBackupInternal(ctx, entry, user, backupPlanInternal{localEnabled: true, destination: volume.BackupDestinationLocal})
	if err = s.completeBackupInternal(ctx, entry, err); err != nil {
		return "", err
	}
	return entry.ID, nil
}
