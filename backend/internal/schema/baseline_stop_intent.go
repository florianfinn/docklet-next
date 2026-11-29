// Source: docklet-next/issues/703
// Revision: 5a6d591d1f6e0dbc2052ff01e8c938cbfa7326bc
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original frozen copy of the stop intent row as shipped in migration 001.

package schema

import "time"

// baselineStopIntent is the stop intent row exactly as migration 001 created
// it; migration 010 adds the start generation to runtimeintent.Row.
type baselineStopIntent struct {
	ContainerID   string `gorm:"primaryKey"`
	ContainerName string
	ProjectID     string
	RecordedAt    time.Time
}

func (baselineStopIntent) TableName() string { return "runtime_stop_intents" }
