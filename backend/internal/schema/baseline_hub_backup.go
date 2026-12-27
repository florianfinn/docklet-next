// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original frozen baseline shape of the Hub backup tables.

package schema

import (
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/system"
	"github.com/florianfinn/docklet-next/types/backup"
)

// baselineSystemBackupRun is the Hub backup row exactly as migration 001 created it; migration 011
// adds the copy format to system.SystemBackupRun.
type baselineSystemBackupRun struct {
	database.BaseModel

	Size             int64                        `json:"size" gorm:"column:size" sortable:"true"`
	CreatedAt        time.Time                    `json:"createdAt" gorm:"column:created_at" sortable:"true"`
	Status           system.SystemBackupStatus    `json:"status" gorm:"column:status;type:text;not null" sortable:"true"`
	Trigger          system.SystemBackupTrigger   `json:"trigger" gorm:"column:trigger;type:text;not null" sortable:"true"`
	ArchiveName      *string                      `json:"archiveName,omitempty" gorm:"column:archive_name;type:text"`
	ActivityID       string                       `json:"activityId,omitempty" gorm:"column:activity_id;type:text"`
	CompletedAt      *time.Time                   `json:"completedAt,omitempty" gorm:"column:completed_at"`
	ArchiveVersion   *int                         `json:"archiveVersion,omitempty" gorm:"column:archive_version"`
	MigrationVersion *int64                       `json:"migrationVersion,omitempty" gorm:"column:migration_version"`
	CopyTargetID     string                       `json:"copyTargetId,omitempty" gorm:"column:copy_target_id;type:text"`
	CopyState        backup.SystemBackupCopyState `json:"copyState" gorm:"column:copy_state;type:text;not null;default:none"`
	CopyErrorCode    string                       `json:"copyErrorCode,omitempty" gorm:"column:copy_error_code;type:text"`
	ErrorCode        string                       `json:"errorCode,omitempty" gorm:"column:error_code;type:text"`
	PolicyID         string                       `json:"policyId,omitempty" gorm:"column:policy_id;type:text;index"`
}

func (*baselineSystemBackupRun) TableName() string { return "system_backup_runs" }

// baselineRecoveryConfig is the recovery key row of migration 001; migration 011 adds when the key
// was viewed to backup.SystemBackupRecoveryConfig.
type baselineRecoveryConfig struct {
	database.BaseModel

	EncryptedRecoveryKey string `gorm:"column:encrypted_recovery_key;type:text;not null"`
}

func (*baselineRecoveryConfig) TableName() string { return "system_backup_recovery_config" }
