// Source: docklet-next/docs/design/volume-backups.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original frozen copy of the volume backup row as shipped in migration 001.

package schema

import (
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/volume"
	"github.com/florianfinn/docklet-next/types/backup"
	volumetypes "github.com/florianfinn/docklet-next/types/volume"
)

// baselineVolumeBackup is the volume backup row exactly as migration 001 created it; migration 011
// adds the incomplete marker to volume.VolumeBackup.
type baselineVolumeBackup struct {
	database.BaseModel

	VolumeName            string                        `json:"volumeName" gorm:"column:volume_name;index"`
	Size                  int64                         `json:"size" gorm:"column:size"`
	CreatedAt             time.Time                     `json:"createdAt" gorm:"column:created_at"`
	Status                volume.VolumeBackupStatus     `json:"status" gorm:"column:status;type:text;not null;default:succeeded"`
	Trigger               volume.VolumeBackupTrigger    `json:"trigger" gorm:"column:trigger;type:text;not null;default:manual"`
	Destination           volumetypes.BackupDestination `json:"destination" gorm:"column:destination;type:text;not null;default:local"`
	Format                volume.VolumeBackupFormat     `json:"format" gorm:"column:format;type:text;not null;default:archive"`
	SnapshotUnavailableAt *time.Time                    `json:"snapshotUnavailableAt,omitempty"`
	LocalSnapshotID       string                        `json:"localSnapshotId,omitempty" gorm:"column:local_snapshot_id;type:text"`
	PolicyID              string                        `json:"policyId,omitempty" gorm:"column:policy_id;type:text;index"`
	Error                 string                        `json:"error,omitempty" gorm:"column:error;type:text"`
	StopContainers        bool                          `json:"stopContainers" gorm:"not null;default:false"`
	StoppedContainers     *string                       `json:"-"`
	ErrorCode             string                        `json:"errorCode,omitempty"`
	ActivityID            *string                       `json:"activityId,omitempty" gorm:"column:activity_id;type:text"`
	Type                  backup.ManagementType         `json:"type" gorm:"-"`
}

func (*baselineVolumeBackup) TableName() string { return "volume_backups" }
