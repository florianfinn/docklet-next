// Source: getarcaneapp/arcane/types/project/rename.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace

package project

import (
	"context"
	"time"

	"github.com/moby/moby/client"

	volumetypes "github.com/florianfinn/docklet-next/types/volume"
)

const (
	RenameJournalKeyPrefix         = "project_rename_journal:"
	RenameRollbackCleanupKeyPrefix = "project_rename_rollback_cleanup:"

	RenameJournalPhaseStarted                = "started"
	RenameJournalPhaseTargetsCopied          = "targets_copied"
	RenameJournalPhaseOldVolumesRemoved      = "old_volumes_removed"
	RenameJournalPhaseProjectStateCommitted  = "project_state_committed"
	RenameJournalPhaseSourceCleanupPending   = "source_cleanup_pending"
	RenameJournalPhaseProjectStateRolledBack = "project_state_rolled_back"
)

type RenameJournal struct {
	ProjectID  string                      `json:"projectId"`
	OldName    string                      `json:"oldName"`
	NewName    string                      `json:"newName"`
	OldPath    string                      `json:"oldPath"`
	NewPath    string                      `json:"newPath"`
	OldDirName *string                     `json:"oldDirName,omitempty"`
	NewDirName string                      `json:"newDirName"`
	Phase      string                      `json:"phase"`
	Volumes    []volumetypes.JournalVolume `json:"volumes,omitempty"`
	// MovesBackups marks a rename that moves the backup metadata of its volumes together with the
	// project row. RetainedBackups belonged to the new names before it; a rollback leaves them.
	MovesBackups    bool      `json:"movesBackups,omitempty"`
	RetainedBackups []string  `json:"retainedBackups,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type RenameRollbackCleanup struct {
	ProjectID string                      `json:"projectId"`
	OldName   string                      `json:"oldName"`
	OldPath   string                      `json:"oldPath"`
	NewName   string                      `json:"newName"`
	NewPath   string                      `json:"newPath"`
	Volumes   []volumetypes.JournalVolume `json:"volumes,omitempty"`
	UpdatedAt time.Time                   `json:"updatedAt"`
}

// RenameRecoveryOperations supplies persistence and Docker access to rename recovery.
type RenameRecoveryOperations struct {
	Docker               func(context.Context, bool) (*client.Client, error)
	WriteJournal         func(context.Context, *RenameJournal, string) error
	ClearJournal         func(context.Context, string) error
	ClearRollbackCleanup func(context.Context, string) error
	// CommitState repeats the metadata move of a committed rename; it also completes journals of
	// versions that did not move it.
	CommitState          func(context.Context, *RenameJournal) error
	RestoreState         func(context.Context, *RenameJournal) error
	WriteRollbackCleanup func(context.Context, *RenameJournal) error
}
