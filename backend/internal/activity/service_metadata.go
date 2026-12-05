// Source: getarcaneapp/arcane/backend/internal/activity/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; SQLite persistence; coded run projection, guarded updates and configurable bounded output persistence.

package activity

import (
	"context"
	"errors"
	"fmt"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	activity "github.com/florianfinn/docklet-next/types/activity"
	"gorm.io/gorm"
	"maps"
	"strings"
)

// PatchActivityMetadata merges patch into the activity's existing metadata,
// unlike UpdateActivity which replaces the metadata wholesale.
func (s *ActivityService) PatchActivityMetadata(ctx context.Context, activityID string, patch database.JSON) error {
	if err := s.checkInitInternal(); err != nil {
		return err
	}
	activityID = strings.TrimSpace(activityID)
	if activityID == "" {
		return errors.New("activity id is required")
	}
	if len(patch) == 0 {
		return nil
	}
	ctx, cancel := ownerWriteContextInternal(ctx)
	defer cancel()

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var record Activity
		if err := tx.First(&record, "id = ?", activityID).Error; err != nil {
			return fmt.Errorf("failed to load activity: %w", err)
		}
		if !gatedWriterAllowedInternal(ctx, &record) {
			return ErrRunNotOwned
		}
		if isTerminalActivityStatusInternal(record.Status) {
			return ErrActivityNotCancelable
		}
		merged := cloneJSONInternal(record.Metadata)
		if merged == nil {
			merged = database.JSON{}
		}
		maps.Copy(merged, patch)
		if value, present := patch["healthWait"]; present && value == nil {
			delete(merged, "healthWait")
		}
		query := tx.Model(&Activity{}).Where("id = ? AND status IN ?", activityID, []activity.Status{activity.StatusQueued, activity.StatusRunning})
		result := query.Updates(map[string]any{"metadata": merged, "updated_at": s.nowInternal()})
		if result.Error != nil {
			return fmt.Errorf("failed to patch activity metadata: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrActivityNotCancelable
		}
		return nil
	})
}
