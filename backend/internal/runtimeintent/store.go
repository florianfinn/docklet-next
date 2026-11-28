// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original owning-host stop-intent persistence; the newest intent wins and cleanup removes only the row it read.

package runtimeintent

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"time"
)

type Row struct {
	ContainerID   string `gorm:"primaryKey"`
	ContainerName string
	ProjectID     string
	RecordedAt    time.Time
}

func (Row) TableName() string { return "runtime_stop_intents" }

func Record(ctx context.Context, db *database.DB, rows []Row, now time.Time) error {
	if len(rows) == 0 {
		return nil
	}
	durable, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	// Operations finish out of order; an older stop never replaces a newer intent. The
	// store's single immediate-transaction connection makes the read and write atomic.
	return db.WithContext(durable).Transaction(func(tx *gorm.DB) error {
		var newer []Row
		if err := tx.Where("container_id IN ?", ids(rows)).Find(&newer).Error; err != nil {
			return err
		}
		keep := make([]Row, 0, len(rows))
		for _, r := range rows {
			if !slices.ContainsFunc(newer, func(n Row) bool { return n.ContainerID == r.ContainerID && n.RecordedAt.After(now) }) {
				r.RecordedAt = now
				keep = append(keep, r)
			}
		}
		if len(keep) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "container_id"}}, DoUpdates: clause.AssignmentColumns([]string{"container_name", "project_id", "recorded_at"})}).Create(&keep).Error
	})
}

// Retire removes an intent only while it is still the row the caller read.
func Retire(ctx context.Context, db *database.DB, read Row) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current []Row
		if err := tx.Where("container_id = ?", read.ContainerID).Limit(1).Find(&current).Error; err != nil {
			return err
		}
		if len(current) == 0 || !current[0].RecordedAt.Equal(read.RecordedAt) {
			return nil
		}
		return tx.Delete(&Row{}, "container_id = ?", read.ContainerID).Error
	})
}

func ids(rows []Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ContainerID
	}
	return out
}
