// Source: docklet-next/issues/335
// Revision: 14e11ba9c022d57c29bd36c8ed24780763327d0c
// Retrieved: 2026-11-03
// License: Apache-2.0
// Deviations: Original owning-host stop-intent persistence; M48 #703 binds each acknowledgement to one Docker start generation.

package runtimeintent

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"gorm.io/gorm/clause"
	"time"
)

// Row acknowledges one start generation of one container as intentionally
// stopped. StartedAt is Docker's State.StartedAt string, compared only for
// equality; the empty string marks rows written before migration 010.
type Row struct {
	ContainerID   string `gorm:"primaryKey"`
	StartedAt     string `gorm:"primaryKey"`
	ContainerName string
	ProjectID     string
	RecordedAt    time.Time
}

func (Row) TableName() string { return "runtime_stop_intents" }

// Record inserts acknowledgements; an existing generation stays unchanged, so
// operations may finish in any order.
func Record(ctx context.Context, db *database.DB, rows []Row, now time.Time) error {
	if len(rows) == 0 {
		return nil
	}
	durable, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	for i := range rows {
		rows[i].RecordedAt = now
	}
	return db.WithContext(durable).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "container_id"}, {Name: "started_at"}}, DoNothing: true}).Create(&rows).Error
}

// Delete removes exactly one generation row.
func Delete(ctx context.Context, db *database.DB, row Row) error {
	return db.WithContext(ctx).Delete(&Row{}, "container_id = ? AND started_at = ?", row.ContainerID, row.StartedAt).Error
}
